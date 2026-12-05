<script lang="ts">
	import { onMount, untrack } from 'svelte';
	import { inventoryApi } from '$lib/api/resources';
	import { settings } from '$lib/stores/settings';
	import { formatCurrency, cn } from '$lib/utils';
	import type { Location } from '$lib/types';
	import { Button } from '$lib/components/ui/button';
	import { Select } from '$lib/components/ui/select';
	import EmptyState from '$lib/components/ui/empty-state.svelte';
	import { DataGrid, type DataGridColumn, type DataGridSort } from '$lib/components/ui/data-grid';
	import {
		Activity,
		ArrowRightLeft,
		Barcode,
		CalendarClock,
		Layers,
		PackagePlus,
		Scissors
	} from 'lucide-svelte';
	import {
		expiryState,
		fmtQty,
		type BatchRow,
		type BatchSummary,
		type OperationTaskId
	} from './types';

	type Props = {
		locations: Location[];
		initialExpiry?: string;
		canWriteProducts: boolean;
		canWriteInventory: boolean;
		onNavigate: (
			task: OperationTaskId,
			params?: { productId?: number; batchId?: number; sku?: string }
		) => void;
	};

	let {
		locations,
		initialExpiry = '',
		canWriteProducts,
		canWriteInventory,
		onNavigate,
		focusProductId = 0,
		focusBatchId = 0
	}: Props & { focusProductId?: number; focusBatchId?: number } = $props();


	let loading = $state(true);
	let batches = $state<BatchRow[]>([]);
	let totalBatches = $state(0);
	let page = $state(1);
	let limit = $state(20);
	let summary = $state<BatchSummary>({
		activeBatches: 0,
		totalUnits: 0,
		totalValue: 0,
		expiredCount: 0,
		expiringSoonCount: 0
	});

	let search = $state('');
	let locationId = $state('');
	let expiryFilter = $state(untrack(() => initialExpiry));
	let columnFilters = $state<Record<string, string>>({});
	let sortState = $state<DataGridSort>({ key: 'expiry', direction: 'ascending' });

	// Deep link from an expiry alert: show only that product's batches and
	// highlight the exact batch.
	let productFilter = $state(untrack(() => focusProductId));
	$effect(() => {
		if (focusProductId !== untrack(() => productFilter)) {
			productFilter = focusProductId;
			page = 1;
			void loadBatches();
		}
	});
	const focusedName = $derived(productFilter ? batches.find((b) => b.ProductID === productFilter)?.ProductName : '');

	$effect(() => {
		if (initialExpiry !== undefined && initialExpiry !== expiryFilter) {
			expiryFilter = initialExpiry;
			page = 1;
			void loadBatches();
		}
	});

	const locationOptions = $derived([
		{ value: '', label: 'All locations' },
		...locations.map((l) => ({ value: String(l.ID), label: l.Name }))
	]);

	const expiryOptions = [
		{ value: '', label: 'All expiry states' },
		{ value: 'attention', label: 'Expired & expiring ≤ 30d' },
		{ value: 'expired', label: 'Expired only' },
		{ value: 'expiring', label: 'Expiring ≤ 30 days' },
		{ value: 'healthy', label: 'Healthy / no expiry' }
	];

	function money(v: number): string {
		void $settings.currency_code;
		void $settings.locale;
		return formatCurrency(v);
	}

	const columns: DataGridColumn<BatchRow>[] = [
		{
			key: 'batchNumber',
			label: 'Batch #',
			type: 'text',
			hideable: false,
			accessor: (b) => b.BatchNumber,
			filterPlaceholder: 'BATCH-…'
		},
		{
			key: 'product',
			label: 'Product',
			type: 'text',
			sortable: false,
			accessor: (b) => b.ProductName || `Product #${b.ProductID}`
		},
		{
			key: 'location',
			label: 'Location',
			type: 'text',
			sortable: false,
			accessor: (b) => b.LocationName || '—'
		},
		{
			key: 'expiry',
			label: 'Expiry (FEFO)',
			type: 'date',
			filterType: 'select',
			filterOptions: expiryOptions.filter((o) => o.value),
			accessor: (b) => b.ExpiryDate ?? ''
		},
		{
			key: 'qty',
			label: 'On Hand',
			type: 'number',
			filterable: false,
			accessor: (b) => b.Quantity
		},
		{
			key: 'value',
			label: 'Cost / Value',
			type: 'currency',
			filterable: false,
			accessor: (b) => b.Value
		},
		{
			key: 'actions',
			label: 'Actions',
			align: 'right',
			sortable: false,
			filterable: false,
			hideable: false
		}
	];

	async function loadBatches() {
		loading = true;
		try {
			const effectiveExpiry = columnFilters.expiry || expiryFilter;
			const res = await inventoryApi.batches({
				page,
				limit,
				locationId: locationId ? Number(locationId) : undefined,
				productId: productFilter || undefined,
				expiry: effectiveExpiry || undefined,
				search: search.trim() || undefined,
				batchNumber: columnFilters.batchNumber?.trim() || undefined,
				product: columnFilters.product?.trim() || undefined,
				location: columnFilters.location?.trim() || undefined,
				sortBy: sortState?.key,
				sortDir: sortState ? (sortState.direction === 'ascending' ? 'asc' : 'desc') : undefined
			});
			batches = res.batches || [];
			summary = res.summary || summary;
			totalBatches = Number(res.total ?? batches.length);
		} finally {
			loading = false;
		}
	}

	onMount(() => {
		void loadBatches();
	});
</script>

<div class="space-y-5">
	<!-- Compact Summary Strip -->
	<section class="panel overflow-hidden" data-animate="fade-up">
		<div class="grid grid-cols-2 divide-y divide-border/60 sm:grid-cols-4 sm:divide-x sm:divide-y-0">
			<div class="px-4 py-3.5">
				<p class="overline">Active Batches</p>
				<p class="kpi-num mt-1.5 text-xl text-foreground">{summary.activeBatches}</p>
			</div>
			<div class="px-4 py-3.5">
				<p class="overline">Total Quantity</p>
				<p class="kpi-num mt-1.5 text-xl text-foreground">{fmtQty(summary.totalUnits)}</p>
			</div>
			<div class="px-4 py-3.5">
				<p class="overline">Carrying Value</p>
				<p class="kpi-num mt-1.5 text-xl text-foreground">{money(summary.totalValue)}</p>
			</div>
			<div class="px-4 py-3.5">
				<p class="overline">Expiring / Expired</p>
				<p
					class="kpi-num mt-1.5 text-xl {summary.expiredCount > 0
						? 'text-danger'
						: summary.expiringSoonCount > 0
							? 'text-warning'
							: 'text-muted-foreground'}"
				>
					{summary.expiredCount + summary.expiringSoonCount}
				</p>
			</div>
		</div>
	</section>

	<section data-animate="fade-up">
		{#if productFilter}
			<div class="mb-3 flex flex-wrap items-center gap-2 text-sm">
				<span class="rounded-full bg-primary/10 px-3 py-1 font-medium text-primary">
					Showing batches for {focusedName || `product #${productFilter}`}{#if focusBatchId} · batch highlighted{/if}
				</span>
				<button type="button" class="text-xs font-medium text-muted-foreground hover:text-foreground hover:underline" onclick={() => { productFilter = 0; page = 1; void loadBatches(); }}>
					Show all batches
				</button>
			</div>
		{/if}
		<DataGrid
			caption="Batches and Lots"
			rows={batches}
			{columns}
			getRowKey={(b) => b.ID}
			rowClass={(b) => (focusBatchId && b.ID === focusBatchId ? 'batch-focus' : '')}
			{loading}
			serverSide
			bind:page={page}
			bind:pageSize={limit}
			totalItems={totalBatches}
			bind:searchValue={search}
			searchPlaceholder="Search batch #, product, SKU, location…"
			defaultSort={{ key: 'expiry', direction: 'ascending' }}
			exportFilename="inventory-batches"
			itemLabel="batches"
			onPageChange={(p) => {
				page = p;
				void loadBatches();
			}}
			onPageSizeChange={(s) => {
				limit = s;
				page = 1;
				void loadBatches();
			}}
			onSearchChange={(q) => {
				search = q;
				page = 1;
				void loadBatches();
			}}
			onFilterChange={(f) => {
				columnFilters = f;
				page = 1;
				void loadBatches();
			}}
			onSortChange={(s) => {
				sortState = s;
				page = 1;
				void loadBatches();
			}}
			onRefresh={() => void loadBatches()}
		>
			{#snippet toolbarLeft()}
				<div class="w-40">
					<Select
						bind:value={locationId}
						options={locationOptions}
						placeholder="All locations"
						style="h-8.5 text-xs"
						onchange={() => {
							page = 1;
							void loadBatches();
						}}
					/>
				</div>
				<div class="w-48">
					<Select
						bind:value={expiryFilter}
						options={expiryOptions}
						placeholder="All expiry states"
						style="h-8.5 text-xs"
						onchange={() => {
							page = 1;
							void loadBatches();
						}}
					/>
				</div>
			{/snippet}

			{#snippet toolbarRight()}
				{#if canWriteProducts}
					<Button class="btn-soothe h-8.5 gap-1.5 px-3 text-xs" onclick={() => onNavigate('receive')}>
						<PackagePlus class="h-3.5 w-3.5" />
						Receive Batch
					</Button>
				{/if}
			{/snippet}

			{#snippet cell({ row: b, column })}
				{@const exp = expiryState(b.ExpiryDate)}
				{#if column.key === 'batchNumber'}
					<span class="num-mono font-semibold text-foreground">{b.BatchNumber}</span>
				{:else if column.key === 'product'}
					<div class="flex flex-col">
						<a
							href="/products/{encodeURIComponent(b.ProductSKU || String(b.ProductID))}?tab=stock"
							class="font-medium text-foreground hover:text-primary hover:underline"
						>
							{b.ProductName || `Product #${b.ProductID}`}
						</a>
						<span class="num-mono text-[11px] text-muted-foreground">{b.ProductSKU}</span>
					</div>
				{:else if column.key === 'location'}
					{#if b.LocationID}
						<a
							href="/locations/{b.LocationID}"
							class="text-sm text-muted-foreground hover:text-foreground hover:underline"
						>
							{b.LocationName || `Location #${b.LocationID}`}
						</a>
					{:else}
						<span class="text-muted-foreground">—</span>
					{/if}
				{:else if column.key === 'expiry'}
					<span
						class={cn(
							'inline-flex items-center gap-1 text-xs font-medium',
							exp.tone === 'danger'
								? 'badge-danger'
								: exp.tone === 'warning'
									? 'badge-warning'
									: exp.tone === 'success'
										? 'text-success'
										: 'text-muted-foreground'
						)}
					>
						<CalendarClock class="h-3 w-3" />
						{exp.label}
					</span>
				{:else if column.key === 'qty'}
					<span class="font-semibold text-foreground">{fmtQty(b.Quantity)}</span>
					<span class="ml-1 font-sans text-xs font-normal text-muted-foreground">
						{b.BaseUnitSymbol}
					</span>
				{:else if column.key === 'value'}
					<div class="font-semibold text-foreground">{money(b.Value)}</div>
					<div class="text-[11px] text-muted-foreground">{money(b.UnitCost)}/{b.BaseUnitSymbol}</div>
				{:else if column.key === 'actions'}
					<div class="flex items-center justify-end gap-1 whitespace-nowrap">
						{#if canWriteProducts}
							<Button
								variant="ghost"
								size="sm"
								class="h-7 gap-1 px-2 text-xs text-muted-foreground hover:text-foreground"
								title="Adjust stock"
								onclick={() => onNavigate('adjust', { productId: b.ProductID })}
							>
								<Activity class="h-3.5 w-3.5" />
								Adjust
							</Button>
							<Button
								variant="ghost"
								size="sm"
								class="h-7 gap-1 px-2 text-xs text-muted-foreground hover:text-foreground"
								title="Transfer stock"
								onclick={() => onNavigate('transfer', { productId: b.ProductID })}
							>
								<ArrowRightLeft class="h-3.5 w-3.5" />
							</Button>
						{/if}
						{#if canWriteInventory}
							<Button
								variant="ghost"
								size="sm"
								class="h-7 gap-1 px-2 text-xs text-primary hover:bg-primary/10"
								title="Split batch into remnant"
								onclick={() => onNavigate('split', { productId: b.ProductID, batchId: b.ID })}
							>
								<Scissors class="h-3.5 w-3.5" />
								Split
							</Button>
						{/if}
						<Button
							variant="ghost"
							size="sm"
							class="h-7 w-7 p-0 text-muted-foreground hover:text-foreground"
							title="Print label"
							aria-label="Print label for {b.BatchNumber}"
							onclick={() => onNavigate('labels', { sku: b.ProductSKU })}
						>
							<Barcode class="h-3.5 w-3.5" />
						</Button>
					</div>
				{/if}
			{/snippet}

			{#snippet empty()}
				<EmptyState
					icon={Layers}
					title="No matching batches"
					description="Receive stock from a Purchase Order or directly via Receive Batch to create traceable FIFO/FEFO lots."
					actionLabel={canWriteProducts ? 'Receive Batch' : ''}
					onAction={() => onNavigate('receive')}
				/>
			{/snippet}
		</DataGrid>
	</section>
</div>

<style>
	:global(tr.batch-focus) {
		background: hsl(var(--warning) / 0.12) !important;
		box-shadow: inset 3px 0 0 hsl(var(--warning));
	}
</style>
