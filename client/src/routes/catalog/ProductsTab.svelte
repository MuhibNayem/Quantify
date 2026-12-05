<script lang="ts">
	import { toast } from 'svelte-sonner';
	import { Input } from '$lib/components/ui/input';
	import { Button } from '$lib/components/ui/button';
	import { Checkbox } from '$lib/components/ui/checkbox';
	import { Select } from '$lib/components/ui/select';
	import EntityTable from './components/EntityTable.svelte';
	import ProductForm from './components/ProductForm.svelte';
	import QuickStockDrawer from './components/QuickStockDrawer.svelte';
	import ScanStation from './components/ScanStation.svelte';
	import { listenForScans } from '$lib/scanner/wedge';
	import { page } from '$app/stores';
	import { goto } from '$app/navigation';
	import { onMount } from 'svelte';
	import { invalidateCache } from '$lib/cache';
	import ConfirmDialog from '$lib/components/ui/confirm-dialog.svelte';
	import { productsApi, categoriesApi, suppliersApi, locationsApi } from '$lib/api/resources';
	import type { Category, Location, Product, Supplier } from '$lib/types';
	import type { CatalogTab } from '$lib/catalog/detailSections';
	import { statusBadge } from '$lib/catalog/detailSections';
	import { productHref } from '$lib/products/links';
	import ProductLink from '$lib/components/products/ProductLink.svelte';
	import {
		PlusCircle,
		Search,
		Package,
		Download,
		Pencil,
		Trash2,
		ScanBarcode,
		PanelRightOpen,
		Boxes,
		LineChart
	} from 'lucide-svelte';
	import { auth } from '$lib/stores/auth';
	import { t } from '$lib/i18n';
	import EmptyState from '$lib/components/ui/empty-state.svelte';
	import EditableCell from '$lib/components/ui/editable-cell.svelte';
	import { saveView, loadView } from '$lib/saved-views';
	import { deleteWithUndo } from '$lib/undo';
	import { settings } from '$lib/stores/settings';

	type Props = {
		refreshToken?: number;
		onViewDetails: (resource: Record<string, any>, type: CatalogTab) => void;
		onNavigate: (tab: CatalogTab) => void;
	};

	let { refreshToken = 0, onViewDetails, onNavigate }: Props = $props();

	let loading = $state(false);
	let search = $state(loadView('catalog:products', { term: '', key: 'name' }));

	let products = $state<Product[]>([]);
	let categories = $state<Category[]>([]);
	let suppliers = $state<Supplier[]>([]);
	let locations = $state<Location[]>([]);
	let editingProduct = $state<Product | null>(null);
	let drawerOpen = $state(false);

	let selectedIds = $state<Set<number>>(new Set());
	let bulkDeleteOpen = $state(false);
	let bulkEditOpen = $state(false);
	let bulkEditCategory = $state('');
	let bulkEditStatus = $state('');
	let bulkDeleting = $state(false);
	let bulkDeleteProgress = $state(0);

	const selectedCount = $derived(selectedIds.size);
	const allSelected = $derived(products.length > 0 && selectedIds.size === products.length);
	const someSelected = $derived(selectedIds.size > 0);

	const inputClass =
		'glass-input h-10 w-full px-3 text-sm text-foreground placeholder:text-muted-foreground';
	const btnPrimary = 'btn-soothe h-10 px-4 text-sm font-semibold';
	const btnSecondary = 'btn-soft h-10 px-4 text-sm font-medium';

	const bulkCategoryOptions = $derived([
		{ value: '', label: 'No change' },
		...categories.map((cat) => ({ value: String(cat.ID), label: cat.Name }))
	]);

	const bulkStatusOptions = [
		{ value: '', label: 'No change' },
		{ value: 'Active', label: 'Active' },
		{ value: 'Archived', label: 'Archived' },
		{ value: 'Discontinued', label: 'Discontinued' }
	];

	function toggleSelect(id: number) {
		const next = new Set(selectedIds);
		if (next.has(id)) next.delete(id);
		else next.add(id);
		selectedIds = next;
	}

	function toggleSelectAll() {
		if (selectedIds.size === products.length) {
			selectedIds = new Set();
		} else {
			selectedIds = new Set(products.map((p) => p.ID));
		}
	}

	async function bulkDelete() {
		bulkDeleting = true;
		bulkDeleteProgress = 0;
		const ids = [...selectedIds];
		for (const id of ids) {
			try {
				await productsApi.remove(id);
			} catch {
				// continue
			}
			bulkDeleteProgress++;
		}
		bulkDeleting = false;
		bulkDeleteOpen = false;
		selectedIds = new Set();
		toast.success(`Deleted ${bulkDeleteProgress} product(s)`);
		await loadAll(pagination.currentPage);
	}

	function bulkExport() {
		const selected = products.filter((p) => selectedIds.has(p.ID));
		const headers = ['ID', 'SKU', 'Name', 'Status'];
		const rows = selected.map((p) => [p.ID, p.SKU, `"${p.Name}"`, p.Status]);
		const csv = [headers.join(','), ...rows.map((r) => r.join(','))].join('\n');
		const blob = new Blob([csv], { type: 'text/csv' });
		const url = URL.createObjectURL(blob);
		const a = document.createElement('a');
		a.href = url;
		a.download = 'products-export.csv';
		a.click();
		URL.revokeObjectURL(url);
		toast.success(`Exported ${selected.length} product(s)`);
	}

	async function bulkEditApply() {
		const ids = [...selectedIds];
		const payload: Record<string, unknown> = {};
		if (bulkEditCategory) payload.CategoryID = Number(bulkEditCategory);
		if (bulkEditStatus) payload.Status = bulkEditStatus;
		if (Object.keys(payload).length === 0) {
			bulkEditOpen = false;
			return;
		}
		for (const id of ids) {
			try {
				await productsApi.update(id, payload);
			} catch {
				// continue
			}
		}
		bulkEditOpen = false;
		bulkEditCategory = '';
		bulkEditStatus = '';
		selectedIds = new Set();
		toast.success(`Updated ${ids.length} product(s)`);
		await loadAll(pagination.currentPage);
	}

	$effect(() => {
		saveView('catalog:products', { term: search.term, key: search.key });
	});

	const pagination = $state({
		currentPage: 1,
		totalPages: 1,
		totalItems: 0,
		itemsPerPage: 10
	});
	let columnFilters = $state<Record<string, string>>({});
	let sortState = $state<{ key: string; direction: 'ascending' | 'descending' } | null>(null);
	let gridSearch = $state('');
	let stockStatusFilter = $state<'' | 'in_stock' | 'low_stock' | 'out_of_stock'>('');
	let quickStockOpen = $state(false);
	let quickStockProduct = $state<Product | null>(null);

	function openQuickStock(product: Product) {
		quickStockProduct = product;
		quickStockOpen = true;
	}

	function setStockFilter(next: '' | 'in_stock' | 'low_stock' | 'out_of_stock') {
		stockStatusFilter = next;
		pagination.currentPage = 1;
		void loadProductPerPage(1, pagination.itemsPerPage);
	}

	const productColumns = $derived([
		{ header: $t('catalog.products.columns.sku'), accessorKey: 'SKU', type: 'text' as const },
		{ header: $t('catalog.products.columns.name'), accessorKey: 'Name', type: 'text' as const },
		{
			header: 'On Hand',
			accessorKey: 'OnHand',
			type: 'number' as const,
			sortable: false,
			filterable: false,
			class: 'text-right'
		},
		{
			header: $t('catalog.products.columns.selling_price'),
			accessorKey: 'SellingPrice',
			type: 'currency' as const,
			filterType: 'number' as const,
			class: 'text-right'
		},
		{
			header: $t('catalog.products.columns.purchase_price'),
			accessorKey: 'PurchasePrice',
			type: 'currency' as const,
			filterType: 'number' as const,
			class: 'text-right'
		},
		{
			header: $t('catalog.products.columns.status'),
			accessorKey: 'Status',
			type: 'text' as const,
			filterType: 'select' as const,
			filterOptions: ['Active', 'Archived', 'Discontinued']
		},
		{
			header: $t('catalog.common.actions'),
			accessorKey: 'id',
			sortable: false,
			filterable: false,
			class: 'text-right'
		}
	]);

	const loadAll = async (page = 1) => {
		loading = true;
		try {
			const categoryList = await categoriesApi.list();
			categories = Array.isArray(categoryList) ? categoryList : [categoryList];

			const supplierList = await suppliersApi.list();
			suppliers = Array.isArray(supplierList) ? supplierList : [supplierList];

			const locationList = await locationsApi.list();
			locations = Array.isArray(locationList) ? locationList : [locationList];

			await loadProductPerPage(page);
		} catch (error: any) {
			const errorMessage = error.response?.data?.error || 'Unable to load catalog';
			toast.error('Failed to Load Catalog', { description: errorMessage });
		} finally {
			loading = false;
		}
	};

	const loadProductPerPage = async (page = 1, limit = pagination.itemsPerPage) => {
		loading = true;
		try {
			const term = (gridSearch.trim() || (search.key !== 'sku' ? search.term.trim() : '')) || undefined;
			const extra: Record<string, string | number | undefined> = {
				sku: columnFilters.SKU?.trim() || undefined,
				name: columnFilters.Name?.trim() || undefined,
				sellingPrice: columnFilters.SellingPrice?.trim() || undefined,
				purchasePrice: columnFilters.PurchasePrice?.trim() || undefined,
				status: columnFilters.Status?.trim() || undefined,
				stock_status: stockStatusFilter || undefined,
				sortBy: sortState?.key,
				sortDir: sortState ? (sortState.direction === 'ascending' ? 'asc' : 'desc') : undefined
			};
			const productResponse = await productsApi.list(page, limit, term, extra);
			products = productResponse.products || [];
			pagination.currentPage = productResponse.currentPage;
			pagination.totalPages = productResponse.totalPages;
			pagination.totalItems = productResponse.totalItems;
			pagination.itemsPerPage = productResponse.itemsPerPage || limit;
		} catch (error: any) {
			const errorMessage = error.response?.data?.error || 'Unable to load catalog';
			toast.error('Failed to Load Catalog', { description: errorMessage });
		} finally {
			loading = false;
		}
	};

	const handlePageChange = (page: number) => {
		if (page !== pagination.currentPage) {
			pagination.currentPage = page;
			loadProductPerPage(page, pagination.itemsPerPage);
		}
	};

	const handlePageSizeChange = (size: number) => {
		pagination.itemsPerPage = size;
		pagination.currentPage = 1;
		loadProductPerPage(1, size);
	};

	const handleGridFilterChange = (filters: Record<string, string>) => {
		columnFilters = filters;
		pagination.currentPage = 1;
		loadProductPerPage(1, pagination.itemsPerPage);
	};

	const handleGridSortChange = (
		sort: { key: string; direction: 'ascending' | 'descending' } | null
	) => {
		sortState = sort;
		pagination.currentPage = 1;
		loadProductPerPage(1, pagination.itemsPerPage);
	};

	const handleGridSearchChange = (q: string) => {
		gridSearch = q;
		pagination.currentPage = 1;
		loadProductPerPage(1, pagination.itemsPerPage);
	};

	const handleSearch = async () => {
		if (!search.term.trim()) {
			await loadProductPerPage(1);
			return;
		}
		loading = true;
		try {
			if (search.key === 'sku') {
				const product = await productsApi.getBySku(search.term.trim());
				if (product) {
					goto(productHref(product));
				} else {
					toast.error('Product not found');
				}
			} else {
				const productResponse = await productsApi.list(1, 100, search.term.trim());
				products = productResponse.products || [];
				pagination.currentPage = productResponse.currentPage;
				pagination.totalPages = productResponse.totalPages;
				pagination.totalItems = productResponse.totalItems;
				pagination.itemsPerPage = productResponse.itemsPerPage;
			}
		} catch (error: any) {
			const errorMessage = error.response?.data?.error || 'Search failed';
			toast.error('Search Failed', { description: errorMessage });
		} finally {
			loading = false;
		}
	};

	const openCreateProduct = () => {
		editingProduct = null;
		scannedBarcode = '';
		drawerOpen = true;
	};

	// ----- scanning -----
	let stationOpen = $state(false);
	let station = $state<{ scan: (code: string) => void } | null>(null);
	let scannedBarcode = $state('');
	let reopenStation = false;

	function createFromScan(code: string) {
		editingProduct = null;
		scannedBarcode = code;
		reopenStation = true;
		drawerOpen = true;
	}

	// A handheld scanner can be used anywhere on the products page: the scan
	// opens the station with that code.
	onMount(() =>
		listenForScans({
			enabled: () => !drawerOpen && !stationOpen && !document.querySelector('[role="dialog"]'),
			onscan: (code) => {
				stationOpen = true;
				station?.scan(code);
			}
		})
	);

	const editProduct = (product: Product) => {
		editingProduct = product;
		drawerOpen = true;
	};

	const canEditPrices = $derived(auth.hasPermission('products.write'));

	function formatMoney(amount?: number): string {
		return new Intl.NumberFormat($settings.locale, {
			minimumFractionDigits: 2,
			maximumFractionDigits: 2
		}).format(amount ?? 0);
	}

	async function savePrice(
		product: Product,
		field: 'SellingPrice' | 'PurchasePrice',
		newValue: number
	) {
		const previous = product[field];
		product[field] = newValue;
		try {
			await productsApi.update(product.ID, { [field]: newValue });
			toast.success(`${field === 'SellingPrice' ? 'Selling' : 'Purchase'} price updated`, {
				description: `${product.Name} → ${$settings.currency_symbol}${formatMoney(newValue)}`
			});
		} catch (error: any) {
			product[field] = previous;
			const errorMessage = error.response?.data?.error || 'Unable to update price';
			toast.error('Price update failed', { description: errorMessage });
			throw error;
		}
	}

	const deleteProduct = (product: Product) => {
		const snapshot = products;
		products = products.filter((p) => p.ID !== product.ID);
		deleteWithUndo(
			product.Name,
			async () => {
				await productsApi.remove(product.ID);
				await loadAll(pagination.currentPage);
			},
			() => {
				products = snapshot;
			}
		);
	};

	$effect(() => {
		if (refreshToken >= 0) loadAll();
	});

	$effect(() => {
		if ($page.url.searchParams.get('new') === '1' && auth.hasPermission('products.write')) {
			openCreateProduct();
			const url = new URL($page.url);
			url.searchParams.delete('new');
			goto(url, { replaceState: true, noScroll: true, keepFocus: true });
		}
	});
</script>

<div class="flex min-w-0 flex-col gap-4">
	<div class="panel p-4">
		<div class="flex flex-col gap-3 sm:flex-row sm:items-center sm:justify-between">
			<div class="min-w-0 space-y-1">
				<h2 class="section-title">{$t('catalog.products.title')}</h2>
				<p class="text-sm text-muted-foreground">{$t('catalog.products.subtitle')}</p>
			</div>
			<div class="flex flex-wrap items-center gap-2">
				<Button variant="outline" class="h-10 gap-1.5 px-4" onclick={() => (stationOpen = true)} title="Scan a barcode to find or add a product">
					<ScanBarcode class="h-4 w-4" />
					Scan
				</Button>
				{#if auth.hasPermission('products.write')}
					<Button onclick={openCreateProduct} class={btnPrimary}>
						<PlusCircle class="h-4 w-4" />
						{$t('catalog.products.add_button')}
					</Button>
				{/if}
			</div>
		</div>

		<!-- Stock Health Quick Filter Pills -->
		<div class="mt-3 flex flex-wrap items-center gap-1.5 border-t border-border/60 pt-3">
			<span class="mr-1 text-xs font-medium text-muted-foreground">Stock:</span>
			{#each [
				{ id: '', label: 'All Products' },
				{ id: 'in_stock', label: 'In Stock' },
				{ id: 'low_stock', label: 'Low Stock (≤ 10)' },
				{ id: 'out_of_stock', label: 'Out of Stock' }
			] as pill (pill.id)}
				<button
					type="button"
					onclick={() => setStockFilter(pill.id as '' | 'in_stock' | 'low_stock' | 'out_of_stock')}
					class="rounded-lg px-2.5 py-1 text-xs font-medium transition-all {stockStatusFilter === pill.id
						? 'bg-primary text-primary-foreground shadow-xs'
						: 'bg-muted/60 text-muted-foreground hover:bg-muted hover:text-foreground'}"
				>
					{pill.label}
				</button>
			{/each}
			<span class="ml-auto hidden text-[11px] text-muted-foreground sm:inline">
				Click any <strong class="font-medium text-foreground">On Hand</strong> pill to receive, adjust, or reorder in 1 click
			</span>
		</div>
	</div>

	{#if selectedCount > 0}
		<div class="panel flex flex-wrap items-center gap-3 border-primary/25 bg-accent px-4 py-3">
			<span class="text-sm font-semibold text-accent-foreground">{selectedCount} selected</span>
			<div class="ml-auto flex flex-wrap items-center gap-2">
				{#if auth.hasPermission('products.write')}
					<Button
						size="sm"
						variant="secondary"
						onclick={() => (bulkEditOpen = true)}
						class="{btnSecondary} h-9 px-3"
					>
						<Pencil class="h-3.5 w-3.5" />
						Edit
					</Button>
				{/if}
				<Button size="sm" variant="secondary" onclick={bulkExport} class="{btnSecondary} h-9 px-3">
					<Download class="h-3.5 w-3.5" />
					Export
				</Button>
				{#if auth.hasPermission('products.delete')}
					<Button
						size="sm"
						variant="destructive"
						onclick={() => (bulkDeleteOpen = true)}
						class="h-9 rounded-lg px-3"
					>
						<Trash2 class="h-3.5 w-3.5" />
						Delete
					</Button>
				{/if}
				<Button
					size="sm"
					variant="ghost"
					onclick={() => (selectedIds = new Set())}
					class="h-9 px-3 text-muted-foreground hover:bg-muted hover:text-foreground"
					>Clear</Button
				>
			</div>
		</div>
	{/if}

	{#if !loading && products.length === 0 && !gridSearch && Object.values(columnFilters).every((v) => !v)}
		<div class="panel">
			<EmptyState
				icon={Package}
				title="Add your first product"
				description="Products you add will appear here and be available at the POS."
				actionLabel={auth.hasPermission('products.write') ? $t('catalog.products.add_button') : ''}
				onAction={openCreateProduct}
			/>
		</div>
	{:else}
		<EntityTable
			caption="Products catalog"
			itemLabel="products"
			data={products}
			columns={productColumns}
			serverSide
			totalItems={pagination.totalItems}
			pageSize={pagination.itemsPerPage}
			currentPage={pagination.currentPage}
			onPageChange={handlePageChange}
			onPageSizeChange={handlePageSizeChange}
			onFilterChange={handleGridFilterChange}
			onSortChange={handleGridSortChange}
			onSearchChange={handleGridSearchChange}
			{loading}
			onRowClick={(product) => goto(productHref(product))}
			selectable
			{allSelected}
			{someSelected}
			onSelectAll={toggleSelectAll}
		>
			{#snippet children(product)}
				{@const badge = statusBadge(product.Status)}
				{@const qty = Number(product.OnHand ?? 0)}
				{@const unitSym = product.BaseUnit?.Symbol || 'pcs'}
				<td class="w-12" onclick={(e) => e.stopPropagation()}>
					<Checkbox
						checked={selectedIds.has(product.ID)}
						onCheckedChange={() => toggleSelect(product.ID)}
					/>
				</td>
				<td class="num-mono whitespace-nowrap text-xs text-muted-foreground">
					<a
						href={productHref(product)}
						onclick={(e) => e.stopPropagation()}
						class="hover:text-primary hover:underline"
					>
						{product.SKU}
					</a>
				</td>
				<td class="max-w-xs">
					<ProductLink {product} />
				</td>
				<td class="col-num whitespace-nowrap" onclick={(e) => e.stopPropagation()}>
					<button
						type="button"
						onclick={() => openQuickStock(product)}
						title="Click to receive, adjust, or reorder stock"
						class="num-mono inline-flex items-center gap-1.5 rounded-full border px-2.5 py-1 text-xs font-semibold transition-all hover:scale-[1.03] hover:shadow-xs {qty <= 0
							? 'border-destructive/30 bg-destructive/10 text-destructive hover:bg-destructive/15'
							: qty <= 10
								? 'border-amber-500/30 bg-amber-500/12 text-amber-700 hover:bg-amber-500/20 dark:text-amber-300'
								: 'border-emerald-500/25 bg-emerald-500/10 text-emerald-700 hover:bg-emerald-500/18 dark:text-emerald-300'}"
					>
						<span
							class="h-1.5 w-1.5 rounded-full {qty <= 0
								? 'bg-destructive'
								: qty <= 10
									? 'bg-amber-500'
									: 'bg-emerald-500'}"
						></span>
						{qty <= 0 ? 'Out · 0' : `${qty} ${unitSym}`}
					</button>
				</td>
				<td class="col-num whitespace-nowrap" onclick={(e) => e.stopPropagation()}>
					{#if canEditPrices}
						<EditableCell
							type="number"
							value={product.SellingPrice ?? 0}
							display={formatMoney(product.SellingPrice)}
							prefix={$settings.currency_symbol}
							onSave={(v) => savePrice(product, 'SellingPrice', Number(v))}
						/>
					{:else}
						<span class="text-sm font-semibold text-foreground">
							<span class="mr-0.5 text-xs font-medium text-muted-foreground">
								{$settings.currency_symbol}
							</span>
							{formatMoney(product.SellingPrice)}
						</span>
					{/if}
				</td>
				<td class="col-num whitespace-nowrap" onclick={(e) => e.stopPropagation()}>
					{#if canEditPrices}
						<EditableCell
							type="number"
							value={product.PurchasePrice ?? 0}
							display={formatMoney(product.PurchasePrice)}
							prefix={$settings.currency_symbol}
							onSave={(v) => savePrice(product, 'PurchasePrice', Number(v))}
						/>
					{:else}
						<span class="text-sm font-semibold text-foreground">
							<span class="mr-0.5 text-xs font-medium text-muted-foreground">
								{$settings.currency_symbol}
							</span>
							{formatMoney(product.PurchasePrice)}
						</span>
					{/if}
				</td>
				<td>
					{#if badge}
						<span class="badge-{badge.variant} capitalize">
							{badge.text}
						</span>
					{:else}
						<span class="text-muted-foreground">—</span>
					{/if}
				</td>
				<td class="text-right whitespace-nowrap">
					<div class="flex items-center justify-end gap-0.5">
						<Button
							size="icon"
							variant="ghost"
							class="h-8 w-8 text-muted-foreground hover:bg-muted hover:text-foreground"
							aria-label={`Quick view ${product.Name}`}
							title="Quick view side sheet"
							onclick={(event) => {
								event.stopPropagation();
								onViewDetails(product, 'products');
							}}
						>
							<PanelRightOpen class="h-3.5 w-3.5" />
						</Button>
						<a
							href={productHref(product, { tab: 'stock' })}
							onclick={(e) => e.stopPropagation()}
							aria-label={`Stock and batches for ${product.Name}`}
							title="Stock & batches"
							class="inline-flex h-8 w-8 items-center justify-center rounded-md text-muted-foreground transition-colors hover:bg-muted hover:text-primary"
						>
							<Boxes class="h-3.5 w-3.5" />
						</a>
						<a
							href={productHref(product, { tab: 'performance' })}
							onclick={(e) => e.stopPropagation()}
							aria-label={`Sales performance for ${product.Name}`}
							title="Sales performance"
							class="inline-flex h-8 w-8 items-center justify-center rounded-md text-muted-foreground transition-colors hover:bg-muted hover:text-primary"
						>
							<LineChart class="h-3.5 w-3.5" />
						</a>
						{#if auth.hasPermission('products.write')}
							<Button
								size="icon"
								variant="ghost"
								class="h-8 w-8 text-muted-foreground hover:bg-muted hover:text-foreground"
								aria-label={$t('catalog.common.edit')}
								title={$t('catalog.common.edit')}
								onclick={(event) => {
									event.stopPropagation();
									editProduct(product);
								}}
							>
								<Pencil class="h-3.5 w-3.5" />
							</Button>
						{/if}
						{#if auth.hasPermission('products.delete')}
							<Button
								size="icon"
								variant="ghost"
								class="h-8 w-8 text-danger hover:bg-danger/10 hover:text-danger"
								aria-label={$t('catalog.common.delete')}
								title={$t('catalog.common.delete')}
								onclick={(event) => {
									event.stopPropagation();
									deleteProduct(product);
								}}
							>
								<Trash2 class="h-3.5 w-3.5" />
							</Button>
						{/if}
					</div>
				</td>
			{/snippet}
		</EntityTable>
	{/if}
</div>

{#if auth.hasPermission('products.write')}
	<ProductForm
		bind:open={drawerOpen}
		editing={editingProduct}
		{categories}
		{suppliers}
		{locations}
		{products}
		initialBarcode={scannedBarcode}
		onrefreshcategories={async () => {
			invalidateCache('categories:');
			const list = await categoriesApi.list();
			categories = Array.isArray(list) ? list : [list];
		}}
		onsaved={() => {
			editingProduct = null;
			loadAll(pagination.currentPage);
			if (reopenStation) {
				const code = scannedBarcode;
				reopenStation = false;
				scannedBarcode = '';
				stationOpen = true;
				// Show the new product as found, ready for the next scan.
				setTimeout(() => station?.scan(code), 50);
			}
		}}
		oncancel={() => {
			editingProduct = null;
			if (reopenStation) {
				reopenStation = false;
				scannedBarcode = '';
				stationOpen = true;
			}
		}}
		{onNavigate}
	/>
{/if}

<ScanStation
	bind:this={station}
	bind:open={stationOpen}
	canWrite={auth.hasPermission('products.write')}
	oncreate={createFromScan}
	onedit={(p) => editProduct(p)}
/>

<ConfirmDialog
	bind:open={bulkDeleteOpen}
	title="Delete selected products"
	description={`This will permanently delete ${selectedCount} product(s). This action cannot be undone.`}
	confirmLabel={bulkDeleting ? `Deleting ${bulkDeleteProgress}/${selectedCount}...` : 'Delete all'}
	onConfirm={bulkDelete}
/>

{#if bulkEditOpen}
	<div class="fixed inset-0 z-50 flex items-center justify-center p-4">
		<button
			class="absolute inset-0 bg-black/40"
			onclick={() => (bulkEditOpen = false)}
			aria-label="Close"
		></button>
		<div class="glass-float relative z-10 w-full max-w-sm space-y-5 rounded-2xl p-6">
			<div class="space-y-1">
				<h3 class="section-title">Bulk Edit</h3>
				<p class="text-sm text-muted-foreground">{selectedCount} selected product(s)</p>
			</div>
			<div class="space-y-4">
				<div>
					<label class="field-label">Category</label>
					<Select
						bind:value={bulkEditCategory}
						options={bulkCategoryOptions}
						placeholder="No change"
						style="h-10"
					/>
				</div>
				<div>
					<label class="field-label">Status</label>
					<Select
						bind:value={bulkEditStatus}
						options={bulkStatusOptions}
						placeholder="No change"
						style="h-10"
					/>
				</div>
			</div>
			<div class="flex justify-end gap-2 pt-1">
				<Button variant="secondary" onclick={() => (bulkEditOpen = false)} class={btnSecondary}
					>Cancel</Button
				>
				<Button onclick={bulkEditApply} class={btnPrimary}>Apply</Button>
			</div>
		</div>
	</div>
{/if}

<QuickStockDrawer
	bind:open={quickStockOpen}
	product={quickStockProduct}
	{locations}
	{suppliers}
	onUpdated={() => loadProductPerPage(pagination.currentPage, pagination.itemsPerPage)}
/>
