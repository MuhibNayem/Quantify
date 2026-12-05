<script lang="ts">
	import { onMount } from 'svelte';
	import { goto } from '$app/navigation';
	import { page as pageUrl } from '$app/stores';
	import { purchaseOrdersApi, suppliersApi } from '$lib/api/resources';
	import { auth } from '$lib/stores/auth';
	import { settings } from '$lib/stores/settings';
	import { formatCurrency, cn, poNumber } from '$lib/utils';
	import { Button } from '$lib/components/ui/button';
	import TimeAgo from '$lib/components/ui/time-ago.svelte';
	import EmptyState from '$lib/components/ui/empty-state.svelte';
	import Select from '$lib/components/ui/select/select.svelte';
	import { DataGrid, type DataGridColumn, type DataGridSort } from '$lib/components/ui/data-grid';
	import {
		ShoppingCart,
		Plus,
		CheckCircle2,
		Send,
		PackageCheck,
		XCircle,
		Eye,
		Loader2
	} from 'lucide-svelte';
	import { toast } from 'svelte-sonner';
	import type { PurchaseOrder, Supplier } from '$lib/types';
	import ReceivePOModal from './ReceivePOModal.svelte';
	import CreatePOModal from './CreatePOModal.svelte';
	import SendPOModal from './SendPOModal.svelte';

	let purchaseOrders = $state<PurchaseOrder[]>([]);
	let suppliers = $state<Supplier[]>([]);
	let loading = $state(true);
	let total = $state(0);
	let createOpen = $state(false);
	// Deep link from an alert or forecast: /purchase-orders?new=1&productId=..&qty=..&supplierId=..
	let poPrefill = $state<{ productId: number; qty?: number; supplierId?: number } | null>(null);
	$effect(() => {
		const q = $pageUrl.url.searchParams;
		const pid = Number(q.get('productId'));
		if (q.get('new') === '1' && pid > 0 && auth.hasPermission('replenishment.write')) {
			poPrefill = { productId: pid, qty: Number(q.get('qty')) || undefined, supplierId: Number(q.get('supplierId')) || undefined };
			createOpen = true;
			const url = new URL($pageUrl.url);
			['new', 'productId', 'qty', 'supplierId', 'alert'].forEach((k) => url.searchParams.delete(k));
			goto(url, { replaceState: true, noScroll: true, keepFocus: true });
		}
	});
	let page = $state(1);
	let limit = $state(20);
	let statusFilter = $state('');
	let supplierFilter = $state('');
	let searchQuery = $state('');
	let columnFilters = $state<Record<string, string>>({});
	let sortState = $state<DataGridSort>({ key: 'orderDate', direction: 'descending' });
	let actionLoading = $state<number | null>(null);
	let receiveOpen = $state(false);
	let receiveTarget = $state<PurchaseOrder | null>(null);
	let sendOpen = $state(false);
	let sendTarget = $state<PurchaseOrder | null>(null);

	const statusOptions = [
		{ value: '', label: 'All Statuses' },
		{ value: 'DRAFT', label: 'Draft' },
		{ value: 'APPROVED', label: 'Approved' },
		{ value: 'SENT', label: 'Sent' },
		{ value: 'PARTIALLY_RECEIVED', label: 'Partially Received' },
		{ value: 'RECEIVED', label: 'Received' },
		{ value: 'CANCELLED', label: 'Cancelled' }
	];

	const supplierOptions = $derived([
		{ value: '', label: 'All Suppliers' },
		...suppliers.map((s) => ({ value: s.Name, label: s.Name }))
	]);

	function money(v: number): string {
		void $settings.currency_code;
		void $settings.locale;
		return formatCurrency(v);
	}

	function getPoTotal(po: PurchaseOrder): number {
		if (po.TotalAmount) return po.TotalAmount;
		if (!po.PurchaseOrderItems) return 0;
		return po.PurchaseOrderItems.reduce(
			(sum, item) => sum + item.UnitPrice * item.OrderedQuantity,
			0
		);
	}

	const columns: DataGridColumn<PurchaseOrder>[] = [
		{
			key: 'poNumber',
			label: 'PO #',
			type: 'text',
			hideable: false,
			accessor: (po) => po.PONumber || poNumber(po.ID),
			filterPlaceholder: 'PO-…'
		},
		{
			key: 'supplier',
			label: 'Supplier',
			type: 'text',
			sortable: false,
			accessor: (po) => (po as any).Supplier?.Name || `Supplier #${po.SupplierID}`
		},
		{
			key: 'status',
			label: 'Status',
			type: 'text',
			filterType: 'select',
			filterOptions: statusOptions.filter((o) => o.value),
			accessor: (po) => po.Status
		},
		{
			key: 'total',
			label: 'Total',
			type: 'currency',
			filterType: 'number',
			accessor: (po) => getPoTotal(po),
			filterPlaceholder: '>5000'
		},
		{
			key: 'orderDate',
			label: 'Created',
			type: 'date',
			filterable: false,
			accessor: (po) => po.OrderDate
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

	$effect(() => {
		if (!auth.hasPermission('replenishment.read') && !auth.hasPermission('inventory.view')) {
			toast.error('Access Denied', {
				description: 'You do not have permission to view purchase orders.'
			});
			goto('/');
		}
	});

	onMount(async () => {
		await loadSuppliers();
		await loadPurchaseOrders();
	});

	async function loadSuppliers() {
		try {
			suppliers = await suppliersApi.list();
		} catch {
			suppliers = [];
		}
	}

	async function loadPurchaseOrders() {
		loading = true;
		try {
			const params: Record<string, unknown> = { page, limit };
			const effectiveStatus = columnFilters.status || statusFilter;
			const effectiveSupplier = columnFilters.supplier?.trim() || supplierFilter;
			if (effectiveStatus) params.status = effectiveStatus;
			if (effectiveSupplier) params.supplier = effectiveSupplier;
			if (searchQuery.trim()) params.q = searchQuery.trim();
			if (columnFilters.poNumber?.trim()) params.poNumber = columnFilters.poNumber.trim();
			if (columnFilters.total?.trim()) params.total = columnFilters.total.trim();
			if (sortState) {
				params.sortBy = sortState.key;
				params.sortDir = sortState.direction === 'ascending' ? 'asc' : 'desc';
			}

			const res = await purchaseOrdersApi.list(params);
			purchaseOrders =
				(res as any).purchaseOrders || res.data || res.items || (Array.isArray(res) ? res : []);
			total = Number(res.total ?? purchaseOrders.length);
		} catch (e: any) {
			console.error(e);
			toast.error('Failed to load purchase orders', {
				description: e?.response?.data?.error || e.message
			});
		} finally {
			loading = false;
		}
	}

	function getStatusColor(status: string) {
		switch (status) {
			case 'APPROVED':
			case 'SENT':
				return 'badge-info';
			case 'PARTIALLY_RECEIVED':
				return 'badge-warning';
			case 'RECEIVED':
				return 'badge-success';
			case 'CANCELLED':
				return 'badge-danger';
			default:
				return 'badge-neutral';
		}
	}

	async function handleApprove(po: PurchaseOrder) {
		actionLoading = po.ID;
		try {
			await purchaseOrdersApi.approve(po.ID);
			toast.success(`${poNumber(po.ID)} approved`);
			await loadPurchaseOrders();
		} catch (e: any) {
			toast.error('Failed to approve', { description: e?.response?.data?.error || e.message });
		} finally {
			actionLoading = null;
		}
	}

	async function openSendModal(po: PurchaseOrder) {
		actionLoading = po.ID;
		try {
			sendTarget = await purchaseOrdersApi.get(po.ID);
			sendOpen = true;
		} catch (e: any) {
			toast.error('Failed to load PO', { description: e?.response?.data?.error || e.message });
		} finally {
			actionLoading = null;
		}
	}

	async function openReceiveModal(po: PurchaseOrder) {
		actionLoading = po.ID;
		try {
			receiveTarget = await purchaseOrdersApi.get(po.ID);
			receiveOpen = true;
		} catch (e) {
			const err = e as { response?: { data?: { error?: string } }; message?: string };
			toast.error('Failed to load PO items', {
				description: err?.response?.data?.error || err?.message || 'Request failed'
			});
		} finally {
			actionLoading = null;
		}
	}

	async function handleCancel(po: PurchaseOrder) {
		if (!confirm(`Cancel ${poNumber(po.ID)}? This cannot be undone.`)) return;
		actionLoading = po.ID;
		try {
			await purchaseOrdersApi.cancel(po.ID);
			toast.success(`${poNumber(po.ID)} cancelled`);
			await loadPurchaseOrders();
		} catch (e: any) {
			toast.error('Failed to cancel', { description: e?.response?.data?.error || e.message });
		} finally {
			actionLoading = null;
		}
	}
</script>

<div class="mx-auto w-full max-w-7xl px-4 py-8 sm:px-6 lg:px-8 lg:py-10">
	<header class="page-header" data-animate="fade-up">
		<div>
			<p class="overline">Procurement · Replenishment</p>
			<h1 class="page-title mt-1">Purchase Orders</h1>
			<p class="page-sub">Manage supplier purchase orders, approvals, and warehouse receiving</p>
		</div>
		<Button class="btn-soothe" onclick={() => (createOpen = true)}>
			<Plus class="h-4 w-4" />
			Create PO
		</Button>
	</header>

	<div class="mt-6" data-animate="fade-up">
		<DataGrid
			caption="Purchase Orders"
			rows={purchaseOrders}
			{columns}
			getRowKey={(po) => po.ID}
			{loading}
			serverSide
			bind:page={page}
			bind:pageSize={limit}
			totalItems={total}
			bind:searchValue={searchQuery}
			searchPlaceholder="Search PO #, supplier, or status…"
			defaultSort={{ key: 'orderDate', direction: 'descending' }}
			exportFilename="purchase-orders"
			itemLabel="purchase orders"
			onPageChange={(p) => {
				page = p;
				void loadPurchaseOrders();
			}}
			onPageSizeChange={(s) => {
				limit = s;
				page = 1;
				void loadPurchaseOrders();
			}}
			onSearchChange={(q) => {
				searchQuery = q;
				page = 1;
				void loadPurchaseOrders();
			}}
			onFilterChange={(f) => {
				columnFilters = f;
				page = 1;
				void loadPurchaseOrders();
			}}
			onSortChange={(s) => {
				sortState = s;
				page = 1;
				void loadPurchaseOrders();
			}}
			onRefresh={() => void loadPurchaseOrders()}
		>
			{#snippet toolbarLeft()}
				<div class="w-40">
					<Select
						bind:value={statusFilter}
						options={statusOptions}
						placeholder="All Statuses"
						style="h-8.5 text-xs"
						onchange={() => {
							page = 1;
							void loadPurchaseOrders();
						}}
					/>
				</div>
				<div class="w-44">
					<Select
						bind:value={supplierFilter}
						options={supplierOptions}
						placeholder="All Suppliers"
						style="h-8.5 text-xs"
						onchange={() => {
							page = 1;
							void loadPurchaseOrders();
						}}
					/>
				</div>
			{/snippet}

			{#snippet cell({ row: po, column })}
				{#if column.key === 'poNumber'}
					<a
						href="/purchase-orders/{po.ID}"
						class="num-mono font-semibold text-foreground hover:text-primary hover:underline"
					>
						{po.PONumber || poNumber(po.ID)}
					</a>
				{:else if column.key === 'supplier'}
					<span class="text-foreground">
						{(po as any).Supplier?.Name || `Supplier #${po.SupplierID}`}
					</span>
				{:else if column.key === 'status'}
					<div class="flex flex-wrap items-center gap-1.5">
						<span class={cn('uppercase', getStatusColor(po.Status))}>
							{po.Status.replace('_', ' ')}
						</span>
						{#if po.SupplierAcknowledgedAt}
							<span
								class="inline-flex items-center gap-1 rounded-full bg-emerald-500/12 px-2 py-0.5 text-[10px] font-semibold text-emerald-700 dark:text-emerald-300"
								title={po.SupplierNote ? `Supplier note: ${po.SupplierNote}` : 'Supplier confirmed this order'}
							>
								Confirmed
							</span>
						{:else if po.SupplierViewedAt}
							<span
								class="inline-flex items-center rounded-full bg-sky-500/12 px-2 py-0.5 text-[10px] font-medium text-sky-700 dark:text-sky-300"
								title="Supplier opened the public PO link"
							>
								Viewed
							</span>
						{/if}
					</div>
				{:else if column.key === 'total'}
					<span class="font-semibold text-foreground">{money(getPoTotal(po))}</span>
				{:else if column.key === 'orderDate'}
					<span class="text-xs whitespace-nowrap text-muted-foreground">
						<TimeAgo date={po.OrderDate} />
					</span>
				{:else if column.key === 'actions'}
					<div class="flex items-center justify-end gap-1 whitespace-nowrap">
						{#if actionLoading === po.ID}
							<Loader2 class="h-4 w-4 animate-spin text-primary" />
						{:else}
							{#if po.Status === 'DRAFT'}
								<Button
									variant="outline"
									size="sm"
									class="h-7 gap-1 px-2 text-xs text-success hover:bg-success/10"
									onclick={() => handleApprove(po)}
								>
									<CheckCircle2 class="h-3.5 w-3.5" />
									Approve
								</Button>
							{/if}
							{#if !['CANCELLED', 'RECEIVED'].includes(po.Status)}
								<Button
									variant="outline"
									size="sm"
									class="h-7 gap-1 px-2 text-xs text-info hover:bg-info/10"
									title="Email supplier or copy public supplier link"
									onclick={() => void openSendModal(po)}
								>
									<Send class="h-3.5 w-3.5" />
									{po.Status === 'SENT' ? 'Share' : 'Send'}
								</Button>
							{/if}
							{#if po.Status === 'APPROVED' || po.Status === 'SENT' || po.Status === 'PARTIALLY_RECEIVED'}
								<Button
									variant="outline"
									size="sm"
									class="h-7 gap-1 px-2 text-xs text-primary hover:bg-primary/10"
									onclick={() => void openReceiveModal(po)}
								>
									<PackageCheck class="h-3.5 w-3.5" />
									Receive
								</Button>
							{/if}
							<Button
								variant="ghost"
								size="sm"
								class="h-8 w-8 p-0 text-muted-foreground hover:text-foreground"
								title="View"
								aria-label="View purchase order"
								onclick={() => goto(`/purchase-orders/${po.ID}`)}
							>
								<Eye class="h-3.5 w-3.5" />
							</Button>
							{#if !['CANCELLED', 'RECEIVED'].includes(po.Status)}
								<Button
									variant="ghost"
									size="sm"
									class="h-8 w-8 p-0 text-muted-foreground hover:text-danger"
									title="Cancel"
									aria-label="Cancel purchase order"
									onclick={() => handleCancel(po)}
								>
									<XCircle class="h-3.5 w-3.5" />
								</Button>
							{/if}
						{/if}
					</div>
				{/if}
			{/snippet}

			{#snippet empty()}
				<EmptyState
					icon={ShoppingCart}
					title="No purchase orders found"
					description="Create a purchase order to replenish your stock, or clear your active filters."
					actionLabel="Create PO"
					onAction={() => (createOpen = true)}
				/>
			{/snippet}
		</DataGrid>
	</div>
</div>

<ReceivePOModal bind:open={receiveOpen} po={receiveTarget} onreceived={() => loadPurchaseOrders()} />
<CreatePOModal bind:open={createOpen} prefill={poPrefill} oncreated={() => { poPrefill = null; loadPurchaseOrders(); }} />
<SendPOModal bind:open={sendOpen} po={sendTarget} onSent={() => loadPurchaseOrders()} />
