<script lang="ts">
	import { onMount } from 'svelte';
	import { inventoryApi } from '$lib/api/resources';
	import api from '$lib/api';
	import { settings } from '$lib/stores/settings';
	import { formatCurrency, cn } from '$lib/utils';
	import { Button } from '$lib/components/ui/button';
	import { Skeleton } from '$lib/components/ui/skeleton';
	import EmptyState from '$lib/components/ui/empty-state.svelte';
	import TimeAgo from '$lib/components/ui/time-ago.svelte';
	import { DataGrid, type DataGridColumn, type DataGridSort } from '$lib/components/ui/data-grid';
	import {
		Activity,
		ArrowRight,
		ArrowRightLeft,
		Barcode,
		CalendarClock,
		ClipboardCheck,
		Layers,
		PackagePlus,
		RefreshCw,
		Scissors
	} from 'lucide-svelte';
	import {
		expiryState,
		fmtQty,
		movementBadge,
		reasonLabel,
		type BatchRow,
		type BatchSummary,
		type MovementRow,
		type OperationTaskId,
		type Stocktake
	} from './types';

	type Props = {
		canWriteProducts: boolean;
		canWriteInventory: boolean;
		onNavigate: (
			task: OperationTaskId,
			params?: { productId?: number; batchId?: number; expiry?: string; sku?: string; countId?: number }
		) => void;
	};

	let { canWriteProducts, canWriteInventory, onNavigate }: Props = $props();

	let loading = $state(true);
	let movementsLoading = $state(false);
	let refreshing = $state(false);
	let batches = $state<BatchRow[]>([]);
	let summary = $state<BatchSummary>({
		activeBatches: 0,
		totalUnits: 0,
		totalValue: 0,
		expiredCount: 0,
		expiringSoonCount: 0
	});
	let movements = $state<MovementRow[]>([]);
	let movementsTotal = $state(0);
	let mvPage = $state(1);
	let mvLimit = $state(10);
	let stocktakes = $state<Stocktake[]>([]);

	let movementFilter = $state<'' | 'STOCK_IN' | 'STOCK_OUT' | 'TRANSFER'>('');
	let movementSearch = $state('');
	let movementColFilters = $state<Record<string, string>>({});
	let movementSort = $state<DataGridSort>({ key: 'when', direction: 'descending' });

	function money(v: number): string {
		void $settings.currency_code;
		void $settings.locale;
		return formatCurrency(v);
	}

	const attentionBatches = $derived(
		batches.filter((b) => expiryState(b.ExpiryDate).days <= 30).slice(0, 6)
	);
	const openCounts = $derived(
		stocktakes.filter((s) => s.Status === 'OPEN' || s.Status === 'COUNTING')
	);
	const expiryAttentionCount = $derived(summary.expiredCount + summary.expiringSoonCount);

	const movementColumns: DataGridColumn<MovementRow>[] = [
		{
			key: 'product',
			label: 'Product',
			type: 'text',
			sortable: false,
			hideable: false,
			accessor: (mv) => mv.ProductName || `Product #${mv.ProductID}`
		},
		{
			key: 'type',
			label: 'Type & Reason',
			type: 'text',
			filterType: 'select',
			filterOptions: [
				{ label: 'Stock In', value: 'STOCK_IN' },
				{ label: 'Stock Out', value: 'STOCK_OUT' },
				{ label: 'Transfer', value: 'TRANSFER' }
			],
			accessor: (mv) => `${mv.Type} (${reasonLabel(mv.ReasonCode)})`
		},
		{
			key: 'location',
			label: 'Location',
			type: 'text',
			sortable: false,
			accessor: (mv) => mv.LocationName || '—'
		},
		{
			key: 'qty',
			label: 'Qty',
			type: 'number',
			filterable: false,
			accessor: (mv) => mv.Quantity
		},
		{
			key: 'when',
			label: 'When',
			type: 'date',
			filterable: false,
			accessor: (mv) => mv.AdjustedAt
		},
		{
			key: 'actions',
			label: 'Action',
			align: 'right',
			sortable: false,
			filterable: false,
			hideable: false
		}
	];

	async function loadMovementsOnly() {
		movementsLoading = true;
		try {
			const effectiveType = movementColFilters.type || movementFilter;
			const moveRes = await inventoryApi.movements({
				page: mvPage,
				limit: mvLimit,
				type: effectiveType || undefined,
				search: movementSearch.trim() || undefined,
				product: movementColFilters.product?.trim() || undefined,
				location: movementColFilters.location?.trim() || undefined,
				sortBy: movementSort?.key,
				sortDir: movementSort ? (movementSort.direction === 'ascending' ? 'asc' : 'desc') : undefined
			});
			movements = moveRes.movements || [];
			movementsTotal = Number(moveRes.total ?? movements.length);
		} finally {
			movementsLoading = false;
		}
	}

	async function loadAll(isRefresh = false) {
		if (isRefresh) refreshing = true;
		else loading = true;
		try {
			const effectiveType = movementColFilters.type || movementFilter;
			const [batchRes, moveRes, countRes] = await Promise.all([
				inventoryApi.batches({ limit: 150 }),
				inventoryApi.movements({
					page: mvPage,
					limit: mvLimit,
					type: effectiveType || undefined,
					search: movementSearch.trim() || undefined,
					product: movementColFilters.product?.trim() || undefined,
					location: movementColFilters.location?.trim() || undefined,
					sortBy: movementSort?.key,
					sortDir: movementSort
						? movementSort.direction === 'ascending'
							? 'asc'
							: 'desc'
						: undefined
				}),
				api
					.get<{ stocktakes: Stocktake[] }>('/inventory/stocktakes')
					.then((r) => r.data.stocktakes || [])
					.catch(() => [] as Stocktake[])
			]);
			batches = batchRes.batches || [];
			summary = batchRes.summary || summary;
			movements = moveRes.movements || [];
			movementsTotal = Number(moveRes.total ?? movements.length);
			stocktakes = countRes;
		} finally {
			loading = false;
			refreshing = false;
		}
	}

	onMount(() => {
		void loadAll();
	});
</script>

<div class="space-y-6">
	<!-- Executive Operations Health Strip -->
	<section class="panel overflow-hidden" aria-label="Operations Summary" data-animate="fade-up">
		{#if loading}
			<div class="grid grid-cols-1 divide-y divide-border/60 sm:grid-cols-2 lg:grid-cols-4 lg:divide-x lg:divide-y-0">
				{#each [0, 1, 2, 3] as i (i)}
					<div class="space-y-2.5 px-5 py-4">
						<Skeleton class="h-3 w-24" />
						<Skeleton class="h-7 w-28" />
						<Skeleton class="h-3 w-32" />
					</div>
				{/each}
			</div>
		{:else}
			<div class="grid grid-cols-1 divide-y divide-border/60 sm:grid-cols-2 lg:grid-cols-4 lg:divide-x lg:divide-y-0">
				<button
					type="button"
					onclick={() => onNavigate('batches')}
					class="px-5 py-4 text-left transition-colors hover:bg-muted/30"
				>
					<p class="overline">Active Batches</p>
					<p class="kpi-num mt-2 text-2xl text-foreground">{summary.activeBatches}</p>
					<p class="mt-1.5 text-xs text-muted-foreground">
						{fmtQty(summary.totalUnits)} base units across stock
					</p>
				</button>

				<button
					type="button"
					onclick={() => onNavigate('batches')}
					class="px-5 py-4 text-left transition-colors hover:bg-muted/30"
				>
					<p class="overline">Inventory Value</p>
					<p class="kpi-num mt-2 text-2xl text-foreground">{money(summary.totalValue)}</p>
					<p class="mt-1.5 text-xs text-muted-foreground">Valued at landed FIFO batch cost</p>
				</button>

				<button
					type="button"
					onclick={() => onNavigate('batches', { expiry: 'attention' })}
					class="px-5 py-4 text-left transition-colors hover:bg-muted/30"
				>
					<p class="overline">Expiry Watchlist</p>
					<p
						class="kpi-num mt-2 text-2xl {summary.expiredCount > 0
							? 'text-danger'
							: expiryAttentionCount > 0
								? 'text-warning'
								: 'text-muted-foreground'}"
					>
						{expiryAttentionCount}
					</p>
					<p class="mt-1.5 text-xs text-muted-foreground">
						{#if summary.expiredCount > 0}
							{summary.expiredCount} expired · {summary.expiringSoonCount} within 30d
						{:else if summary.expiringSoonCount > 0}
							{summary.expiringSoonCount} expiring within 30 days
						{:else}
							All tracked batches healthy
						{/if}
					</p>
				</button>

				<button
					type="button"
					onclick={() => onNavigate('count')}
					class="px-5 py-4 text-left transition-colors hover:bg-muted/30"
				>
					<p class="overline">Open Cycle Counts</p>
					<p
						class="kpi-num mt-2 text-2xl {openCounts.length > 0
							? 'text-foreground'
							: 'text-muted-foreground'}"
					>
						{openCounts.length}
					</p>
					<p class="mt-1.5 text-xs text-muted-foreground">
						{movementsTotal} total stock movements logged
					</p>
				</button>
			</div>
		{/if}
	</section>

	<!-- Quick Action Launcher -->
	<div class="flex flex-wrap items-center justify-between gap-2" data-animate="fade-up">
		<div class="flex flex-wrap items-center gap-2">
			{#if canWriteProducts}
				<Button variant="outline" size="sm" class="h-9 gap-1.5" onclick={() => onNavigate('adjust')}>
					<Activity class="h-3.5 w-3.5 text-primary" />
					Adjust Stock
				</Button>
				<Button variant="outline" size="sm" class="h-9 gap-1.5" onclick={() => onNavigate('receive')}>
					<PackagePlus class="h-3.5 w-3.5 text-primary" />
					Receive Batch
				</Button>
				<Button variant="outline" size="sm" class="h-9 gap-1.5" onclick={() => onNavigate('transfer')}>
					<ArrowRightLeft class="h-3.5 w-3.5 text-primary" />
					Transfer
				</Button>
			{/if}
			{#if canWriteInventory}
				<Button variant="outline" size="sm" class="h-9 gap-1.5" onclick={() => onNavigate('split')}>
					<Scissors class="h-3.5 w-3.5 text-primary" />
					Split Batch
				</Button>
				<Button variant="outline" size="sm" class="h-9 gap-1.5" onclick={() => onNavigate('count')}>
					<ClipboardCheck class="h-3.5 w-3.5 text-primary" />
					Cycle Count
				</Button>
			{/if}
			<Button variant="outline" size="sm" class="h-9 gap-1.5" onclick={() => onNavigate('labels')}>
				<Barcode class="h-3.5 w-3.5 text-primary" />
				Labels
			</Button>
		</div>
		<Button
			variant="outline"
			size="sm"
			class="h-9 gap-1.5"
			disabled={refreshing}
			onclick={() => void loadAll(true)}
		>
			<RefreshCw class={cn('h-3.5 w-3.5', refreshing && 'animate-spin')} />
			Refresh
		</Button>
	</div>

	<!-- Main Two-Column Control Tower -->
	<div class="grid items-start gap-6 xl:grid-cols-[minmax(0,8fr)_minmax(0,4fr)]">
		<!-- Server-Side Stock Movements DataGrid -->
		<section class="min-w-0 space-y-2" data-animate="fade-up">
			<div class="flex items-center justify-between px-1">
				<div>
					<p class="overline">Audit Ledger</p>
					<h2 class="section-title">Recent Stock Movements</h2>
				</div>
			</div>

			<DataGrid
				caption="Recent Stock Movements"
				rows={movements}
				columns={movementColumns}
				getRowKey={(mv) => mv.ID}
				loading={loading || movementsLoading}
				serverSide
				bind:page={mvPage}
				bind:pageSize={mvLimit}
				totalItems={movementsTotal}
				bind:searchValue={movementSearch}
				searchPlaceholder="Search product, SKU, reason…"
				defaultSort={{ key: 'when', direction: 'descending' }}
				exportFilename="stock-movements"
				itemLabel="movements"
				onPageChange={(p) => {
					mvPage = p;
					void loadMovementsOnly();
				}}
				onPageSizeChange={(s) => {
					mvLimit = s;
					mvPage = 1;
					void loadMovementsOnly();
				}}
				onSearchChange={(q) => {
					movementSearch = q;
					mvPage = 1;
					void loadMovementsOnly();
				}}
				onFilterChange={(f) => {
					movementColFilters = f;
					mvPage = 1;
					void loadMovementsOnly();
				}}
				onSortChange={(s) => {
					movementSort = s;
					mvPage = 1;
					void loadMovementsOnly();
				}}
				onRefresh={() => void loadMovementsOnly()}
			>
				{#snippet toolbarLeft()}
					<div class="inline-flex rounded-lg border border-border/70 bg-muted/40 p-0.5 text-xs">
						{#each [
							{ id: '', label: 'All' },
							{ id: 'STOCK_IN', label: 'In' },
							{ id: 'STOCK_OUT', label: 'Out' },
							{ id: 'TRANSFER', label: 'Transfers' }
						] as opt (opt.id)}
							<button
								type="button"
								onclick={() => {
									movementFilter = opt.id as typeof movementFilter;
									mvPage = 1;
									void loadMovementsOnly();
								}}
								class={cn(
									'rounded-md px-2 py-1 font-medium transition-colors',
									movementFilter === opt.id
										? 'bg-card text-foreground shadow-xs'
										: 'text-muted-foreground hover:text-foreground'
								)}
							>
								{opt.label}
							</button>
						{/each}
					</div>
				{/snippet}

				{#snippet cell({ row: mv, column })}
					{@const badge = movementBadge(mv.Type, mv.ReasonCode)}
					{#if column.key === 'product'}
						<div class="flex flex-col">
							<a
								href="/products/{encodeURIComponent(mv.ProductSKU || String(mv.ProductID))}?tab=stock"
								class="font-medium text-foreground hover:text-primary hover:underline"
							>
								{mv.ProductName || `Product #${mv.ProductID}`}
							</a>
							<span class="num-mono text-[11px] text-muted-foreground">
								{mv.ProductSKU || `#${mv.ProductID}`}
								{#if mv.AdjustedByName}· by {mv.AdjustedByName}{/if}
							</span>
						</div>
					{:else if column.key === 'type'}
						<div class="flex flex-col items-start gap-1">
							<span class={badge.className}>{badge.label}</span>
							<span class="text-xs text-muted-foreground">{reasonLabel(mv.ReasonCode)}</span>
						</div>
					{:else if column.key === 'location'}
						{#if mv.LocationID}
							<a
								href="/locations/{mv.LocationID}"
								class="text-sm text-muted-foreground hover:text-foreground hover:underline"
							>
								{mv.LocationName || `Location #${mv.LocationID}`}
							</a>
						{:else}
							<span class="text-muted-foreground">—</span>
						{/if}
					{:else if column.key === 'qty'}
						<span class={cn('font-semibold', mv.Type === 'STOCK_IN' ? 'text-success' : 'text-foreground')}>
							{badge.sign}{fmtQty(mv.Quantity)}
						</span>
						<span class="ml-1 font-sans text-xs font-normal text-muted-foreground">
							{mv.BaseUnitSymbol}
						</span>
					{:else if column.key === 'when'}
						<span class="text-xs whitespace-nowrap text-muted-foreground">
							<TimeAgo date={mv.AdjustedAt} />
						</span>
					{:else if column.key === 'actions'}
						{#if canWriteProducts}
							<Button
								variant="ghost"
								size="sm"
								class="h-7 px-2 text-xs text-primary hover:bg-primary/10"
								onclick={() => onNavigate('adjust', { productId: mv.ProductID })}
							>
								Adjust
							</Button>
						{/if}
					{/if}
				{/snippet}

				{#snippet empty()}
					<EmptyState
						icon={Activity}
						title="No stock movements match"
						description="Receipts, manual adjustments, transfers, and cycle count variances appear here automatically."
					/>
				{/snippet}
			</DataGrid>
		</section>

		<!-- Right Column: Exception Watchlist & Open Cycle Counts -->
		<div class="space-y-6">
			<section class="panel overflow-hidden" data-animate="fade-up">
				<div class="panel-header flex items-center justify-between gap-2">
					<div>
						<p class="overline">FEFO Attention</p>
						<h2 class="section-title">Expiry Watchlist</h2>
					</div>
					<Button
						variant="ghost"
						size="sm"
						class="h-8 gap-1 text-xs text-primary"
						onclick={() => onNavigate('batches')}
					>
						All batches
						<ArrowRight class="h-3.5 w-3.5" />
					</Button>
				</div>

				{#if loading}
					<div class="space-y-2 p-4">
						<Skeleton class="h-14 w-full" />
						<Skeleton class="h-14 w-full" />
					</div>
				{:else if attentionBatches.length === 0}
					<div class="flex flex-col items-center gap-1.5 px-5 py-8 text-center">
						<Layers class="h-5 w-5 text-muted-foreground/70" />
						<p class="text-sm font-medium text-foreground">No expiring batches</p>
						<p class="text-xs text-muted-foreground">
							None of your {summary.activeBatches} active batches expire within 30 days.
						</p>
					</div>
				{:else}
					<ul class="divide-y divide-border/60">
						{#each attentionBatches as b (b.ID)}
							{@const exp = expiryState(b.ExpiryDate)}
							<li class="flex items-center justify-between gap-3 px-4 py-3">
								<div class="min-w-0">
									<a
										href="/products/{encodeURIComponent(b.ProductSKU || String(b.ProductID))}?tab=stock"
										class="block truncate text-sm font-medium text-foreground hover:text-primary hover:underline"
									>
										{b.ProductName}
									</a>
									<p class="num-mono mt-0.5 text-xs text-muted-foreground">
										{b.BatchNumber} · {fmtQty(b.Quantity)} {b.BaseUnitSymbol}
									</p>
									<span
										class={cn(
											'mt-1 inline-flex items-center gap-1 text-[11px] font-medium',
											exp.tone === 'danger' ? 'text-danger' : 'text-warning'
										)}
									>
										<CalendarClock class="h-3 w-3" />
										{exp.label}
									</span>
								</div>
								{#if canWriteProducts}
									<Button
										variant="outline"
										size="sm"
										class="h-7 shrink-0 px-2.5 text-xs"
										onclick={() => onNavigate('adjust', { productId: b.ProductID })}
									>
										Write off
									</Button>
								{/if}
							</li>
						{/each}
					</ul>
				{/if}
			</section>

			<section class="panel overflow-hidden" data-animate="fade-up">
				<div class="panel-header flex items-center justify-between gap-2">
					<div>
						<p class="overline">Stocktakes</p>
						<h2 class="section-title">Open Cycle Counts</h2>
					</div>
					{#if canWriteInventory}
						<Button
							variant="ghost"
							size="sm"
							class="h-8 gap-1 text-xs text-primary"
							onclick={() => onNavigate('count')}
						>
							Manage
							<ArrowRight class="h-3.5 w-3.5" />
						</Button>
					{/if}
				</div>

				{#if loading}
					<div class="p-4">
						<Skeleton class="h-14 w-full" />
					</div>
				{:else if openCounts.length === 0}
					<div class="flex flex-col items-center gap-1.5 px-5 py-8 text-center">
						<ClipboardCheck class="h-5 w-5 text-muted-foreground/70" />
						<p class="text-sm font-medium text-foreground">No counts in progress</p>
						<p class="text-xs text-muted-foreground">
							Start a cycle count to verify physical shelf stock against the ledger.
						</p>
						{#if canWriteInventory}
							<Button
								variant="outline"
								size="sm"
								class="mt-2 h-8 text-xs"
								onclick={() => onNavigate('count')}
							>
								Start Cycle Count
							</Button>
						{/if}
					</div>
				{:else}
					<ul class="divide-y divide-border/60">
						{#each openCounts.slice(0, 5) as st (st.ID)}
							<li class="flex items-center justify-between gap-3 px-4 py-3">
								<div class="min-w-0">
									<p class="num-mono truncate text-sm font-semibold text-foreground">{st.Reference}</p>
									<p class="mt-0.5 text-xs text-muted-foreground">
										{st.Location?.Name || `Location #${st.LocationID}`} · {st.Lines?.length ?? 0} lines
									</p>
								</div>
								<Button
									variant="outline"
									size="sm"
									class="h-7 shrink-0 px-2.5 text-xs"
									onclick={() => onNavigate('count', { countId: st.ID })}
								>
									Continue
								</Button>
							</li>
						{/each}
					</ul>
				{/if}
			</section>
		</div>
	</div>
</div>
