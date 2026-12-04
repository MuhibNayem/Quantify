<script lang="ts">
	import { onMount } from 'svelte';
	import { page } from '$app/stores';
	import { goto } from '$app/navigation';
	import { ordersApi } from '$lib/api/orders';
	import { returnsApi } from '$lib/api/returns';
	import { auth } from '$lib/stores/auth';
	import { settings } from '$lib/stores/settings';
	import { cn, formatCurrency, formatDate, orderNumber, returnNumber } from '$lib/utils';
	import { Button } from '$lib/components/ui/button';
	import { Skeleton } from '$lib/components/ui/skeleton';
	import { Textarea } from '$lib/components/ui/textarea';
	import FormDrawer from '$lib/components/ui/form-drawer.svelte';
	import TimeAgo from '$lib/components/ui/time-ago.svelte';
	import EmptyState from '$lib/components/ui/empty-state.svelte';
	import { DataGrid, type DataGridColumn } from '$lib/components/ui/data-grid';
	import ReturnRequestModal from '$lib/components/returns/ReturnRequestModal.svelte';
	import { toast } from 'svelte-sonner';
	import {
		ArrowRight,
		CheckCircle2,
		ExternalLink,
		Eye,
		Loader2,
		Plus,
		Truck,
		Undo2,
		User,
		XCircle
	} from 'lucide-svelte';

	type ReturnItemRow = {
		ID: number;
		OrderItemID: number;
		ProductID: number;
		Product?: { ID: number; Name: string; SKU: string };
		OrderItem?: { UnitPrice?: number };
		Quantity: number;
		Condition?: string;
		Reason?: string;
	};

	type CustomerReturnRow = {
		ID: number;
		OrderID: number;
		Order?: {
			ID: number;
			OrderNumber: string;
			PaymentMethod?: string;
			TotalAmount?: number;
			Customer?: { FirstName?: string; LastName?: string; Username?: string; Email?: string };
		};
		UserID: number;
		User?: { ID: number; Username?: string; FirstName?: string; LastName?: string };
		Status: string;
		Reason?: string;
		RefundAmount: number;
		AdvanceCredit?: string | number;
		ApprovedBy?: number | null;
		ApprovedAt?: string | null;
		JournalEntryID?: number | null;
		CreatedAt: string;
		ReturnItems?: ReturnItemRow[];
	};

	const canManage = $derived(auth.hasPermission('returns.manage'));
	const canRequest = $derived(auth.hasPermission('returns.request') || canManage);

	let returns = $state<CustomerReturnRow[]>([]);
	let totalReturns = $state(0);
	let currentPage = $state(1);
	let pageSize = $state(20);
	let loading = $state(true);
	let refreshing = $state(false);
	let searchQuery = $state('');
	let statusFilter = $state<'' | 'PENDING' | 'APPROVED' | 'REJECTED'>('');
	let scopeFilter = $state<'all' | 'mine'>('all');
	let columnFilters = $state<Record<string, string>>({});
	let sortState = $state<{ key: string; direction: 'ascending' | 'descending' } | null>({
		key: 'returnNumber',
		direction: 'descending'
	});
	let serverSummary = $state({ total: 0, pending: 0, approved: 0, rejected: 0, refundedTotal: 0 });

	// Create return drawer
	let createOpen = $state(false);
	let preselectedOrder = $state<any | null>(null);

	// Return details slide-over drawer
	let detailOpen = $state(false);
	let detailLoading = $state(false);
	let detailReturn = $state<CustomerReturnRow | null>(null);
	let processingId = $state<number | null>(null);
	let showRejectBox = $state(false);
	let rejectReason = $state('');

	$effect(() => {
		if (!canManage && !canRequest) {
			toast.error('Access Denied', {
				description: 'You do not have permission to access customer returns.'
			});
			void goto('/');
		}
	});

	function money(v: number | string | null | undefined): string {
		void $settings.currency_code;
		void $settings.locale;
		const n = typeof v === 'number' ? v : parseFloat(String(v ?? 0));
		return formatCurrency(Number.isFinite(n) ? n : 0);
	}

	function customerDisplay(ret: CustomerReturnRow): { name: string; sub: string } {
		const cust = ret.Order?.Customer;
		if (cust) {
			const full = `${cust.FirstName || ''} ${cust.LastName || ''}`.trim();
			return {
				name: full || cust.Username || 'Customer',
				sub: cust.Email || cust.Username || 'Registered customer'
			};
		}
		return { name: 'Walk-in Customer', sub: 'Unassigned customer' };
	}

	function staffDisplay(ret: CustomerReturnRow): string {
		if (!ret.User) return `Staff #${ret.UserID}`;
		const full = `${ret.User.FirstName || ''} ${ret.User.LastName || ''}`.trim();
		return ret.User.Username || full || `Staff #${ret.UserID}`;
	}

	function statusBadge(status: string): string {
		const s = (status || '').toUpperCase();
		if (s === 'APPROVED' || s === 'COMPLETED') return 'badge-success';
		if (s === 'REJECTED') return 'badge-danger';
		return 'badge-warning';
	}

	const columns: DataGridColumn<CustomerReturnRow>[] = [
		{
			key: 'returnNumber',
			label: 'Return #',
			type: 'number',
			align: 'left',
			hideable: false,
			accessor: (r) => returnNumber(r.ID),
			sortValue: (r) => r.ID,
			filterValue: (r) => returnNumber(r.ID),
			filterPlaceholder: 'RET-…'
		},
		{
			key: 'customer',
			label: 'Customer',
			type: 'text',
			accessor: (r) => customerDisplay(r).name,
			filterValue: (r) => `${customerDisplay(r).name} ${customerDisplay(r).sub}`
		},
		{
			key: 'loggedBy',
			label: 'Logged By',
			type: 'text',
			accessor: (r) => staffDisplay(r)
		},
		{
			key: 'order',
			label: 'Original Order',
			type: 'text',
			accessor: (r) => (r.Order?.OrderNumber ? orderNumber(r.Order) : `Order #${r.OrderID}`)
		},
		{
			key: 'items',
			label: 'Returned Items',
			type: 'text',
			accessor: (r) =>
				(r.ReturnItems ?? [])
					.map((it) => `${it.Product?.Name || `Product #${it.ProductID}`} x${it.Quantity}`)
					.join('; ') || r.Reason || '—',
			filterValue: (r) =>
				(r.ReturnItems ?? [])
					.map((it) => `${it.Product?.Name || ''} ${it.Product?.SKU || ''} ${it.Reason || ''}`)
					.join(' ') +
				' ' +
				(r.Reason || '')
		},
		{
			key: 'refund',
			label: 'Refund',
			type: 'currency',
			filterType: 'number',
			accessor: (r) => Number(r.RefundAmount || 0),
			filterPlaceholder: '>500'
		},
		{
			key: 'status',
			label: 'Status',
			type: 'text',
			filterType: 'select',
			filterOptions: [
				{ label: 'PENDING', value: 'PENDING' },
				{ label: 'APPROVED', value: 'APPROVED' },
				{ label: 'REJECTED', value: 'REJECTED' }
			],
			accessor: (r) => (r.Status || '').toUpperCase()
		},
		{
			key: 'date',
			label: 'Logged',
			type: 'date',
			defaultHidden: true,
			accessor: (r) => r.CreatedAt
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

	async function loadReturns(isRefresh = false) {
		if (isRefresh) refreshing = true;
		else loading = true;
		try {
			const effectiveStatus = columnFilters.status || statusFilter;
			const effectiveScope = !canManage ? 'mine' : scopeFilter === 'mine' ? 'mine' : undefined;
			const data = await returnsApi.listReturns({
				page: currentPage,
				limit: pageSize,
				q: searchQuery.trim() || undefined,
				status: effectiveStatus || undefined,
				scope: effectiveScope,
				returnNumber: columnFilters.returnNumber?.trim() || undefined,
				customer: columnFilters.customer?.trim() || undefined,
				loggedBy: columnFilters.loggedBy?.trim() || undefined,
				orderNumber: columnFilters.order?.trim() || undefined,
				items: columnFilters.items?.trim() || undefined,
				refund: columnFilters.refund?.trim() || undefined,
				sortBy: sortState?.key,
				sortDir: sortState ? (sortState.direction === 'ascending' ? 'asc' : 'desc') : undefined
			});
			const list: CustomerReturnRow[] = Array.isArray(data?.returns)
				? data.returns
				: Array.isArray(data)
					? data
					: [];
			returns = list;
			totalReturns = Number(data?.total ?? list.length);
			if (data?.summary) {
				serverSummary = data.summary;
			}
		} catch (e) {
			console.error(e);
			toast.error('Failed to load customer returns');
		} finally {
			loading = false;
			refreshing = false;
		}
	}

	async function openDetails(ret: CustomerReturnRow) {
		detailReturn = ret;
		detailOpen = true;
		showRejectBox = false;
		rejectReason = '';
		detailLoading = true;
		try {
			const res = await returnsApi.getReturn(ret.ID);
			if (res?.return) detailReturn = res.return;
		} catch {
			// Keep list snapshot if detail fetch fails
		} finally {
			detailLoading = false;
		}
	}

	async function handleProcess(returnId: number, action: 'approve' | 'reject', notes?: string) {
		if (action === 'reject' && !notes?.trim()) {
			toast.warning('Enter a reason for rejecting this return');
			return;
		}
		processingId = returnId;
		try {
			await returnsApi.processReturn(returnId, action, notes?.trim());
			toast.success(
				action === 'approve'
					? 'Customer return approved — refund & restock posted'
					: 'Customer return rejected'
			);
			showRejectBox = false;
			rejectReason = '';
			await loadReturns(true);
			if (detailReturn && detailReturn.ID === returnId) {
				const res = await returnsApi.getReturn(returnId).catch(() => null);
				if (res?.return) detailReturn = res.return;
			}
		} catch (e) {
			const msg =
				(e as { response?: { data?: { error?: string } } })?.response?.data?.error ||
				`Failed to ${action} return`;
			toast.error(msg);
		} finally {
			processingId = null;
		}
	}

	function openCreateDrawer(order: any | null = null) {
		preselectedOrder = order;
		createOpen = true;
	}

	// Support deep-link `/returns?order=ORD-...` from Sales Orders page
	let handledOrderParam = '';
	$effect(() => {
		const orderParam = $page.url.searchParams.get('order') || '';
		if (orderParam && orderParam !== handledOrderParam) {
			handledOrderParam = orderParam;
			ordersApi
				.getOrder(orderParam)
				.then((res) => {
					if (res?.order) openCreateDrawer(res.order);
				})
				.catch(() => {
					toast.error(`Order ${orderParam} could not be loaded`);
				});
		}
	});

	// Deep link `/returns?return=<id>` from notifications: open that return.
	let handledReturnParam = 0;
	$effect(() => {
		const id = Number($page.url.searchParams.get('return'));
		if (id > 0 && id !== handledReturnParam) {
			handledReturnParam = id;
			void openDetails({ ID: id } as CustomerReturnRow);
		}
	});

	const summary = $derived(serverSummary);

	onMount(() => {
		if (!canManage && !canRequest) return;
		void loadReturns();
	});
</script>

<div class="mx-auto w-full max-w-7xl space-y-6 py-2">
	<!-- Clear Header Distinguishing Customer Returns from Supplier Returns -->
	<header class="page-header" data-animate="fade-up">
		<div class="min-w-0">
			<p class="flex items-center gap-2 overline">
				<span class="inline-flex rounded-md bg-primary/10 p-1 text-primary">
					<Undo2 class="h-3.5 w-3.5" />
				</span>
				Sales & After-Sales · Customer RMA
			</p>
			<h1 class="page-title mt-2">Customer Returns</h1>
			<p class="page-sub">
				Items returned <strong>by customers</strong> to your shop for refund or restock. Looking to return
				stock to a supplier? Open
				<a href="/purchase-returns" class="font-medium text-primary hover:underline">Purchase Returns</a>.
			</p>
		</div>

		<div class="flex flex-wrap items-center gap-2">
			<Button
				variant="outline"
				size="sm"
				class="h-10 gap-1.5 px-3.5 text-sm"
				onclick={() => void goto('/purchase-returns')}
			>
				<Truck class="h-4 w-4" />
				Supplier Returns
				<ArrowRight class="h-3.5 w-3.5" />
			</Button>
			{#if canRequest}
				<Button
					class="btn-soothe h-10 gap-2 px-5 text-sm font-semibold"
					onclick={() => openCreateDrawer(null)}
				>
					<Plus class="h-4 w-4" />
					Log Customer Return
				</Button>
			{/if}
		</div>
	</header>

	<!-- Executive RMA Summary Strip -->
	<section class="panel overflow-hidden" aria-label="Customer Returns Summary" data-animate="fade-up">
		{#if loading}
			<div class="grid grid-cols-2 divide-y divide-border/60 lg:grid-cols-4 lg:divide-x lg:divide-y-0">
				{#each [0, 1, 2, 3] as i (i)}
					<div class="space-y-2.5 px-5 py-4">
						<Skeleton class="h-3 w-20" />
						<Skeleton class="h-7 w-24" />
					</div>
				{/each}
			</div>
		{:else}
			<div class="grid grid-cols-2 divide-y divide-border/60 lg:grid-cols-4 lg:divide-x lg:divide-y-0">
				<div class="px-5 py-4">
					<p class="overline">Total Customer Returns</p>
					<p class="kpi-num mt-2 text-2xl text-foreground">{summary.total}</p>
					<p class="mt-1 text-xs text-muted-foreground">All logged customer RMAs</p>
				</div>
				<button
					type="button"
					onclick={() => {
						statusFilter = statusFilter === 'PENDING' ? '' : 'PENDING';
						currentPage = 1;
						void loadReturns(true);
					}}
					class="px-5 py-4 text-left transition-colors hover:bg-muted/30"
				>
					<p class="overline">Pending Approval</p>
					<p
						class="kpi-num mt-2 text-2xl {summary.pending > 0
							? 'text-warning'
							: 'text-muted-foreground'}"
					>
						{summary.pending}
					</p>
					<p class="mt-1 text-xs text-muted-foreground">Awaiting review & restock</p>
				</button>
				<button
					type="button"
					onclick={() => {
						statusFilter = statusFilter === 'APPROVED' ? '' : 'APPROVED';
						currentPage = 1;
						void loadReturns(true);
					}}
					class="px-5 py-4 text-left transition-colors hover:bg-muted/30"
				>
					<p class="overline">Approved Refunds</p>
					<p class="kpi-num mt-2 text-2xl text-foreground">{money(summary.refundedTotal)}</p>
					<p class="mt-1 text-xs text-muted-foreground">
						{summary.approved} approved {summary.approved === 1 ? 'return' : 'returns'}
					</p>
				</button>
				<button
					type="button"
					onclick={() => {
						statusFilter = statusFilter === 'REJECTED' ? '' : 'REJECTED';
						currentPage = 1;
						void loadReturns(true);
					}}
					class="px-5 py-4 text-left transition-colors hover:bg-muted/30"
				>
					<p class="overline">Rejected</p>
					<p class="kpi-num mt-2 text-2xl text-muted-foreground">{summary.rejected}</p>
					<p class="mt-1 text-xs text-muted-foreground">Declined return requests</p>
				</button>
			</div>
		{/if}
	</section>

	<!-- Unified Customer Returns DataGrid -->
	<section data-animate="fade-up">
		<DataGrid
			caption="Customer Returns"
			rows={returns}
			{columns}
			getRowKey={(r) => r.ID}
			loading={loading || refreshing}
			serverSide
			bind:page={currentPage}
			bind:pageSize={pageSize}
			totalItems={totalReturns}
			bind:searchValue={searchQuery}
			searchPlaceholder="Search return #, order #, customer, staff, product…"
			defaultSort={{ key: 'returnNumber', direction: 'descending' }}
			exportFilename="customer-returns"
			itemLabel="returns"
			onPageChange={(p) => {
				currentPage = p;
				void loadReturns(true);
			}}
			onPageSizeChange={(s) => {
				pageSize = s;
				currentPage = 1;
				void loadReturns(true);
			}}
			onSearchChange={(q) => {
				searchQuery = q;
				currentPage = 1;
				void loadReturns(true);
			}}
			onFilterChange={(f) => {
				columnFilters = f;
				currentPage = 1;
				void loadReturns(true);
			}}
			onSortChange={(s) => {
				sortState = s;
				currentPage = 1;
				void loadReturns(true);
			}}
			onRefresh={() => void loadReturns(true)}
			onRowClick={(ret) => void openDetails(ret)}
		>
			{#snippet toolbarLeft()}
				<div class="inline-flex rounded-lg border border-border/70 bg-muted/40 p-0.5 text-xs">
					{#each [
						{ id: '', label: 'All' },
						{ id: 'PENDING', label: 'Pending' },
						{ id: 'APPROVED', label: 'Approved' },
						{ id: 'REJECTED', label: 'Rejected' }
					] as opt (opt.id)}
						<button
							type="button"
							onclick={() => {
								statusFilter = opt.id as typeof statusFilter;
								currentPage = 1;
								void loadReturns(true);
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

				{#if canManage}
					<div class="inline-flex rounded-lg border border-border/70 bg-muted/40 p-0.5 text-xs">
						<button
							type="button"
							onclick={() => {
								scopeFilter = 'all';
								currentPage = 1;
								void loadReturns(true);
							}}
							class={cn(
								'rounded-md px-2.5 py-1 font-medium transition-colors',
								scopeFilter === 'all'
									? 'bg-card text-foreground shadow-xs'
									: 'text-muted-foreground hover:text-foreground'
							)}
						>
							All Returns
						</button>
						<button
							type="button"
							onclick={() => {
								scopeFilter = 'mine';
								currentPage = 1;
								void loadReturns(true);
							}}
							class={cn(
								'rounded-md px-2.5 py-1 font-medium transition-colors',
								scopeFilter === 'mine'
									? 'bg-card text-foreground shadow-xs'
									: 'text-muted-foreground hover:text-foreground'
							)}
						>
							Logged by Me
						</button>
					</div>
				{/if}
			{/snippet}

			{#snippet cell({ row: ret, column })}
				{@const cust = customerDisplay(ret)}
				{@const items = ret.ReturnItems || []}
				{#if column.key === 'returnNumber'}
					<button
						type="button"
						onclick={(e) => {
							e.stopPropagation();
							void openDetails(ret);
						}}
						class="num-mono whitespace-nowrap font-semibold text-primary hover:underline"
					>
						{returnNumber(ret.ID)}
					</button>
					<div class="font-sans text-[11px] whitespace-nowrap text-muted-foreground">
						<TimeAgo date={ret.CreatedAt} />
					</div>
				{:else if column.key === 'customer'}
					<div class="max-w-[160px] truncate font-medium text-foreground">{cust.name}</div>
					<div class="max-w-[160px] truncate text-xs text-muted-foreground">{cust.sub}</div>
				{:else if column.key === 'loggedBy'}
					<span class="inline-flex items-center gap-1 whitespace-nowrap text-xs font-medium text-muted-foreground">
						<User class="h-3 w-3 shrink-0" />
						{staffDisplay(ret)}
					</span>
				{:else if column.key === 'order'}
					{#if ret.Order?.OrderNumber}
						<a
							href="/orders/{encodeURIComponent(ret.Order.OrderNumber)}"
							title={orderNumber(ret.Order)}
							onclick={(e) => e.stopPropagation()}
							class="num-mono block max-w-[155px] truncate text-xs font-medium text-foreground hover:text-primary hover:underline"
						>
							{orderNumber(ret.Order)}
						</a>
					{:else}
						<span class="num-mono text-xs whitespace-nowrap text-muted-foreground">Order #{ret.OrderID}</span>
					{/if}
				{:else if column.key === 'items'}
					{#if items.length > 0}
						<div class="max-w-[190px] truncate text-sm text-foreground">
							{items[0].Product?.Name || `Product #${items[0].ProductID}`}
							<span class="num-mono text-xs text-muted-foreground">×{items[0].Quantity}</span>
							{#if items.length > 1}
								<span class="text-xs text-muted-foreground"> +{items.length - 1} more</span>
							{/if}
						</div>
						{#if items[0].Reason}
							<div class="text-xs text-muted-foreground">{items[0].Reason}</div>
						{/if}
					{:else}
						<span class="text-xs text-muted-foreground">{ret.Reason || '—'}</span>
					{/if}
				{:else if column.key === 'refund'}
					<span class="font-semibold text-foreground">{money(ret.RefundAmount)}</span>
				{:else if column.key === 'status'}
					<span class={cn('uppercase', statusBadge(ret.Status))}>{ret.Status}</span>
				{:else if column.key === 'date'}
					<span class="text-xs whitespace-nowrap text-muted-foreground">
						{formatDate(ret.CreatedAt)}
					</span>
				{:else if column.key === 'actions'}
					<div
						class="flex items-center justify-end gap-1 whitespace-nowrap"
						onclick={(e) => e.stopPropagation()}
					>
						<Button
							type="button"
							variant="outline"
							size="sm"
							class="h-7 gap-1 px-2.5 text-xs"
							onclick={() => void openDetails(ret)}
						>
							<Eye class="h-3.5 w-3.5" />
							Details
						</Button>
						{#if canManage && ret.Status === 'PENDING'}
							<Button
								type="button"
								size="sm"
								class="btn-soothe h-7 gap-1 px-2.5 text-xs"
								disabled={processingId === ret.ID}
								onclick={() => void handleProcess(ret.ID, 'approve')}
							>
								{#if processingId === ret.ID}
									<Loader2 class="h-3.5 w-3.5 animate-spin" />
								{:else}
									<CheckCircle2 class="h-3.5 w-3.5" />
								{/if}
								Approve
							</Button>
						{/if}
					</div>
				{/if}
			{/snippet}

			{#snippet empty()}
				<EmptyState
					icon={Undo2}
					title={returns.length === 0 ? 'No customer returns yet' : 'No matching returns'}
					description={returns.length === 0
						? 'Log a return when a customer brings back purchased items for refund or restock.'
						: 'Try clearing your search, status filter, or column header filters.'}
					actionLabel={returns.length === 0 && canRequest ? 'Log Customer Return' : 'Clear Filters'}
					onAction={() => {
						if (returns.length === 0 && canRequest) openCreateDrawer(null);
						else {
							searchQuery = '';
							statusFilter = '';
							scopeFilter = 'all';
						}
					}}
				/>
			{/snippet}
		</DataGrid>
	</section>
</div>

<!-- Return Details Slide-Over Drawer -->
<FormDrawer
	bind:open={detailOpen}
	size="lg"
	overline="Customer RMA · Return Details"
	title={detailReturn ? returnNumber(detailReturn.ID) : 'Return Details'}
	subtitle={detailReturn
		? `Submitted ${formatDate(detailReturn.CreatedAt)} · Status: ${detailReturn.Status}`
		: ''}
	icon={Undo2}
>
	{#if detailLoading && !detailReturn}
		<div class="space-y-3 py-6">
			<Skeleton class="h-20 w-full" />
			<Skeleton class="h-32 w-full" />
		</div>
	{:else if detailReturn}
		{@const cust = customerDisplay(detailReturn)}
		{@const items = detailReturn.ReturnItems || []}
		<div class="space-y-5">
			<!-- Status & Financial Strip -->
			<div
				class="grid grid-cols-2 divide-y divide-border/60 rounded-xl border border-border/70 bg-muted/25 sm:grid-cols-3 sm:divide-x sm:divide-y-0"
			>
				<div class="px-4 py-3">
					<p class="overline">Status</p>
					<div class="mt-1.5">
						<span class={cn('uppercase', statusBadge(detailReturn.Status))}>
							{detailReturn.Status}
						</span>
					</div>
				</div>
				<div class="px-4 py-3">
					<p class="overline">Refund Amount</p>
					<p class="kpi-num mt-1.5 text-xl text-foreground">{money(detailReturn.RefundAmount)}</p>
				</div>
				<div class="col-span-2 px-4 py-3 sm:col-span-1">
					<p class="overline">Ledger Reference</p>
					<p class="num-mono mt-1.5 text-sm font-medium text-foreground">
						{#if detailReturn.JournalEntryID}
							<a href="/finance" class="text-primary hover:underline">
								JE #{detailReturn.JournalEntryID}
							</a>
						{:else}
							Pending approval
						{/if}
					</p>
				</div>
			</div>

			<!-- Customer vs Staff & Linked Order -->
			<fieldset class="form-section space-y-3">
				<legend class="form-legend">Customer & Original Order</legend>
				<dl class="grid grid-cols-1 gap-3 text-sm sm:grid-cols-2">
					<div>
						<dt class="text-xs text-muted-foreground">Customer (Returning Goods)</dt>
						<dd class="mt-0.5 font-semibold text-foreground">{cust.name}</dd>
						<dd class="text-xs text-muted-foreground">{cust.sub}</dd>
					</div>
					<div>
						<dt class="text-xs text-muted-foreground">Logged By (Staff)</dt>
						<dd class="mt-0.5 font-medium text-foreground">{staffDisplay(detailReturn)}</dd>
						<dd class="text-xs text-muted-foreground">
							Submitted {formatDate(detailReturn.CreatedAt)}
						</dd>
					</div>
					<div class="sm:col-span-2">
						<dt class="text-xs text-muted-foreground">Original Sales Order</dt>
						<dd class="mt-1 flex items-center justify-between gap-2 rounded-lg border border-border/70 bg-card/70 px-3 py-2">
							<span class="num-mono font-semibold text-foreground">
								{detailReturn.Order?.OrderNumber
									? orderNumber(detailReturn.Order)
									: `Order #${detailReturn.OrderID}`}
							</span>
							{#if detailReturn.Order?.OrderNumber}
								<a
									href="/orders/{encodeURIComponent(detailReturn.Order.OrderNumber)}"
									class="inline-flex items-center gap-1 text-xs font-medium text-primary hover:underline"
								>
									Open Order
									<ExternalLink class="h-3 w-3" />
								</a>
							{/if}
						</dd>
					</div>
				</dl>
			</fieldset>

			<!-- Returned Items -->
			<fieldset class="form-section space-y-3">
				<legend class="form-legend">Returned Line Items ({items.length})</legend>
				{#if items.length === 0}
					<p class="py-4 text-center text-sm text-muted-foreground">
						No line items recorded on this return.
					</p>
				{:else}
					<ul class="space-y-2.5">
						{#each items as item (item.ID)}
							<li
								class="flex items-start justify-between gap-3 rounded-xl border border-border/70 bg-card/70 p-3.5"
							>
								<div class="min-w-0">
									{#if item.Product?.SKU || item.ProductID}
										<a
											href="/products/{encodeURIComponent(item.Product?.SKU || String(item.ProductID))}?tab=stock"
											class="font-medium text-foreground hover:text-primary hover:underline"
										>
											{item.Product?.Name || `Product #${item.ProductID}`}
										</a>
										{#if item.Product?.SKU}
											<p class="num-mono text-xs text-muted-foreground">{item.Product.SKU}</p>
										{/if}
									{:else}
										<p class="font-medium text-foreground">
											{item.Product?.Name || `Product #${item.ProductID}`}
										</p>
									{/if}
									<p class="mt-1 text-xs text-muted-foreground">
										Qty: <strong class="num-mono text-foreground">{item.Quantity}</strong>
										{#if item.Reason}· Reason: {item.Reason}{/if}
									</p>
								</div>
								<span
									class={cn(
										'shrink-0 uppercase',
										item.Condition === 'DAMAGED' ? 'badge-danger' : 'badge-success'
									)}
								>
									{item.Condition || 'GOOD'}
								</span>
							</li>
						{/each}
					</ul>
				{/if}
			</fieldset>

			<!-- Inline Rejection Reason Input (when manager clicks Reject) -->
			{#if showRejectBox && canManage && detailReturn.Status === 'PENDING'}
				<fieldset class="form-section space-y-2 border-danger/30">
					<legend class="form-legend text-danger">Rejection Reason</legend>
					<Textarea
						bind:value={rejectReason}
						placeholder="Explain why this return request is being rejected…"
						class="text-sm"
					/>
					<div class="flex justify-end gap-2 pt-1">
						<Button
							type="button"
							variant="ghost"
							size="sm"
							onclick={() => {
								showRejectBox = false;
								rejectReason = '';
							}}
						>
							Cancel
						</Button>
						<Button
							type="button"
							variant="destructive"
							size="sm"
							disabled={processingId === detailReturn.ID || !rejectReason.trim()}
							onclick={() =>
								detailReturn && void handleProcess(detailReturn.ID, 'reject', rejectReason)}
						>
							Confirm Rejection
						</Button>
					</div>
				</fieldset>
			{/if}
		</div>
	{/if}

	{#snippet footer()}
		<div class="flex items-center justify-between gap-3">
			<Button type="button" variant="ghost" onclick={() => (detailOpen = false)}>Close</Button>
			{#if detailReturn && canManage && detailReturn.Status === 'PENDING'}
				<div class="flex items-center gap-2">
					{#if !showRejectBox}
						<Button
							type="button"
							variant="outline"
							class="h-10 gap-1.5 text-danger hover:bg-danger/10"
							disabled={processingId === detailReturn.ID}
							onclick={() => (showRejectBox = true)}
						>
							<XCircle class="h-4 w-4" />
							Reject
						</Button>
					{/if}
					<Button
						type="button"
						class="btn-soothe h-10 gap-1.5 px-5"
						disabled={processingId === detailReturn.ID}
						onclick={() => detailReturn && void handleProcess(detailReturn.ID, 'approve')}
					>
						{#if processingId === detailReturn.ID}
							<Loader2 class="h-4 w-4 animate-spin" />
						{:else}
							<CheckCircle2 class="h-4 w-4" />
						{/if}
						Approve & Refund
					</Button>
				</div>
			{/if}
		</div>
	{/snippet}
</FormDrawer>

<!-- Log New Customer Return Slide-Over Drawer -->
<ReturnRequestModal
	bind:open={createOpen}
	initialOrder={preselectedOrder}
	onsubmitted={() => void loadReturns(true)}
/>
