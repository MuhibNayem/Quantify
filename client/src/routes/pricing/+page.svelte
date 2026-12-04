<script lang="ts">
	import { onMount } from 'svelte';
	import { goto } from '$app/navigation';
	import { Button } from '$lib/components/ui/button';
	import { Input } from '$lib/components/ui/input';
	import { Select } from '$lib/components/ui/select';
	import { Switch } from '$lib/components/ui/switch';
	import { DateInput } from '$lib/components/ui/date-input';
	import FormDrawer from '$lib/components/ui/form-drawer.svelte';
	import ProductSelector from '$lib/components/ui/product-selector.svelte';
	import EmptyState from '$lib/components/ui/empty-state.svelte';
	import { DataGrid } from '$lib/components/ui/data-grid';
	import { crmApi, pricingApi, productsApi, unitsApi } from '$lib/api/resources';
	import type { Product, ProductUnit, Unit, UserSummary } from '$lib/types';
	import { auth } from '$lib/stores/auth';
	import { settings } from '$lib/stores/settings';
	import { formatCurrency } from '$lib/utils';
	import ProductLink from '$lib/components/products/ProductLink.svelte';
	import { catalogTabHref, subCategoryHref } from '$lib/products/links';
	import { toast } from 'svelte-sonner';
	import {
		BadgeDollarSign,
		Calculator,
		Layers,
		Loader2,
		Pencil,
		Plus,
		RefreshCw,
		Sparkles,
		Tag,
		Trash2,
		UserMinus,
		UserPlus,
		Users
	} from 'lucide-svelte';

	type TabId = 'books' | 'assignments' | 'direct' | 'simulator';

	let activeTab = $state<TabId>('books');
	let books = $state<any[]>([]);
	let rules = $state<any[]>([]);
	let bookCustomers = $state<any[]>([]);
	let directPrices = $state<any[]>([]);
	let products = $state<Product[]>([]);
	let customers = $state<UserSummary[]>([]);
	let allUnits = $state<Unit[]>([]);
	let productUnitsCache = $state<Record<number, ProductUnit[]>>({});

	let selectedBook = $state<any | null>(null);
	let loading = $state(true);
	let loadingRules = $state(false);
	let loadingAssignments = $state(false);
	let loadingDirect = $state(false);
	let saving = $state(false);

	// Drawers
	let bookDrawerOpen = $state(false);
	let editingBookId = $state<number | null>(null);
	let ruleDrawerOpen = $state(false);
	let editingRuleId = $state<number | null>(null);
	let assignDrawerOpen = $state(false);
	let directDrawerOpen = $state(false);
	let editingDirectId = $state<number | null>(null);

	// Forms
	let bookForm = $state({
		code: '',
		name: '',
		description: '',
		currency: $settings.currency_code || 'BDT',
		priority: 10,
		validFrom: '',
		validTo: '',
		isActive: true
	});

	let ruleForm = $state({
		productId: '',
		unitId: '',
		minQuantity: 1,
		maxQuantity: '',
		price: 0,
		priority: 10,
		validFrom: '',
		validTo: '',
		isActive: true
	});

	let assignForm = $state({
		customerId: '',
		priceBookId: '',
		priority: 0
	});

	let directForm = $state({
		customerId: '',
		productId: '',
		unitId: '',
		minQuantity: 0,
		maxQuantity: '',
		price: 0,
		priority: 10,
		validFrom: '',
		validTo: '',
		isActive: true
	});

	// Live Price & UOM Simulator
	let simCustomerId = $state('');
	let simProductId = $state('');
	let simUnitId = $state('');
	let simQuantity = $state<number | string>(1);
	let simLoading = $state(false);
	let simResult = $state<{
		currency: string;
		line: {
			unitPrice: number;
			catalogUnitPrice: number;
			source: string;
			label: string;
			promotionName?: string;
			unitFactor: number;
			baseQuantity: number;
			quantity: number;
		};
	} | null>(null);

	const currencyOptions = [
		{ value: 'BDT', label: 'BDT — Bangladeshi Taka (৳)' },
		{ value: 'USD', label: 'USD — US Dollar ($)' },
		{ value: 'EUR', label: 'EUR — Euro (€)' },
		{ value: 'GBP', label: 'GBP — British Pound (£)' },
		{ value: 'INR', label: 'INR — Indian Rupee (₹)' },
		{ value: 'SAR', label: 'SAR — Saudi Riyal (﷼)' }
	];

	const canWrite = $derived(auth.hasPermission('pricing.write'));

	const productMap = $derived.by(() => {
		const m = new Map<number, Product>();
		for (const p of products) m.set(p.ID, p);
		return m;
	});

	const unitMap = $derived.by(() => {
		const m = new Map<number, Unit>();
		for (const u of allUnits) m.set(u.ID, u);
		return m;
	});

	const customerOptions = $derived([
		{ value: '', label: 'Select a customer...' },
		...customers.map((c) => {
			const name = `${c.FirstName || ''} ${c.LastName || ''}`.trim() || c.Username;
			const contact = c.PhoneNumber || c.Email || '';
			return {
				value: String(c.ID),
				label: contact ? `${name} · ${contact}` : name
			};
		})
	]);

	const simCustomerOptions = $derived([
		{ value: '', label: 'Walk-in customer (catalog / promotions)' },
		...customers.map((c) => {
			const name = `${c.FirstName || ''} ${c.LastName || ''}`.trim() || c.Username;
			const contact = c.PhoneNumber || c.Email || '';
			return {
				value: String(c.ID),
				label: contact ? `${name} · ${contact}` : name
			};
		})
	]);

	const bookOptions = $derived([
		{ value: '', label: 'Select a price book...' },
		...books.map((b) => ({
			value: String(b.ID),
			label: `${b.Name} (${b.Code})`
		}))
	]);

	async function ensureProductUnits(productIdStr: string) {
		const id = Number(productIdStr);
		if (!id || productUnitsCache[id]) return;
		try {
			const list = await unitsApi.productUnits(id, { includeCompatible: true });
			productUnitsCache = {
				...productUnitsCache,
				[id]: Array.isArray(list) ? list.filter((u) => u.IsActive !== false) : []
			};
		} catch {
			productUnitsCache = { ...productUnitsCache, [id]: [] };
		}
	}

	function productBaseSymbol(prod: Product | undefined): string {
		if (!prod) return 'base';
		const p = prod as Product & { BaseUnit?: { Symbol?: string }; BaseUnitSymbol?: string };
		return p.BaseUnit?.Symbol || p.BaseUnitSymbol || 'base';
	}

	function unitOptionsForProduct(productIdStr: string, allUnitsLabel: string) {
		const id = Number(productIdStr);
		const prod = productMap.get(id);
		const baseSym = productBaseSymbol(prod);
		const pus = productUnitsCache[id] || [];
		return [
			{ value: '', label: `${allUnitsLabel} (${baseSym})` },
			...pus.map((pu) => ({
				value: String(pu.UnitID),
				label: `${pu.Unit?.Name ?? pu.Unit?.Symbol ?? `Unit #${pu.UnitID}`} · ${Number(pu.Factor.toFixed(6))} ${baseSym}${pu.Derived ? ' (auto)' : ''}`
			}))
		];
	}

	function unitCatalogPrice(productIdStr: string, unitIdStr: string): number {
		const prod = productMap.get(Number(productIdStr));
		if (!prod) return 0;
		const basePrice = Number(prod.SellingPrice || 0);
		if (!unitIdStr) return basePrice;
		const pus = productUnitsCache[prod.ID] || [];
		const pu = pus.find((u) => String(u.UnitID) === unitIdStr);
		if (!pu) return basePrice;
		return pu.Price > 0 ? pu.Price : Math.round(basePrice * pu.Factor * 10000) / 10000;
	}

	$effect(() => {
		if (ruleForm.productId) void ensureProductUnits(ruleForm.productId);
	});
	$effect(() => {
		if (directForm.productId) void ensureProductUnits(directForm.productId);
	});
	$effect(() => {
		if (simProductId) void ensureProductUnits(simProductId);
	});

	const ruleCatalogPreview = $derived.by(() => {
		const catalog = unitCatalogPrice(ruleForm.productId, ruleForm.unitId);
		const contract = Number(ruleForm.price);
		if (!(catalog > 0) || !Number.isFinite(contract)) return null;
		const diff = catalog - contract;
		const pct = (diff / catalog) * 100;
		return { catalog, diff, pct };
	});

	const directCatalogPreview = $derived.by(() => {
		const catalog = unitCatalogPrice(directForm.productId, directForm.unitId);
		const contract = Number(directForm.price);
		if (!(catalog > 0) || !Number.isFinite(contract)) return null;
		const diff = catalog - contract;
		const pct = (diff / catalog) * 100;
		return { catalog, diff, pct };
	});

	$effect(() => {
		if (!auth.hasPermission('pricing.read')) {
			toast.error('Pricing access is required');
			goto('/');
		}
	});

	function toDateInputValue(iso: string | null | undefined): string {
		if (!iso) return '';
		return String(iso).slice(0, 10);
	}

	function errText(error: unknown, fallback: string): string {
		return (
			(error as { response?: { data?: { error?: string } }; message?: string })?.response?.data
				?.error ||
			(error as { message?: string })?.message ||
			fallback
		);
	}

	async function loadAll() {
		loading = true;
		try {
			const [booksList, prodRes, custRes, unitsList, directList] = await Promise.all([
				pricingApi.listBooks(),
				productsApi.list(1, 200).catch(() => ({ products: [] })),
				crmApi.listCustomers({ page: 1, limit: 200 }).catch(() => ({ users: [] })),
				unitsApi.list().catch(() => []),
				pricingApi.listAllCustomerPrices().catch(() => [])
			]);
			books = booksList;
			products = Array.isArray(prodRes?.products) ? prodRes.products : [];
			customers = Array.isArray(custRes?.users) ? custRes.users : [];
			allUnits = Array.isArray(unitsList) ? unitsList : [];
			directPrices = directList;

			if (selectedBook) {
				selectedBook = books.find((item) => item.ID === selectedBook.ID) ?? books[0] ?? null;
			} else if (books.length > 0) {
				selectedBook = books[0];
			}
			if (selectedBook) {
				await Promise.all([loadRules(selectedBook.ID), loadBookCustomers(selectedBook.ID)]);
			} else {
				rules = [];
				bookCustomers = [];
			}
		} catch (error) {
			toast.error('Could not load pricing data', { description: errText(error, 'Request failed') });
		} finally {
			loading = false;
		}
	}

	async function loadRules(bookId: number) {
		loadingRules = true;
		try {
			rules = await pricingApi.listRules(bookId);
		} catch (error) {
			toast.error('Could not load price rules', { description: errText(error, 'Request failed') });
		} finally {
			loadingRules = false;
		}
	}

	async function loadBookCustomers(bookId: number) {
		loadingAssignments = true;
		try {
			bookCustomers = await pricingApi.listBookCustomers(bookId);
		} catch {
			bookCustomers = [];
		} finally {
			loadingAssignments = false;
		}
	}

	async function loadDirectPrices() {
		loadingDirect = true;
		try {
			directPrices = await pricingApi.listAllCustomerPrices();
		} catch (error) {
			toast.error('Could not load customer rates', { description: errText(error, 'Request failed') });
		} finally {
			loadingDirect = false;
		}
	}

	async function selectBook(item: any) {
		selectedBook = item;
		await Promise.all([loadRules(item.ID), loadBookCustomers(item.ID)]);
	}

	// ── Price Book CRUD ──────────────────────────────────────────────
	function openCreateBook() {
		editingBookId = null;
		bookForm = {
			code: '',
			name: '',
			description: '',
			currency: $settings.currency_code || 'BDT',
			priority: 10,
			validFrom: '',
			validTo: '',
			isActive: true
		};
		bookDrawerOpen = true;
	}

	function openEditBook(item: any) {
		editingBookId = item.ID;
		bookForm = {
			code: item.Code || '',
			name: item.Name || '',
			description: item.Description || '',
			currency: item.Currency || $settings.currency_code || 'BDT',
			priority: Number(item.Priority || 0),
			validFrom: toDateInputValue(item.ValidFrom),
			validTo: toDateInputValue(item.ValidTo),
			isActive: Boolean(item.IsActive)
		};
		bookDrawerOpen = true;
	}

	async function saveBook(e: SubmitEvent) {
		e.preventDefault();
		if (!bookForm.code.trim() || !bookForm.name.trim()) {
			toast.warning('Code and name are required');
			return;
		}
		saving = true;
		try {
			const payload = {
				code: bookForm.code.trim(),
				name: bookForm.name.trim(),
				description: bookForm.description.trim(),
				currency: bookForm.currency.trim().toUpperCase() || $settings.currency_code || 'BDT',
				priority: Number(bookForm.priority) || 0,
				isActive: bookForm.isActive,
				...(bookForm.validFrom ? { validFrom: new Date(`${bookForm.validFrom}T00:00:00Z`).toISOString() } : { validFrom: null }),
				...(bookForm.validTo ? { validTo: new Date(`${bookForm.validTo}T23:59:59Z`).toISOString() } : { validTo: null })
			};
			if (editingBookId) {
				await pricingApi.updateBook(editingBookId, payload);
				toast.success('Price book updated');
			} else {
				const created = await pricingApi.createBook(payload);
				toast.success('Price book created');
				if (created?.ID) selectedBook = created;
			}
			bookDrawerOpen = false;
			await loadAll();
		} catch (error) {
			toast.error('Could not save price book', { description: errText(error, 'Request failed') });
		} finally {
			saving = false;
		}
	}

	async function toggleBookActive(item: any) {
		try {
			await pricingApi.updateBook(item.ID, {
				code: item.Code,
				name: item.Name,
				description: item.Description || '',
				currency: item.Currency || $settings.currency_code || 'BDT',
				priority: Number(item.Priority || 0),
				isActive: !item.IsActive,
				validFrom: item.ValidFrom || null,
				validTo: item.ValidTo || null
			});
			toast.success(`${item.Name} ${!item.IsActive ? 'activated' : 'paused'}`);
			await loadAll();
		} catch (error) {
			toast.error('Could not toggle price book', { description: errText(error, 'Request failed') });
		}
	}

	async function deleteBook(item: any) {
		if (!confirm(`Delete price book "${item.Name}" (${item.Code})?`)) return;
		try {
			await pricingApi.deleteBook(item.ID);
			toast.success('Price book deleted');
			if (selectedBook?.ID === item.ID) selectedBook = null;
			await loadAll();
		} catch (error) {
			toast.error('Could not delete price book', { description: errText(error, 'Request failed') });
		}
	}

	// ── Price Rule CRUD ──────────────────────────────────────────────
	function openCreateRule() {
		if (!selectedBook) {
			toast.warning('Select a price book first');
			return;
		}
		editingRuleId = null;
		ruleForm = {
			productId: '',
			unitId: '',
			minQuantity: 1,
			maxQuantity: '',
			price: 0,
			priority: 10,
			validFrom: '',
			validTo: '',
			isActive: true
		};
		ruleDrawerOpen = true;
	}

	function openEditRule(tier: any) {
		editingRuleId = tier.ID;
		ruleForm = {
			productId: tier.ProductID ? String(tier.ProductID) : '',
			unitId: tier.UnitID ? String(tier.UnitID) : '',
			minQuantity: Number(tier.MinQuantity ?? 0),
			maxQuantity: tier.MaxQuantity != null ? String(tier.MaxQuantity) : '',
			price: Number(tier.Price ?? 0),
			priority: Number(tier.Priority ?? 0),
			validFrom: toDateInputValue(tier.ValidFrom),
			validTo: toDateInputValue(tier.ValidTo),
			isActive: tier.IsActive !== false
		};
		if (ruleForm.productId) void ensureProductUnits(ruleForm.productId);
		ruleDrawerOpen = true;
	}

	async function saveRule(e: SubmitEvent) {
		e.preventDefault();
		if (!selectedBook || !Number(ruleForm.productId) || !(Number(ruleForm.price) >= 0)) {
			toast.warning('Select a product and enter a valid contract price');
			return;
		}
		saving = true;
		try {
			const maxQtyNum =
				String(ruleForm.maxQuantity ?? '').trim() !== '' ? Number(ruleForm.maxQuantity) : null;
			const payload = {
				productId: Number(ruleForm.productId),
				unitId: ruleForm.unitId ? Number(ruleForm.unitId) : null,
				minQuantity: Number(ruleForm.minQuantity) || 0,
				maxQuantity: maxQtyNum != null && Number.isFinite(maxQtyNum) ? maxQtyNum : null,
				price: Number(ruleForm.price),
				priority: Number(ruleForm.priority) || 0,
				isActive: ruleForm.isActive,
				validFrom: ruleForm.validFrom
					? new Date(`${ruleForm.validFrom}T00:00:00Z`).toISOString()
					: null,
				validTo: ruleForm.validTo ? new Date(`${ruleForm.validTo}T23:59:59Z`).toISOString() : null
			};
			if (editingRuleId) {
				await pricingApi.updateRule(editingRuleId, payload);
				toast.success('Price rule updated');
			} else {
				await pricingApi.createRule(selectedBook.ID, payload);
				toast.success('Price rule added');
			}
			ruleDrawerOpen = false;
			await loadRules(selectedBook.ID);
		} catch (error) {
			toast.error('Could not save price rule', { description: errText(error, 'Request failed') });
		} finally {
			saving = false;
		}
	}

	async function deleteRule(tier: any) {
		if (!selectedBook) return;
		if (!confirm('Delete this price tier rule?')) return;
		try {
			await pricingApi.deleteRule(tier.ID);
			toast.success('Price rule deleted');
			await loadRules(selectedBook.ID);
		} catch (error) {
			toast.error('Could not delete rule', { description: errText(error, 'Request failed') });
		}
	}

	// ── Customer Book Assignments ────────────────────────────────────
	function openAssignDrawer() {
		assignForm = {
			customerId: '',
			priceBookId: selectedBook ? String(selectedBook.ID) : books[0] ? String(books[0].ID) : '',
			priority: 0
		};
		assignDrawerOpen = true;
	}

	async function assignBook(e: SubmitEvent) {
		e.preventDefault();
		if (!Number(assignForm.customerId) || !Number(assignForm.priceBookId)) {
			toast.warning('Select both a customer and a price book');
			return;
		}
		saving = true;
		try {
			await pricingApi.assignCustomerBook(Number(assignForm.customerId), {
				priceBookId: Number(assignForm.priceBookId),
				priority: Number(assignForm.priority) || 0,
				isActive: true
			});
			toast.success('Price book assigned to customer');
			assignDrawerOpen = false;
			if (selectedBook) await loadBookCustomers(selectedBook.ID);
		} catch (error) {
			toast.error('Could not assign price book', { description: errText(error, 'Request failed') });
		} finally {
			saving = false;
		}
	}

	async function removeAssignment(assignment: any) {
		if (!confirm(`Unassign ${assignment.CustomerName} from this price book?`)) return;
		try {
			await pricingApi.deleteCustomerBook(assignment.ID);
			toast.success('Customer unassigned from price book');
			if (selectedBook) await loadBookCustomers(selectedBook.ID);
		} catch (error) {
			toast.error('Could not unassign customer', { description: errText(error, 'Request failed') });
		}
	}

	// ── Direct Customer Rates CRUD ───────────────────────────────────
	function openCreateDirect() {
		editingDirectId = null;
		directForm = {
			customerId: '',
			productId: '',
			unitId: '',
			minQuantity: 0,
			maxQuantity: '',
			price: 0,
			priority: 10,
			validFrom: '',
			validTo: '',
			isActive: true
		};
		directDrawerOpen = true;
	}

	function openEditDirect(row: any) {
		editingDirectId = row.ID;
		directForm = {
			customerId: String(row.CustomerID),
			productId: String(row.ProductID),
			unitId: row.UnitID ? String(row.UnitID) : '',
			minQuantity: Number(row.MinQuantity ?? 0),
			maxQuantity: row.MaxQuantity != null ? String(row.MaxQuantity) : '',
			price: Number(row.Price ?? 0),
			priority: Number(row.Priority ?? 10),
			validFrom: toDateInputValue(row.ValidFrom),
			validTo: toDateInputValue(row.ValidTo),
			isActive: row.IsActive !== false
		};
		if (directForm.productId) void ensureProductUnits(directForm.productId);
		directDrawerOpen = true;
	}

	async function saveDirectRate(e: SubmitEvent) {
		e.preventDefault();
		if (!Number(directForm.customerId) || !Number(directForm.productId) || !(Number(directForm.price) >= 0)) {
			toast.warning('Select a customer, product, and valid rate');
			return;
		}
		saving = true;
		try {
			const maxQtyNum =
				String(directForm.maxQuantity ?? '').trim() !== '' ? Number(directForm.maxQuantity) : null;
			const payload = {
				productId: Number(directForm.productId),
				unitId: directForm.unitId ? Number(directForm.unitId) : null,
				minQuantity: Number(directForm.minQuantity) || 0,
				maxQuantity: maxQtyNum != null && Number.isFinite(maxQtyNum) ? maxQtyNum : null,
				price: Number(directForm.price),
				priority: Number(directForm.priority) || 0,
				isActive: directForm.isActive,
				validFrom: directForm.validFrom
					? new Date(`${directForm.validFrom}T00:00:00Z`).toISOString()
					: null,
				validTo: directForm.validTo
					? new Date(`${directForm.validTo}T23:59:59Z`).toISOString()
					: null
			};
			if (editingDirectId) {
				await pricingApi.updateCustomerPrice(editingDirectId, payload);
				toast.success('Customer rate updated');
			} else {
				await pricingApi.createCustomerPrice(Number(directForm.customerId), payload);
				toast.success('Customer rate created');
			}
			directDrawerOpen = false;
			await loadDirectPrices();
		} catch (error) {
			toast.error('Could not save customer rate', { description: errText(error, 'Request failed') });
		} finally {
			saving = false;
		}
	}

	async function deleteDirectRate(row: any) {
		if (!confirm(`Delete custom rate for ${row.CustomerName} on ${row.ProductName}?`)) return;
		try {
			await pricingApi.deleteCustomerPrice(row.ID);
			toast.success('Customer rate deleted');
			await loadDirectPrices();
		} catch (error) {
			toast.error('Could not delete customer rate', { description: errText(error, 'Request failed') });
		}
	}

	// ── Live Price & UOM Simulator ───────────────────────────────────
	async function runSimulator(e: SubmitEvent) {
		e.preventDefault();
		const pid = Number(simProductId);
		const qty = Number(simQuantity);
		if (!pid || !(qty > 0)) {
			toast.warning('Choose a product and positive quantity to simulate');
			return;
		}
		simLoading = true;
		try {
			const res = await pricingApi.quote({
				customerId: simCustomerId ? Number(simCustomerId) : null,
				items: [
					{
						productId: pid,
						quantity: qty,
						...(simUnitId ? { unitId: Number(simUnitId) } : {})
					}
				]
			});
			if (res.items?.[0]) {
				simResult = { currency: res.currency, line: res.items[0] };
			}
		} catch (error) {
			simResult = null;
			toast.error('Quote simulation failed', { description: errText(error, 'Request failed') });
		} finally {
			simLoading = false;
		}
	}

	onMount(loadAll);
</script>

<div class="mx-auto w-full max-w-7xl space-y-5 px-4 py-7 sm:px-6 lg:px-8">
	<header class="page-header" data-animate="fade-up">
		<div>
			<p class="flex items-center gap-2 overline">
				<span class="inline-flex rounded-md bg-primary/10 p-1.5 text-primary">
					<BadgeDollarSign class="h-3.5 w-3.5" />
				</span>
				Commercial · Dynamic Pricing & UOM Contracts
			</p>
			<h1 class="page-title mt-1">Pricing & Customer Contracts</h1>
			<p class="page-sub">
				Manage wholesale price books, unit-aware tiers (coil, m, cm, mm, box), customer assignments,
				and live quote verification.
			</p>
		</div>

		<div class="flex flex-wrap items-center gap-2">
			<Button variant="outline" onclick={loadAll} disabled={loading} class="gap-1.5">
				<RefreshCw class="h-3.5 w-3.5 {loading ? 'animate-spin' : ''}" />
				Refresh
			</Button>
			{#if canWrite}
				<Button
					variant="outline"
					onclick={openAssignDrawer}
					disabled={books.length === 0}
					class="gap-1.5"
				>
					<UserPlus class="h-3.5 w-3.5" />
					Assign Customer
				</Button>
				<Button variant="outline" onclick={openCreateDirect} class="gap-1.5">
					<Sparkles class="h-3.5 w-3.5" />
					Direct Rate
				</Button>
				<Button class="btn-soothe gap-1.5" onclick={openCreateBook}>
					<Plus class="h-4 w-4" />
					New Price Book
				</Button>
			{/if}
		</div>
	</header>

	<!-- Accessible Single-Row Tablist -->
	<div
		role="tablist"
		aria-label="Pricing workspace sections"
		class="flex gap-1 overflow-x-auto border-b border-border/75"
	>
		{#each [
			{ id: 'books', label: 'Price Books & Rules', count: books.length, icon: Layers },
			{ id: 'assignments', label: 'Customer Assignments', count: bookCustomers.length, icon: Users },
			{ id: 'direct', label: 'Direct Customer Rates', count: directPrices.length, icon: Tag },
			{ id: 'simulator', label: 'Live Price Simulator', count: null, icon: Calculator }
		] as tab (tab.id)}
			{@const TabIcon = tab.icon}
			{@const isSelected = activeTab === tab.id}
			<button
				type="button"
				role="tab"
				id="pricing-tab-{tab.id}"
				aria-selected={isSelected}
				onclick={() => (activeTab = tab.id as TabId)}
				class="relative flex shrink-0 items-center gap-2 px-4 py-2.5 text-sm font-medium transition-colors {isSelected
					? 'text-primary'
					: 'text-muted-foreground hover:text-foreground'}"
			>
				<TabIcon class="h-4 w-4" />
				<span>{tab.label}</span>
				{#if tab.count !== null}
					<span class="rounded-full bg-muted px-1.5 py-0.5 font-mono text-[11px] font-semibold">
						{tab.count}
					</span>
				{/if}
				{#if isSelected}
					<span
						aria-hidden="true"
						class="absolute right-0 bottom-0 left-0 h-0.5 rounded-full bg-primary"
					></span>
				{/if}
			</button>
		{/each}
	</div>

	<!-- TAB 1: Price Books & Rules -->
	{#if activeTab === 'books'}
		<div
			role="tabpanel"
			aria-labelledby="pricing-tab-books"
			class="grid gap-5 lg:grid-cols-[minmax(0,0.95fr)_minmax(0,1.65fr)]"
		>
			<!-- Left Column: Price Books -->
			<section class="panel overflow-hidden">
				<div class="panel-header">
					<div>
						<h2 class="section-title">Price Books</h2>
						<p class="text-xs text-muted-foreground">Select a rate card to edit tiers or customers.</p>
					</div>
					<span class="badge-neutral num-mono">{books.length}</span>
				</div>
				<div class="panel-body">
					{#if loading}
						<div class="flex items-center gap-2 py-8 text-sm text-muted-foreground">
							<Loader2 class="h-4 w-4 animate-spin text-primary" /> Loading price books…
						</div>
					{:else if books.length === 0}
						<EmptyState
							icon={Tag}
							title="No price books yet"
							description="Create your first price book for contractors, VIP buyers, or wholesale quantities."
							actionLabel={canWrite ? 'New Price Book' : ''}
							onAction={openCreateBook}
						/>
					{:else}
						<div class="space-y-2.5">
							{#each books as item (item.ID)}
								<div
									class="rounded-xl border p-3.5 transition-all {selectedBook?.ID === item.ID
										? 'border-primary/50 bg-primary/[0.07] shadow-xs'
										: 'border-border/70 bg-background/35 hover:border-border hover:bg-muted/35'}"
								>
									<button
										type="button"
										class="w-full text-left"
										onclick={() => void selectBook(item)}
									>
										<div class="flex items-center justify-between gap-2">
											<span class="font-semibold text-foreground">{item.Name}</span>
											<span class="badge-neutral num-mono text-[11px]">{item.Code}</span>
										</div>
										<div class="mt-1.5 flex flex-wrap items-center gap-2 text-xs text-muted-foreground">
											<span class="num-mono font-medium text-foreground/80">{item.Currency}</span>
											<span aria-hidden="true">·</span>
											<span>Priority {item.Priority}</span>
											<span aria-hidden="true">·</span>
											<span class={item.IsActive ? 'font-medium text-success' : 'text-muted-foreground'}>
												{item.IsActive ? 'Active' : 'Paused'}
											</span>
										</div>
									</button>

									{#if canWrite}
										<div class="mt-2.5 flex items-center justify-end gap-1.5 border-t border-border/50 pt-2">
											<button
												type="button"
												onclick={() => void toggleBookActive(item)}
												class="rounded-md px-2 py-1 text-[11px] font-medium text-muted-foreground hover:bg-muted hover:text-foreground"
											>
												{item.IsActive ? 'Pause' : 'Activate'}
											</button>
											<button
												type="button"
												onclick={() => openEditBook(item)}
												class="inline-flex items-center gap-1 rounded-md px-2 py-1 text-[11px] font-medium text-primary hover:bg-primary/10"
											>
												<Pencil class="h-3 w-3" /> Edit
											</button>
											<button
												type="button"
												onclick={() => void deleteBook(item)}
												aria-label={`Delete ${item.Name}`}
												class="inline-flex items-center gap-1 rounded-md px-2 py-1 text-[11px] font-medium text-danger hover:bg-danger/10"
											>
												<Trash2 class="h-3 w-3" />
											</button>
										</div>
									{/if}
								</div>
							{/each}
						</div>
					{/if}
				</div>
			</section>

			<!-- Right Column: Selected Book Rules -->
			<section class="panel overflow-hidden">
				<div class="panel-header flex-wrap items-center gap-3">
					<div>
						<h2 class="section-title">
							{selectedBook ? `${selectedBook.Name} Rules` : 'Price Rules'}
						</h2>
						<p class="text-xs text-muted-foreground">
							{selectedBook
								? 'Unit-agnostic tiers evaluate base quantity (e.g. 1 coil = 100 m triggers a 50+ m tier).'
								: 'Choose a price book on the left to manage its rules.'}
						</p>
					</div>
					{#if selectedBook && canWrite}
						<Button size="sm" class="btn-soothe h-9 gap-1.5" onclick={openCreateRule}>
							<Plus class="h-3.5 w-3.5" />
							Add Price Tier
						</Button>
					{/if}
				</div>

				{#if !selectedBook}
					<EmptyState
						icon={Layers}
						title="Select a price book"
						description="Click any price book on the left to inspect product overrides and quantity tiers."
					/>
				{:else if loadingRules}
					<div class="flex items-center gap-2 p-8 text-sm text-muted-foreground">
						<Loader2 class="h-4 w-4 animate-spin text-primary" /> Loading rules…
					</div>
				{:else if rules.length === 0}
					<EmptyState
						icon={BadgeDollarSign}
						title="No rules in this price book"
						description="Add product contract prices, selling-unit overrides, or bulk quantity tiers."
						actionLabel={canWrite ? 'Add Price Tier' : ''}
						onAction={openCreateRule}
					/>
				{:else}
					<DataGrid
						caption="Price Book Rules"
						rows={rules}
						columns={[
							{
								key: 'target',
								label: 'Product / Target',
								type: 'text',
								hideable: false,
								accessor: (tier: any) => {
									const p = tier.ProductID ? productMap.get(tier.ProductID) : undefined;
									if (p) return `${p.Name} ${p.SKU}`;
									return tier.ProductID
										? `Product #${tier.ProductID}`
										: tier.CategoryID
											? `Category #${tier.CategoryID}`
											: `Sub-Category #${tier.SubCategoryID}`;
								}
							},
							{
								key: 'unit',
								label: 'Unit',
								type: 'text',
								accessor: (t: any) =>
									t.UnitID ? unitMap.get(t.UnitID)?.Symbol || `Unit #${t.UnitID}` : 'All (Base)'
							},
							{
								key: 'tier',
								label: 'Qty Tier',
								type: 'number',
								accessor: (t: any) => Number(t.MinQuantity) || 0
							},
							{
								key: 'price',
								label: 'Contract Price',
								type: 'currency',
								accessor: (t: any) => Number(t.Price) || 0
							},
							{
								key: 'actions',
								label: 'Actions',
								align: 'right',
								sortable: false,
								filterable: false,
								hideable: false
							}
						]}
						getRowKey={(tier: any) => tier.ID}
						pageSize={10}
						searchPlaceholder="Search product, SKU, or unit…"
						exportFilename="price-book-rules"
						itemLabel="rules"
					>
						{#snippet cell({ row: tier, column })}
							{@const prod = tier.ProductID ? productMap.get(tier.ProductID) : undefined}
							{@const u = tier.UnitID ? unitMap.get(tier.UnitID) : undefined}
							{#if column.key === 'target'}
								{#if prod}
									<ProductLink product={prod} tab="performance" showSku skuBelow />
								{:else if tier.ProductID}
									<ProductLink id={tier.ProductID} tab="performance" />
								{:else if tier.SubCategoryID}
									<a href={subCategoryHref(tier.SubCategoryID)} class="num-mono text-sm font-medium text-primary hover:underline">
										Sub-Category #{tier.SubCategoryID}
									</a>
								{:else if tier.CategoryID}
									<a href={catalogTabHref('categories')} class="num-mono text-sm font-medium text-primary hover:underline">
										Category #{tier.CategoryID}
									</a>
								{:else}
									<span class="num-mono text-sm">—</span>
								{/if}
							{:else if column.key === 'unit'}
								{#if u}
									<span class="rounded bg-indigo-500/12 px-1.5 py-0.5 text-xs font-semibold text-indigo-700">
										{u.Name} ({u.Symbol})
									</span>
								{:else}
									<span class="text-xs text-muted-foreground">
										All units ({productBaseSymbol(prod)})
									</span>
								{/if}
							{:else if column.key === 'tier'}
								<span class="num-mono text-xs">
									{tier.MinQuantity} – {tier.MaxQuantity ?? '∞'}
								</span>
							{:else if column.key === 'price'}
								<span class="num-mono font-semibold text-primary">
									{formatCurrency(Number(tier.Price) || 0)}
								</span>
							{:else if column.key === 'actions'}
								{#if canWrite}
									<div class="inline-flex items-center gap-1">
										<Button
											type="button"
											size="sm"
											variant="ghost"
											class="h-7 px-2 text-xs text-primary hover:bg-primary/10"
											onclick={() => openEditRule(tier)}
										>
											<Pencil class="h-3 w-3" />
										</Button>
										<Button
											type="button"
											size="sm"
											variant="ghost"
											class="h-7 px-2 text-xs text-danger hover:bg-danger/10"
											aria-label="Delete rule"
											onclick={() => void deleteRule(tier)}
										>
											<Trash2 class="h-3 w-3" />
										</Button>
									</div>
								{/if}
							{/if}
						{/snippet}
					</DataGrid>
				{/if}
			</section>
		</div>
	{:else if activeTab === 'assignments'}
		<!-- TAB 2: Customer Assignments -->
		<div role="tabpanel" aria-labelledby="pricing-tab-assignments" class="space-y-4">
			<section class="panel overflow-hidden">
				<div class="panel-header flex-wrap gap-3">
					<div class="flex flex-wrap items-center gap-3">
						<div>
							<h2 class="section-title">Assigned Customers</h2>
							<p class="text-xs text-muted-foreground">
								Customers linked to a price book receive its contract rates automatically at POS.
							</p>
						</div>
						{#if books.length > 0}
							<div class="w-64">
								<Select
									value={selectedBook ? String(selectedBook.ID) : ''}
									options={bookOptions}
									placeholder="Select price book"
									style="h-9 text-xs"
									onchange={(val) => {
										const match = books.find((b) => String(b.ID) === val);
										if (match) void selectBook(match);
									}}
								/>
							</div>
						{/if}
					</div>
					{#if canWrite && selectedBook}
						<Button size="sm" class="btn-soothe h-9 gap-1.5" onclick={openAssignDrawer}>
							<UserPlus class="h-3.5 w-3.5" />
							Assign Customer
						</Button>
					{/if}
				</div>

				{#if loadingAssignments}
					<div class="flex items-center gap-2 p-8 text-sm text-muted-foreground">
						<Loader2 class="h-4 w-4 animate-spin text-primary" /> Loading customer assignments…
					</div>
				{:else if bookCustomers.length === 0}
					<EmptyState
						icon={Users}
						title="No customers assigned to this book"
						description="Assign B2B, contractor, or VIP customers so their contract tiers activate automatically."
						actionLabel={canWrite && selectedBook ? 'Assign Customer' : ''}
						onAction={openAssignDrawer}
					/>
				{:else}
					<DataGrid
						caption="Assigned Customers"
						rows={bookCustomers}
						columns={[
							{ key: 'name', label: 'Customer', type: 'text', hideable: false, accessor: (a: any) => a.CustomerName },
							{ key: 'contact', label: 'Contact', type: 'text', accessor: (a: any) => a.CustomerPhone || a.CustomerEmail || a.CustomerUsername },
							{ key: 'priority', label: 'Priority', type: 'number', accessor: (a: any) => Number(a.Priority || 0) },
							{ key: 'status', label: 'Status', type: 'text', accessor: (a: any) => (a.IsActive ? 'Active' : 'Inactive') },
							{ key: 'actions', label: 'Actions', align: 'right', sortable: false, filterable: false, hideable: false }
						]}
						getRowKey={(a: any) => a.ID}
						pageSize={10}
						searchPlaceholder="Search assigned customer…"
						itemLabel="customers"
					>
						{#snippet cell({ row: a, column })}
							{#if column.key === 'name'}
								<div class="font-medium text-foreground">{a.CustomerName}</div>
								<div class="text-xs text-muted-foreground">@{a.CustomerUsername}</div>
							{:else if column.key === 'contact'}
								<span class="num-mono text-xs text-muted-foreground">
									{a.CustomerPhone || a.CustomerEmail || '—'}
								</span>
							{:else if column.key === 'priority'}
								<span class="num-mono text-xs">{a.Priority}</span>
							{:else if column.key === 'status'}
								<span class={a.IsActive ? 'badge-success' : 'badge-neutral'}>
									{a.IsActive ? 'Active' : 'Inactive'}
								</span>
							{:else if column.key === 'actions'}
								{#if canWrite}
									<Button
										type="button"
										size="sm"
										variant="ghost"
										class="h-7 gap-1 px-2 text-xs text-danger hover:bg-danger/10"
										onclick={() => void removeAssignment(a)}
									>
										<UserMinus class="h-3.5 w-3.5" />
										Unassign
									</Button>
								{/if}
							{/if}
						{/snippet}
					</DataGrid>
				{/if}
			</section>
		</div>
	{:else if activeTab === 'direct'}
		<!-- TAB 3: Direct Customer Rates (including POS-saved negotiated rates) -->
		<div role="tabpanel" aria-labelledby="pricing-tab-direct" class="space-y-4">
			<section class="panel overflow-hidden">
				<div class="panel-header flex-wrap gap-3">
					<div>
						<h2 class="section-title">Direct Customer Rates</h2>
						<p class="text-xs text-muted-foreground">
							Per-customer negotiated product rates (including rates saved from POS bargaining).
							Deeper wholesale Price Book volume tiers still apply automatically when cheaper.
						</p>
					</div>
					{#if canWrite}
						<Button size="sm" class="btn-soothe h-9 gap-1.5" onclick={openCreateDirect}>
							<Plus class="h-3.5 w-3.5" />
							Add Direct Rate
						</Button>
					{/if}
				</div>

				{#if loadingDirect}
					<div class="flex items-center gap-2 p-8 text-sm text-muted-foreground">
						<Loader2 class="h-4 w-4 animate-spin text-primary" /> Loading customer rates…
					</div>
				{:else if directPrices.length === 0}
					<EmptyState
						icon={Tag}
						title="No direct customer rates yet"
						description="Create a negotiated per-customer price here or tick 'Save as default customer rate' during POS bargaining."
						actionLabel={canWrite ? 'Add Direct Rate' : ''}
						onAction={openCreateDirect}
					/>
				{:else}
					<DataGrid
						caption="Direct Customer Rates"
						rows={directPrices}
						columns={[
							{ key: 'customer', label: 'Customer', type: 'text', hideable: false, accessor: (r: any) => r.CustomerName },
							{ key: 'product', label: 'Product', type: 'text', hideable: false, accessor: (r: any) => `${r.ProductName} ${r.ProductSKU}` },
							{ key: 'unit', label: 'Unit', type: 'text', accessor: (r: any) => r.UnitSymbol || r.BaseUnitSymbol || 'Base' },
							{ key: 'tier', label: 'Qty Tier', type: 'number', accessor: (r: any) => Number(r.MinQuantity || 0) },
							{ key: 'price', label: 'Customer Rate', type: 'currency', accessor: (r: any) => Number(r.Price || 0) },
							{ key: 'actions', label: 'Actions', align: 'right', sortable: false, filterable: false, hideable: false }
						]}
						getRowKey={(r: any) => r.ID}
						pageSize={10}
						searchPlaceholder="Search customer, product, or SKU…"
						itemLabel="rates"
					>
						{#snippet cell({ row: r, column })}
							{#if column.key === 'customer'}
								<div class="font-medium text-foreground">{r.CustomerName}</div>
								{#if r.CustomerPhone}
									<div class="num-mono text-xs text-muted-foreground">{r.CustomerPhone}</div>
								{/if}
							{:else if column.key === 'product'}
								<ProductLink
									id={r.ProductID}
									sku={r.ProductSKU}
									name={r.ProductName}
									tab="performance"
								/>
								<div class="num-mono text-xs text-muted-foreground">
									{r.ProductSKU} · Catalog {formatCurrency(Number(r.CatalogPrice || 0))}
								</div>
							{:else if column.key === 'unit'}
								{#if r.UnitID}
									<span class="rounded bg-violet-500/12 px-1.5 py-0.5 text-xs font-semibold text-violet-700">
										{r.UnitName || r.UnitSymbol}
									</span>
								{:else}
									<span class="text-xs text-muted-foreground">All ({r.BaseUnitSymbol || 'base'})</span>
								{/if}
							{:else if column.key === 'tier'}
								<span class="num-mono text-xs">{r.MinQuantity} – {r.MaxQuantity ?? '∞'}</span>
							{:else if column.key === 'price'}
								<span class="num-mono font-semibold text-violet-700">
									{formatCurrency(Number(r.Price || 0))}
								</span>
							{:else if column.key === 'actions'}
								{#if canWrite}
									<div class="inline-flex items-center gap-1">
										<Button
											type="button"
											size="sm"
											variant="ghost"
											class="h-7 px-2 text-xs text-primary hover:bg-primary/10"
											onclick={() => openEditDirect(r)}
										>
											<Pencil class="h-3 w-3" />
										</Button>
										<Button
											type="button"
											size="sm"
											variant="ghost"
											class="h-7 px-2 text-xs text-danger hover:bg-danger/10"
											aria-label="Delete customer rate"
											onclick={() => void deleteDirectRate(r)}
										>
											<Trash2 class="h-3 w-3" />
										</Button>
									</div>
								{/if}
							{/if}
						{/snippet}
					</DataGrid>
				{/if}
			</section>
		</div>
	{:else}
		<!-- TAB 4: Live Price & UOM Quote Simulator -->
		<div
			role="tabpanel"
			aria-labelledby="pricing-tab-simulator"
			class="grid gap-5 lg:grid-cols-[minmax(0,1fr)_minmax(0,1fr)]"
		>
			<section class="panel p-5">
				<h2 class="section-title">Live Price & Unit Quote Simulator</h2>
				<p class="mt-1 text-xs text-muted-foreground">
					Test the exact live backend pricing & unit-conversion engine (Price Books, Customer Rates,
					Promotions, and Coil / m / cm / mm conversions) before checking out.
				</p>

				<form onsubmit={runSimulator} class="mt-4 space-y-4">
					<div>
						<label class="field-label">Customer</label>
						<Select
							bind:value={simCustomerId}
							options={simCustomerOptions}
							placeholder="Walk-in customer"
							style="h-10"
						/>
					</div>

					<div>
						<label class="field-label">
							Product <span class="text-danger" aria-hidden="true">*</span>
						</label>
						<ProductSelector
							bind:value={simProductId}
							placeholder="Search wire, grocery, or any product…"
							className="w-full"
							onSelect={() => {
								simUnitId = '';
								simResult = null;
							}}
						/>
					</div>

					<div class="grid grid-cols-1 gap-3 sm:grid-cols-2">
						<div>
							<label class="field-label">Selling Unit</label>
							<Select
								bind:value={simUnitId}
								options={unitOptionsForProduct(simProductId, 'Base unit')}
								placeholder="Base unit"
								style="h-10"
							/>
						</div>
						<div>
							<label for="sim-qty" class="field-label">Quantity</label>
							<Input
								id="sim-qty"
								type="number"
								min="0.0001"
								step="any"
								inputmode="decimal"
								bind:value={simQuantity}
								class="glass-input num-mono h-10"
							/>
						</div>
					</div>

					<Button type="submit" class="btn-soothe h-10 w-full gap-2" disabled={simLoading || !simProductId}>
						{#if simLoading}
							<Loader2 class="h-4 w-4 animate-spin" />
							Calculating…
						{:else}
							<Calculator class="h-4 w-4" />
							Simulate Live Quote
						{/if}
					</Button>
				</form>
			</section>

			<section class="panel p-5">
				<h2 class="section-title">Resolved Quote Result</h2>
				{#if !simResult}
					<div class="flex min-h-52 flex-col items-center justify-center text-center text-sm text-muted-foreground">
						<Calculator class="mb-2 h-7 w-7 opacity-40" />
						Pick a product, unit (e.g. Coil, cm, mm), and quantity to inspect the exact resolved price.
					</div>
				{:else}
					{@const line = simResult.line}
					{@const lineTotal = Math.round(line.unitPrice * line.quantity * 100) / 100}
					{@const catalogTotal = Math.round(line.catalogUnitPrice * line.quantity * 100) / 100}
					{@const saved = Math.round((catalogTotal - lineTotal) * 100) / 100}
					{@const prod = productMap.get(Number(simProductId))}
					<div class="mt-4 space-y-4">
						<div class="flex flex-wrap items-center justify-between gap-2 rounded-xl border border-primary/25 bg-primary/[0.06] p-4">
							<div>
								<p class="overline">Effective Unit Price</p>
								<p class="font-display mt-1 text-2xl font-bold text-foreground num-mono">
									{formatCurrency(line.unitPrice)}
								</p>
							</div>
							<div class="text-right">
								<span
									class="inline-flex rounded-full px-2.5 py-1 text-xs font-semibold {line.source === 'price_book'
										? 'bg-indigo-500/15 text-indigo-700'
										: line.source === 'customer_price'
											? 'bg-violet-500/15 text-violet-700'
											: line.source === 'promotion'
												? 'bg-emerald-500/15 text-emerald-700'
												: 'bg-muted text-muted-foreground'}"
								>
									{line.source === 'price_book'
										? `Price Book · ${line.label}`
										: line.source === 'customer_price'
											? 'Direct Customer Rate'
											: line.source === 'promotion'
												? `Promotion · ${line.promotionName || line.label}`
												: 'Catalog Price'}
								</span>
								{#if saved > 0}
									<p class="mt-1 text-xs font-semibold text-success">
										Saves {formatCurrency(saved)} vs catalog
									</p>
								{/if}
							</div>
						</div>

						<div class="grid grid-cols-2 gap-3 text-xs">
							<div class="rounded-lg border border-border/70 bg-background/50 p-3">
								<p class="text-muted-foreground">Catalog Unit Price</p>
								<p class="num-mono mt-0.5 text-sm font-semibold text-foreground">
									{formatCurrency(line.catalogUnitPrice)}
								</p>
							</div>
							<div class="rounded-lg border border-border/70 bg-background/50 p-3">
								<p class="text-muted-foreground">Line Total ({line.quantity} qty)</p>
								<p class="num-mono mt-0.5 text-sm font-semibold text-foreground">
									{formatCurrency(lineTotal)}
								</p>
							</div>
							<div class="rounded-lg border border-border/70 bg-background/50 p-3">
								<p class="text-muted-foreground">Unit Factor</p>
								<p class="num-mono mt-0.5 text-sm font-semibold text-foreground">
									×{Number(line.unitFactor.toFixed(6))}
								</p>
							</div>
							<div class="rounded-lg border border-border/70 bg-background/50 p-3">
								<p class="text-muted-foreground">Base Stock Deducted</p>
								<p class="num-mono mt-0.5 text-sm font-semibold text-sky-700">
									{Number(line.baseQuantity.toFixed(6))} {productBaseSymbol(prod)}
								</p>
							</div>
						</div>
					</div>
				{/if}
			</section>
		</div>
	{/if}
</div>

<!-- Drawer 1: Create / Edit Price Book -->
<FormDrawer
	bind:open={bookDrawerOpen}
	size="md"
	overline="Commercial · Price Book"
	title={editingBookId ? 'Edit Price Book' : 'New Price Book'}
	subtitle="Configure a named contract rate card or wholesale tier list."
	icon={Tag}
>
	<form id="pricing-book-form" method="POST" onsubmit={saveBook} class="space-y-4">
		<fieldset class="form-section space-y-4">
			<legend class="form-legend">Price Book Configuration</legend>
			<div class="grid grid-cols-1 gap-4 sm:grid-cols-2">
				<div>
					<label for="pb-code" class="field-label">
						Book Code <span class="text-danger" aria-hidden="true">*</span>
					</label>
					<Input
						id="pb-code"
						name="code"
						required
						autocorrect="off"
						autocapitalize="none"
						spellcheck="false"
						class="glass-input num-mono h-10 w-full px-3 text-sm"
						placeholder="e.g. CONTRACTOR-VIP"
						bind:value={bookForm.code}
					/>
				</div>

				<div>
					<label for="pb-priority" class="field-label">Priority</label>
					<Input
						id="pb-priority"
						name="priority"
						type="number"
						class="glass-input num-mono h-10 w-full px-3 text-sm"
						bind:value={bookForm.priority}
					/>
					<p class="field-hint">Higher number overrides lower-priority books.</p>
				</div>
			</div>

			<div>
				<label for="pb-name" class="field-label">
					Display Name <span class="text-danger" aria-hidden="true">*</span>
				</label>
				<Input
					id="pb-name"
					name="name"
					required
					class="glass-input h-10 w-full px-3 text-sm"
					placeholder="e.g. Electrical Contractor Trade Rates"
					bind:value={bookForm.name}
				/>
			</div>

			<div>
				<label class="field-label">Currency</label>
				<Select
					bind:value={bookForm.currency}
					options={currencyOptions}
					placeholder="Select currency"
					style="h-10"
				/>
			</div>

			<div class="grid grid-cols-1 gap-4 sm:grid-cols-2">
				<div>
					<label for="pb-valid-from" class="field-label">Valid From (optional)</label>
					<DateInput id="pb-valid-from" bind:value={bookForm.validFrom} placeholder="Immediate" />
				</div>
				<div>
					<label for="pb-valid-to" class="field-label">Valid To (optional)</label>
					<DateInput id="pb-valid-to" bind:value={bookForm.validTo} min={bookForm.validFrom} placeholder="No expiry" />
				</div>
			</div>

			<div class="flex items-center justify-between rounded-lg border border-border/60 px-3 py-2.5">
				<label for="pb-active" class="cursor-pointer text-sm font-medium text-foreground">
					Active
				</label>
				<Switch id="pb-active" bind:checked={bookForm.isActive} />
			</div>
		</fieldset>
	</form>

	{#snippet footer()}
		<div class="flex items-center justify-between gap-3">
			<Button type="button" variant="ghost" onclick={() => (bookDrawerOpen = false)}>Cancel</Button>
			<Button type="submit" form="pricing-book-form" class="btn-soothe h-10 px-5" disabled={saving}>
				{#if saving}
					<Loader2 class="mr-2 h-4 w-4 animate-spin" />
				{/if}
				{editingBookId ? 'Save Changes' : 'Create Price Book'}
			</Button>
		</div>
	{/snippet}
</FormDrawer>

<!-- Drawer 2: Add / Edit Price Rule -->
<FormDrawer
	bind:open={ruleDrawerOpen}
	size="md"
	overline="Price Book Rule"
	title={editingRuleId ? 'Edit Price Tier' : 'Add Price Tier'}
	subtitle={selectedBook ? `Book: ${selectedBook.Name}` : ''}
	icon={Layers}
>
	<form id="pricing-rule-form" method="POST" onsubmit={saveRule} class="space-y-4">
		<fieldset class="form-section space-y-4">
			<legend class="form-legend">Product, Unit & Quantity Tier</legend>
			<div>
				<label class="field-label">
					Product <span class="text-danger" aria-hidden="true">*</span>
				</label>
				<ProductSelector
					bind:value={ruleForm.productId}
					placeholder="Search product by name or SKU..."
					className="w-full"
				/>
			</div>

			<div>
				<label class="field-label">Selling Unit Scope</label>
				<Select
					bind:value={ruleForm.unitId}
					options={unitOptionsForProduct(ruleForm.productId, 'All units — priced per base')}
					placeholder="All units (base)"
					style="h-10"
				/>
				<p class="field-hint">
					Leave on "All units" to scale across coils, meters, cm & mm automatically; or pick a specific unit (e.g. Coil) for a pack-only price.
				</p>
			</div>

			<div class="grid grid-cols-1 gap-4 sm:grid-cols-3">
				<div>
					<label for="rule-min-qty" class="field-label">Min Qty</label>
					<Input
						id="rule-min-qty"
						type="number"
						min="0"
						step="any"
						inputmode="decimal"
						class="glass-input num-mono h-10 w-full px-3 text-sm"
						bind:value={ruleForm.minQuantity}
					/>
				</div>
				<div>
					<label for="rule-max-qty" class="field-label">Max Qty</label>
					<Input
						id="rule-max-qty"
						type="number"
						min="0"
						step="any"
						inputmode="decimal"
						placeholder="∞"
						class="glass-input num-mono h-10 w-full px-3 text-sm"
						bind:value={ruleForm.maxQuantity}
					/>
				</div>
				<div>
					<label for="rule-priority" class="field-label">Priority</label>
					<Input
						id="rule-priority"
						type="number"
						class="glass-input num-mono h-10 w-full px-3 text-sm"
						bind:value={ruleForm.priority}
					/>
				</div>
			</div>

			<div>
				<label for="rule-price" class="field-label">
					Contract Unit Price <span class="text-danger" aria-hidden="true">*</span>
				</label>
				<div class="relative">
					<span class="pointer-events-none absolute top-1/2 left-3 -translate-y-1/2 text-xs font-semibold text-muted-foreground">
						{$settings.currency_symbol}
					</span>
					<Input
						id="rule-price"
						type="number"
						inputmode="decimal"
						min="0"
						step="any"
						required
						class="glass-input num-mono h-10 w-full pl-9 text-sm font-semibold"
						bind:value={ruleForm.price}
					/>
				</div>
				{#if ruleCatalogPreview}
					<p class="mt-1.5 text-xs font-medium {ruleCatalogPreview.diff >= 0 ? 'text-success' : 'text-warning'}">
						Catalog: {formatCurrency(ruleCatalogPreview.catalog)} ·
						{ruleCatalogPreview.diff >= 0
							? `Saves ${formatCurrency(ruleCatalogPreview.diff)} (${ruleCatalogPreview.pct.toFixed(1)}% off)`
							: `${formatCurrency(Math.abs(ruleCatalogPreview.diff))} above catalog`}
					</p>
				{/if}
			</div>

			<div class="grid grid-cols-1 gap-4 sm:grid-cols-2">
				<div>
					<label for="rule-valid-from" class="field-label">Valid From</label>
					<DateInput id="rule-valid-from" bind:value={ruleForm.validFrom} placeholder="Immediate" />
				</div>
				<div>
					<label for="rule-valid-to" class="field-label">Valid To</label>
					<DateInput id="rule-valid-to" bind:value={ruleForm.validTo} min={ruleForm.validFrom} placeholder="No expiry" />
				</div>
			</div>

			<div class="flex items-center justify-between rounded-lg border border-border/60 px-3 py-2.5">
				<label for="rule-active" class="cursor-pointer text-sm font-medium text-foreground">
					Active
				</label>
				<Switch id="rule-active" bind:checked={ruleForm.isActive} />
			</div>
		</fieldset>
	</form>

	{#snippet footer()}
		<div class="flex items-center justify-between gap-3">
			<Button type="button" variant="ghost" onclick={() => (ruleDrawerOpen = false)}>Cancel</Button>
			<Button
				type="submit"
				form="pricing-rule-form"
				class="btn-soothe h-10 px-5"
				disabled={saving || !Number(ruleForm.productId)}
			>
				{#if saving}
					<Loader2 class="mr-2 h-4 w-4 animate-spin" />
				{/if}
				{editingRuleId ? 'Save Tier' : 'Add Price Tier'}
			</Button>
		</div>
	{/snippet}
</FormDrawer>

<!-- Drawer 3: Assign Price Book to Customer -->
<FormDrawer
	bind:open={assignDrawerOpen}
	size="md"
	overline="Customer Contract"
	title="Assign Price Book to Customer"
	subtitle="Link a customer account to a custom rate card for automatic POS pricing."
	icon={Users}
>
	<form id="pricing-assign-form" method="POST" onsubmit={assignBook} class="space-y-4">
		<fieldset class="form-section space-y-4">
			<legend class="form-legend">Customer Assignment</legend>
			<div>
				<label class="field-label">
					Customer <span class="text-danger" aria-hidden="true">*</span>
				</label>
				<Select
					bind:value={assignForm.customerId}
					options={customerOptions}
					placeholder="Select a customer..."
					style="h-10"
				/>
			</div>

			<div>
				<label class="field-label">
					Price Book <span class="text-danger" aria-hidden="true">*</span>
				</label>
				<Select
					bind:value={assignForm.priceBookId}
					options={bookOptions}
					placeholder="Select a price book..."
					style="h-10"
				/>
			</div>

			<div>
				<label for="assign-priority" class="field-label">Assignment Priority</label>
				<Input
					id="assign-priority"
					type="number"
					class="glass-input num-mono h-10 w-full px-3 text-sm"
					bind:value={assignForm.priority}
				/>
			</div>
		</fieldset>
	</form>

	{#snippet footer()}
		<div class="flex items-center justify-between gap-3">
			<Button type="button" variant="ghost" onclick={() => (assignDrawerOpen = false)}>Cancel</Button>
			<Button
				type="submit"
				form="pricing-assign-form"
				class="btn-soothe h-10 px-5"
				disabled={saving || !Number(assignForm.customerId) || !Number(assignForm.priceBookId)}
			>
				{#if saving}
					<Loader2 class="mr-2 h-4 w-4 animate-spin" />
				{/if}
				Assign Price Book
			</Button>
		</div>
	{/snippet}
</FormDrawer>

<!-- Drawer 4: Create / Edit Direct Customer Rate -->
<FormDrawer
	bind:open={directDrawerOpen}
	size="md"
	overline="Negotiated Rate"
	title={editingDirectId ? 'Edit Direct Customer Rate' : 'New Direct Customer Rate'}
	subtitle="Set a dedicated per-customer product rate (supports fractional & multi-UOM pricing)."
	icon={Sparkles}
>
	<form id="pricing-direct-form" method="POST" onsubmit={saveDirectRate} class="space-y-4">
		<fieldset class="form-section space-y-4">
			<legend class="form-legend">Customer & Product Rate</legend>
			{#if !editingDirectId}
				<div>
					<label class="field-label">
						Customer <span class="text-danger" aria-hidden="true">*</span>
					</label>
					<Select
						bind:value={directForm.customerId}
						options={customerOptions}
						placeholder="Select a customer..."
						style="h-10"
					/>
				</div>
			{/if}

			<div>
				<label class="field-label">
					Product <span class="text-danger" aria-hidden="true">*</span>
				</label>
				<ProductSelector
					bind:value={directForm.productId}
					placeholder="Search product by name or SKU..."
					className="w-full"
				/>
			</div>

			<div>
				<label class="field-label">Selling Unit</label>
				<Select
					bind:value={directForm.unitId}
					options={unitOptionsForProduct(directForm.productId, 'All units — priced per base')}
					placeholder="All units (base)"
					style="h-10"
				/>
			</div>

			<div class="grid grid-cols-2 gap-3">
				<div>
					<label for="direct-min" class="field-label">Min Qty (0 = any)</label>
					<Input
						id="direct-min"
						type="number"
						min="0"
						step="any"
						inputmode="decimal"
						class="glass-input num-mono h-10"
						bind:value={directForm.minQuantity}
					/>
				</div>
				<div>
					<label for="direct-max" class="field-label">Max Qty</label>
					<Input
						id="direct-max"
						type="number"
						min="0"
						step="any"
						inputmode="decimal"
						placeholder="∞"
						class="glass-input num-mono h-10"
						bind:value={directForm.maxQuantity}
					/>
				</div>
			</div>

			<div>
				<label for="direct-price" class="field-label">
					Negotiated Unit Price <span class="text-danger" aria-hidden="true">*</span>
				</label>
				<div class="relative">
					<span class="pointer-events-none absolute top-1/2 left-3 -translate-y-1/2 text-xs font-semibold text-muted-foreground">
						{$settings.currency_symbol}
					</span>
					<Input
						id="direct-price"
						type="number"
						inputmode="decimal"
						min="0"
						step="any"
						required
						class="glass-input num-mono h-10 w-full pl-9 text-sm font-semibold"
						bind:value={directForm.price}
					/>
				</div>
				{#if directCatalogPreview}
					<p class="mt-1.5 text-xs font-medium {directCatalogPreview.diff >= 0 ? 'text-success' : 'text-warning'}">
						Catalog: {formatCurrency(directCatalogPreview.catalog)} ·
						{directCatalogPreview.diff >= 0
							? `Saves ${formatCurrency(directCatalogPreview.diff)} (${directCatalogPreview.pct.toFixed(1)}% off)`
							: `${formatCurrency(Math.abs(directCatalogPreview.diff))} above catalog`}
					</p>
				{/if}
			</div>

			<div class="flex items-center justify-between rounded-lg border border-border/60 px-3 py-2.5">
				<label for="direct-active" class="cursor-pointer text-sm font-medium text-foreground">
					Active
				</label>
				<Switch id="direct-active" bind:checked={directForm.isActive} />
			</div>
		</fieldset>
	</form>

	{#snippet footer()}
		<div class="flex items-center justify-between gap-3">
			<Button type="button" variant="ghost" onclick={() => (directDrawerOpen = false)}>Cancel</Button>
			<Button
				type="submit"
				form="pricing-direct-form"
				class="btn-soothe h-10 px-5"
				disabled={saving || !Number(directForm.customerId) || !Number(directForm.productId)}
			>
				{#if saving}
					<Loader2 class="mr-2 h-4 w-4 animate-spin" />
				{/if}
				{editingDirectId ? 'Save Rate' : 'Create Rate'}
			</Button>
		</div>
	{/snippet}
</FormDrawer>
