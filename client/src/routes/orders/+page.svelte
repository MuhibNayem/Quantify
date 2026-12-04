<script lang="ts">
	import { onMount } from 'svelte';
	import { goto } from '$app/navigation';
	import api from '$lib/api';
	import { auth } from '$lib/stores/auth';
	import { settings } from '$lib/stores/settings';
	import { notifications } from '$lib/stores/notifications';
	import { cn, formatCurrency, orderNumber } from '$lib/utils';
	import { Button } from '$lib/components/ui/button';
	import { Skeleton } from '$lib/components/ui/skeleton';
	import TimeAgo from '$lib/components/ui/time-ago.svelte';
	import EmptyState from '$lib/components/ui/empty-state.svelte';
	import { DataGrid, type DataGridColumn } from '$lib/components/ui/data-grid';
	import { toast } from 'svelte-sonner';
	import {
		AlertCircle,
		ArrowRight,
		CheckCircle2,
		Clock,
		Package,
		ShoppingBag,
		ShoppingCart,
		Sparkles,
		Undo2,
		XCircle
	} from 'lucide-svelte';

	interface OrderItem {
		ID: number;
		ProductID: number;
		Product?: { ID: number; Name: string; SKU: string };
		Quantity: number;
		UnitPrice: number;
		TotalPrice: number;
	}

	interface SalesOrder {
		ID: number;
		OrderNumber: string;
		OrderDate: string;
		TotalAmount: number;
		Status: string;
		PaymentMethod: string;
		OrderItems?: OrderItem[];
		User?: { FirstName?: string; LastName?: string; Username?: string };
		Customer?: { FirstName?: string; LastName?: string; Username?: string; Email?: string };
		HasPendingReturn?: boolean;
		AdjustedTotal?: number;
		StockOversold?: boolean;
		OfflineOrderRef?: string;
		ReconciliationNotes?: string;
	}

	let salesOrders = $state<SalesOrder[]>([]);
	let totalOrders = $state(0);
	let currentPage = $state(1);
	let pageSize = $state(20);
	let pendingReturnsCount = $state(0);
	let loading = $state(true);
	let refreshing = $state(false);
	let error = $state<string | null>(null);
	let searchQuery = $state('');
	let statusFilter = $state<'' | 'COMPLETED' | 'PENDING' | 'RETURNED' | 'CANCELLED'>('');
	let columnFilters = $state<Record<string, string>>({});
	let sortState = $state<{ key: string; direction: 'ascending' | 'descending' } | null>({
		key: 'date',
		direction: 'descending'
	});
	let serverSummary = $state({ total: 0, completed: 0, pending: 0, grossSales: 0 });

	const canAccessReturns = $derived(
		auth.hasPermission('returns.manage') || auth.hasPermission('returns.request')
	);

	function money(v: number): string {
		void $settings.currency_code;
		void $settings.locale;
		return formatCurrency(Number.isFinite(v) ? v : 0);
	}

	function customerLabel(order: SalesOrder): string {
		if (!order.Customer) return 'Walk-in Customer';
		const full = `${order.Customer.FirstName || ''} ${order.Customer.LastName || ''}`.trim();
		return full || order.Customer.Username || 'Customer';
	}

	function itemsSummary(order: SalesOrder): string {
		const items = order.OrderItems ?? [];
		if (items.length === 0) return '';
		return items
			.map((it) => `${it.Product?.Name || `Product #${it.ProductID}`} ${it.Product?.SKU || ''}`)
			.join(' ');
	}

	function effectiveTotal(order: SalesOrder): number {
		return order.AdjustedTotal !== undefined && order.AdjustedTotal < order.TotalAmount
			? order.AdjustedTotal
			: order.TotalAmount || 0;
	}

	function getStatusBadge(status: string): string {
		const s = (status || '').toUpperCase();
		if (s === 'COMPLETED') return 'badge-success';
		if (s === 'PENDING') return 'badge-warning';
		if (s === 'CANCELLED' || s === 'RETURNED') return 'badge-danger';
		return 'badge-neutral';
	}

	const columns: DataGridColumn<SalesOrder>[] = [
		{
			key: 'orderNumber',
			label: 'Order #',
			type: 'text',
			hideable: false,
			accessor: (o) => orderNumber(o),
			filterPlaceholder: 'ORD-…'
		},
		{
			key: 'customer',
			label: 'Customer',
			type: 'text',
			accessor: (o) => customerLabel(o),
			filterValue: (o) => `${customerLabel(o)} ${o.Customer?.Email ?? ''}`
		},
		{
			key: 'items',
			label: 'Items',
			type: 'number',
			align: 'left',
			accessor: (o) => (o.OrderItems ?? []).length,
			sortValue: (o) => (o.OrderItems ?? []).reduce((sum, it) => sum + (it.Quantity || 0), 0),
			filterValue: (o) => itemsSummary(o),
			filterPlaceholder: 'Product or SKU…',
			exportValue: (o) =>
				(o.OrderItems ?? [])
					.map((it) => `${it.Product?.Name || it.ProductID} x${it.Quantity}`)
					.join('; ')
		},
		{
			key: 'payment',
			label: 'Payment',
			type: 'text',
			filterType: 'select',
			filterOptions: [
				{ label: 'CASH', value: 'CASH' },
				{ label: 'SPLIT', value: 'SPLIT' },
				{ label: 'CARD', value: 'CARD' },
				{ label: 'MOBILE', value: 'MOBILE' },
				{ label: 'CREDIT', value: 'CREDIT' },
				{ label: 'BANK', value: 'BANK' }
			],
			accessor: (o) => (o.PaymentMethod || '—').toUpperCase()
		},
		{
			key: 'total',
			label: 'Total',
			type: 'currency',
			filterType: 'number',
			accessor: (o) => effectiveTotal(o),
			sortValue: (o) => effectiveTotal(o),
			filterPlaceholder: '>1000'
		},
		{
			key: 'status',
			label: 'Status',
			type: 'text',
			filterType: 'select',
			filterOptions: [
				{ label: 'COMPLETED', value: 'COMPLETED' },
				{ label: 'PENDING', value: 'PENDING' },
				{ label: 'RETURNED', value: 'RETURNED' },
				{ label: 'CANCELLED', value: 'CANCELLED' }
			],
			accessor: (o) => (o.Status || '').toUpperCase()
		},
		{
			key: 'date',
			label: 'Date',
			type: 'date',
			accessor: (o) => o.OrderDate,
			sortValue: (o) => o.OrderDate,
			filterPlaceholder: 'YYYY-MM-DD'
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

	async function loadData(isRefresh = false) {
		if (!auth.hasPermission('pos.view')) {
			toast.error('Access Denied', {
				description: 'You do not have permission to view sales orders.'
			});
			void goto('/');
			return;
		}
		if (isRefresh) refreshing = true;
		else loading = true;
		error = null;
		try {
			const params: Record<string, string | number> = {
				page: currentPage,
				limit: pageSize
			};
			if (searchQuery.trim()) params.q = searchQuery.trim();
			const effectiveStatus = columnFilters.status || statusFilter;
			if (effectiveStatus) params.status = effectiveStatus;
			if (columnFilters.orderNumber?.trim()) params.orderNumber = columnFilters.orderNumber.trim();
			if (columnFilters.customer?.trim()) params.customer = columnFilters.customer.trim();
			if (columnFilters.items?.trim()) params.items = columnFilters.items.trim();
			if (columnFilters.payment?.trim()) params.paymentMethod = columnFilters.payment.trim();
			if (columnFilters.total?.trim()) params.total = columnFilters.total.trim();
			if (columnFilters.date?.trim()) params.date = columnFilters.date.trim();
			if (sortState) {
				params.sortBy = sortState.key;
				params.sortDir = sortState.direction === 'ascending' ? 'asc' : 'desc';
			}

			const [salesRes, pendingRetRes] = await Promise.all([
				api.get('/sales/history', { params }),
				canAccessReturns
					? api
							.get('/returns', { params: { status: 'PENDING', limit: 1 } })
							.catch(() => ({ data: { total: 0, returns: [] } }))
					: Promise.resolve({ data: { total: 0, returns: [] } })
			]);
			salesOrders =
				salesRes.data.orders || salesRes.data.data || salesRes.data.items || [];
			totalOrders = Number(salesRes.data.total ?? salesOrders.length);
			if (salesRes.data.summary) {
				serverSummary = salesRes.data.summary;
			}
			pendingReturnsCount = Number(
				pendingRetRes.data?.total ??
					(Array.isArray(pendingRetRes.data?.returns) ? pendingRetRes.data.returns.length : 0)
			);
		} catch (err) {
			console.error('Failed to load sales orders', err);
			error = 'Failed to load sales orders.';
		} finally {
			loading = false;
			refreshing = false;
		}
	}

	onMount(() => {
		void loadData();
		const onReturnUpdated = () => void loadData(true);
		window.addEventListener('return-updated', onReturnUpdated);
		return () => window.removeEventListener('return-updated', onReturnUpdated);
	});

	let wasConnected = false;
	$effect(() => {
		const isConnected = $notifications.connected;
		if (!wasConnected && isConnected) {
			void loadData(true);
		}
		wasConnected = isConnected;
	});

	const summary = $derived(serverSummary);
</script>

<div class="mx-auto w-full max-w-7xl space-y-6 py-2">
	<!-- Focused Sales Orders Header -->
	<header class="page-header" data-animate="fade-up">
		<div class="min-w-0">
			<p class="flex items-center gap-2 overline">
				<span class="inline-flex rounded-md bg-primary/10 p-1 text-primary">
					<ShoppingBag class="h-3.5 w-3.5" />
				</span>
				Sales & Orders · Customer Invoices
			</p>
			<h1 class="page-title mt-2">Sales Orders</h1>
			<p class="page-sub">
				All customer POS sales, receipts, and payment status. Supplier replenishment lives under
				<a href="/purchase-orders" class="font-medium text-primary hover:underline">Purchase Orders</a>.
			</p>
		</div>

		<div class="flex flex-wrap items-center gap-2">
			{#if canAccessReturns}
				<Button
					variant="outline"
					size="sm"
					class="h-10 gap-2 px-3.5 text-sm"
					onclick={() => void goto('/returns')}
				>
					<Undo2 class="h-4 w-4" />
					Customer Returns
					{#if pendingReturnsCount > 0}
						<span class="badge-warning ml-0.5">{pendingReturnsCount}</span>
					{/if}
				</Button>
			{/if}
			<Button class="btn-soothe h-10 gap-2 px-5 text-sm font-semibold" onclick={() => void goto('/pos')}>
				<Sparkles class="h-4 w-4" />
				New Sale (POS)
			</Button>
		</div>
	</header>

	<!-- Executive Sales Summary Strip -->
	<section class="panel overflow-hidden" aria-label="Sales Orders Summary" data-animate="fade-up">
		{#if loading}
			<div class="grid grid-cols-2 divide-y divide-border/60 lg:grid-cols-4 lg:divide-x lg:divide-y-0">
				{#each [0, 1, 2, 3] as i (i)}
					<div class="space-y-2.5 px-5 py-4">
						<Skeleton class="h-3 w-20" />
						<Skeleton class="h-7 w-28" />
					</div>
				{/each}
			</div>
		{:else}
			<div class="grid grid-cols-2 divide-y divide-border/60 lg:grid-cols-4 lg:divide-x lg:divide-y-0">
				<div class="px-5 py-4">
					<p class="overline">Total Orders</p>
					<p class="kpi-num mt-2 text-2xl text-foreground">{summary.total}</p>
					<p class="mt-1 text-xs text-muted-foreground">Customer POS & credit sales</p>
				</div>
				<div class="px-5 py-4">
					<p class="overline">Completed</p>
					<p class="kpi-num mt-2 text-2xl text-foreground">{summary.completed}</p>
					<p class="mt-1 text-xs text-muted-foreground">Paid & fulfilled at register</p>
				</div>
				<div class="px-5 py-4">
					<p class="overline">Pending / Credit</p>
					<p
						class="kpi-num mt-2 text-2xl {summary.pending > 0
							? 'text-warning'
							: 'text-muted-foreground'}"
					>
						{summary.pending}
					</p>
					<p class="mt-1 text-xs text-muted-foreground">Awaiting payment settlement</p>
				</div>
				<div class="px-5 py-4">
					<p class="overline">Net Order Volume</p>
					<p class="kpi-num mt-2 text-2xl text-foreground">{money(summary.grossSales)}</p>
					<p class="mt-1 text-xs text-muted-foreground">Adjusted for approved returns</p>
				</div>
			</div>
		{/if}
	</section>

	{#if error}
		<div class="panel flex flex-col items-center gap-3 px-6 py-12 text-center">
			<AlertCircle class="h-8 w-8 text-danger" />
			<p class="font-medium text-foreground">{error}</p>
			<Button variant="outline" size="sm" onclick={() => void loadData()}>Try again</Button>
		</div>
	{:else}
		<section data-animate="fade-up">
			<DataGrid
				caption="Sales Orders"
				rows={salesOrders}
				{columns}
				getRowKey={(o) => o.ID}
				loading={loading || refreshing}
				serverSide
				bind:page={currentPage}
				bind:pageSize={pageSize}
				totalItems={totalOrders}
				bind:searchValue={searchQuery}
				searchPlaceholder="Search order #, customer, product, payment…"
				defaultSort={{ key: 'date', direction: 'descending' }}
				exportFilename="sales-orders"
				itemLabel="orders"
				onPageChange={(p) => {
					currentPage = p;
					void loadData(true);
				}}
				onPageSizeChange={(s) => {
					pageSize = s;
					currentPage = 1;
					void loadData(true);
				}}
				onSearchChange={(q) => {
					searchQuery = q;
					currentPage = 1;
					void loadData(true);
				}}
				onFilterChange={(f) => {
					columnFilters = f;
					currentPage = 1;
					void loadData(true);
				}}
				onSortChange={(s) => {
					sortState = s;
					currentPage = 1;
					void loadData(true);
				}}
				onRefresh={() => void loadData(true)}
			>
				{#snippet toolbarLeft()}
					<div class="inline-flex rounded-lg border border-border/70 bg-muted/40 p-0.5 text-xs">
						{#each [
							{ id: '', label: 'All' },
							{ id: 'COMPLETED', label: 'Completed' },
							{ id: 'PENDING', label: 'Pending' },
							{ id: 'RETURNED', label: 'Returned' },
							{ id: 'CANCELLED', label: 'Cancelled' }
						] as opt (opt.id)}
							<button
								type="button"
								onclick={() => {
									statusFilter = opt.id as typeof statusFilter;
									currentPage = 1;
									void loadData(true);
								}}
								class={cn(
									'rounded-md px-2.5 py-1 font-medium transition-colors',
									statusFilter === opt.id
										? 'bg-card text-foreground shadow-xs'
										: 'text-muted-foreground hover:text-foreground'
								)}
							>
								{opt.label}
							</button>
						{/each}
					</div>
				{/snippet}

				{#snippet cell({ row: order, column })}
					{@const items = order.OrderItems ?? []}
					{@const hasAdj =
						order.AdjustedTotal !== undefined && order.AdjustedTotal < order.TotalAmount}
					{#if column.key === 'orderNumber'}
						<div class="flex flex-col">
							<a
								href="/orders/{encodeURIComponent(order.OrderNumber)}"
								title={orderNumber(order)}
								class="num-mono block max-w-[128px] truncate text-xs font-semibold text-foreground hover:text-primary hover:underline"
							>
								{orderNumber(order)}
							</a>
							{#if order.HasPendingReturn}
								<span class="mt-0.5 text-[11px] font-semibold text-warning">
									Return pending review
								</span>
							{/if}
							{#if order.StockOversold}
								<span
									class="mt-0.5 text-[11px] font-semibold text-destructive"
									title={order.ReconciliationNotes || 'Offline replay exceeded live stock — flagged for cycle count'}
								>
									Offline oversell flagged
								</span>
							{/if}
						</div>
					{:else if column.key === 'customer'}
						<div class="max-w-[132px] truncate font-medium text-foreground">{customerLabel(order)}</div>
						{#if order.Customer?.Email}
							<div class="max-w-[132px] truncate text-xs text-muted-foreground">{order.Customer.Email}</div>
						{/if}
					{:else if column.key === 'items'}
						<div class="max-w-[148px] truncate font-sans text-sm text-foreground">
							{#if items.length > 0}
								{items[0].Product?.Name || `Product #${items[0].ProductID}`}
								<span class="num-mono text-xs text-muted-foreground">×{items[0].Quantity}</span>
								{#if items.length > 1}
									<span class="text-xs text-muted-foreground"> +{items.length - 1} more</span>
								{/if}
							{:else}
								<span class="text-muted-foreground">—</span>
							{/if}
						</div>
					{:else if column.key === 'payment'}
						<span class="text-xs font-medium text-muted-foreground uppercase">
							{order.PaymentMethod || '—'}
						</span>
					{:else if column.key === 'total'}
						{#if hasAdj}
							<div class="font-semibold text-success">
								{money(order.AdjustedTotal ?? order.TotalAmount)}
							</div>
							<div class="text-[11px] text-muted-foreground line-through">
								{money(order.TotalAmount)}
							</div>
						{:else}
							<div class="font-semibold text-foreground">{money(order.TotalAmount)}</div>
						{/if}
					{:else if column.key === 'status'}
						<span class={cn('uppercase', getStatusBadge(order.Status))}>
							{#if order.Status === 'COMPLETED'}
								<CheckCircle2 class="h-3 w-3" />
							{:else if order.Status === 'PENDING'}
								<Clock class="h-3 w-3" />
							{:else if order.Status === 'CANCELLED' || order.Status === 'RETURNED'}
								<XCircle class="h-3 w-3" />
							{:else}
								<Package class="h-3 w-3" />
							{/if}
							{order.Status}
						</span>
					{:else if column.key === 'date'}
						<span class="text-xs whitespace-nowrap text-muted-foreground">
							<TimeAgo date={order.OrderDate} />
						</span>
					{:else if column.key === 'actions'}
						<div class="flex items-center justify-end gap-1 whitespace-nowrap">
							{#if canAccessReturns && order.Status === 'COMPLETED'}
								<Button
									variant="ghost"
									size="sm"
									class="h-7 gap-1 px-2 text-xs text-muted-foreground hover:text-foreground"
									onclick={() =>
										void goto(`/returns?order=${encodeURIComponent(order.OrderNumber)}`)}
								>
									<Undo2 class="h-3.5 w-3.5" />
									Return
								</Button>
							{/if}
							<Button
								href="/orders/{encodeURIComponent(order.OrderNumber)}"
								variant="ghost"
								size="sm"
								class="h-7 gap-1 px-2 text-xs text-primary hover:bg-primary/10"
							>
								Details
								<ArrowRight class="h-3 w-3" />
							</Button>
						</div>
					{/if}
				{/snippet}

				{#snippet empty()}
					<EmptyState
						icon={ShoppingCart}
						title={salesOrders.length === 0 ? 'No sales orders yet' : 'No matching orders'}
						description={salesOrders.length === 0
							? 'Sales you complete at POS will appear here.'
							: 'Try adjusting your search query, status pill, or column header filters.'}
						actionLabel={salesOrders.length === 0 ? 'Open POS' : 'Reset Filters'}
						onAction={() => {
							if (salesOrders.length === 0) void goto('/pos');
							else {
								searchQuery = '';
								statusFilter = '';
							}
						}}
					/>
				{/snippet}
			</DataGrid>
		</section>
	{/if}
</div>
