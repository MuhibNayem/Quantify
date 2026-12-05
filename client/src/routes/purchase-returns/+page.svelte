<script lang="ts">
	import { onMount } from 'svelte';
	import { goto } from '$app/navigation';
	import { purchaseReturnsApi, purchaseOrdersApi, suppliersApi } from '$lib/api/resources';
	import { auth } from '$lib/stores/auth';
	import { settings } from '$lib/stores/settings';
	import { formatCurrency, cn, returnNumber, poNumber } from '$lib/utils';
	import { Button } from '$lib/components/ui/button';
	import { Input } from '$lib/components/ui/input';
	import TimeAgo from '$lib/components/ui/time-ago.svelte';
	import EmptyState from '$lib/components/ui/empty-state.svelte';
	import Select from '$lib/components/ui/select/select.svelte';
	import FormDrawer from '$lib/components/ui/form-drawer.svelte';
	import { Label } from '$lib/components/ui/label';
	import { DataGrid, type DataGridColumn, type DataGridSort } from '$lib/components/ui/data-grid';
	import {
		Undo2,
		Plus,
		CheckCircle2,
		PackageCheck,
		XCircle,
		Loader2
	} from 'lucide-svelte';
	import { toast } from 'svelte-sonner';
	import type { PurchaseReturn, PurchaseOrder, Supplier } from '$lib/types';

	let returns = $state<PurchaseReturn[]>([]);
	let suppliers = $state<Supplier[]>([]);
	let purchaseOrders = $state<PurchaseOrder[]>([]);
	let loading = $state(true);
	let total = $state(0);
	let page = $state(1);
	let limit = $state(20);
	let statusFilter = $state('');
	let supplierFilter = $state('');
	let searchQuery = $state('');
	let columnFilters = $state<Record<string, string>>({});
	let sortState = $state<DataGridSort>({ key: 'returnDate', direction: 'descending' });
	let actionLoading = $state<number | null>(null);

	let isCreateModalOpen = $state(false);
	let createForm = $state({
		purchaseOrderId: '' as string,
		reason: '',
		items: [] as { productId: number; productName?: string; quantity: number; unitPrice: number }[]
	});
	let creating = $state(false);

	function money(v: number): string {
		void $settings.currency_code;
		void $settings.locale;
		return formatCurrency(v || 0);
	}

	const poOptions = $derived([
		{ value: '', label: 'Select a received PO...' },
		...purchaseOrders.map((po) => ({
			value: String(po.ID),
			label: `${po.PONumber || poNumber(po.ID)} — ${(po as any).Supplier?.Name || `Supplier #${po.SupplierID}`}`
		}))
	]);

	const quickReturnReasons = [
		'Damaged goods',
		'Wrong item received',
		'Expired / near-expiry',
		'Excess quantity'
	];

	const estimatedReturnTotal = $derived(
		createForm.items.reduce(
			(sum, item) => sum + (Number(item.quantity) || 0) * (Number(item.unitPrice) || 0),
			0
		)
	);

	const statusOptions = [
		{ value: '', label: 'All Statuses' },
		{ value: 'PENDING', label: 'Pending' },
		{ value: 'APPROVED', label: 'Approved' },
		{ value: 'COMPLETED', label: 'Completed' },
		{ value: 'CANCELLED', label: 'Cancelled' }
	];

	const supplierOptions = $derived([
		{ value: '', label: 'All Suppliers' },
		...suppliers.map((s) => ({ value: s.Name, label: s.Name }))
	]);

	const columns: DataGridColumn<PurchaseReturn>[] = [
		{
			key: 'returnNumber',
			label: 'Return #',
			type: 'text',
			hideable: false,
			accessor: (ret) => (ret as any).ReturnNumber || returnNumber(ret.ID),
			filterPlaceholder: 'PR-…'
		},
		{
			key: 'poNumber',
			label: 'PO #',
			type: 'text',
			sortable: false,
			filterable: false,
			accessor: (ret) => poNumber(ret.PurchaseOrderID)
		},
		{
			key: 'supplier',
			label: 'Supplier',
			type: 'text',
			sortable: false,
			accessor: (ret) => ret.Supplier?.Name || `Supplier #${ret.SupplierID}`
		},
		{
			key: 'status',
			label: 'Status',
			type: 'text',
			filterType: 'select',
			filterOptions: statusOptions.filter((o) => o.value),
			accessor: (ret) => ret.Status
		},
		{
			key: 'total',
			label: 'Amount',
			type: 'currency',
			filterType: 'number',
			accessor: (ret) => (ret as any).RefundAmount ?? ret.TotalAmount ?? 0,
			filterPlaceholder: '>500'
		},
		{
			key: 'reason',
			label: 'Reason',
			type: 'text',
			sortable: false,
			filterable: false,
			accessor: (ret) => ret.Reason || '—'
		},
		{
			key: 'returnDate',
			label: 'Created',
			type: 'date',
			filterable: false,
			accessor: (ret) => ret.CreatedAt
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
		if (!auth.hasPermission('inventory.view')) {
			toast.error('Access Denied', {
				description: 'You do not have permission to view purchase returns.'
			});
			goto('/');
		}
	});

	onMount(async () => {
		await Promise.all([loadSuppliers(), loadReturns()]);
	});

	async function loadSuppliers() {
		try {
			suppliers = await suppliersApi.list();
		} catch {
			suppliers = [];
		}
	}

	async function loadReturns() {
		loading = true;
		try {
			const params: Record<string, unknown> = { page, limit };
			const effectiveStatus = columnFilters.status || statusFilter;
			const effectiveSupplier = columnFilters.supplier?.trim() || supplierFilter;
			if (effectiveStatus) params.status = effectiveStatus;
			if (effectiveSupplier) params.supplier = effectiveSupplier;
			if (searchQuery.trim()) params.q = searchQuery.trim();
			if (columnFilters.returnNumber?.trim()) params.returnNumber = columnFilters.returnNumber.trim();
			if (columnFilters.total?.trim()) params.total = columnFilters.total.trim();
			if (sortState) {
				params.sortBy = sortState.key;
				params.sortDir = sortState.direction === 'ascending' ? 'asc' : 'desc';
			}

			const res = (await purchaseReturnsApi.list(params)) as any;
			returns = res.returns || res.data || res.items || (Array.isArray(res) ? res : []);
			total = Number(res.total ?? returns.length);
		} catch (e: any) {
			console.error(e);
			toast.error('Failed to load purchase returns', {
				description: e?.response?.data?.error || e.message
			});
		} finally {
			loading = false;
		}
	}

	function getStatusColor(status: string) {
		switch (status) {
			case 'APPROVED':
				return 'badge-info';
			case 'COMPLETED':
				return 'badge-success';
			case 'PENDING':
				return 'badge-warning';
			case 'CANCELLED':
				return 'badge-danger';
			default:
				return 'badge-neutral';
		}
	}

	async function handleApprove(ret: PurchaseReturn) {
		actionLoading = ret.ID;
		try {
			await purchaseReturnsApi.approve(ret.ID);
			toast.success(`${returnNumber(ret.ID)} approved`);
			await loadReturns();
		} catch (e: any) {
			toast.error('Failed to approve', { description: e?.response?.data?.error || e.message });
		} finally {
			actionLoading = null;
		}
	}

	async function handleComplete(ret: PurchaseReturn) {
		actionLoading = ret.ID;
		try {
			await purchaseReturnsApi.complete(ret.ID);
			toast.success(`${returnNumber(ret.ID)} completed`);
			await loadReturns();
		} catch (e: any) {
			toast.error('Failed to complete', { description: e?.response?.data?.error || e.message });
		} finally {
			actionLoading = null;
		}
	}

	async function handleCancel(ret: PurchaseReturn) {
		if (!confirm(`Cancel ${returnNumber(ret.ID)}? This cannot be undone.`)) return;
		actionLoading = ret.ID;
		try {
			await purchaseReturnsApi.cancel(ret.ID);
			toast.success(`${returnNumber(ret.ID)} cancelled`);
			await loadReturns();
		} catch (e: any) {
			toast.error('Failed to cancel', { description: e?.response?.data?.error || e.message });
		} finally {
			actionLoading = null;
		}
	}

	async function openCreateModal() {
		isCreateModalOpen = true;
		createForm = { purchaseOrderId: '', reason: '', items: [] };
		try {
			const res = (await purchaseOrdersApi.list({ limit: 100, status: 'RECEIVED' })) as any;
			purchaseOrders = res.purchaseOrders || res.data || res.items || [];
		} catch {
			purchaseOrders = [];
		}
	}

	function onPoSelect() {
		const po = purchaseOrders.find((p) => String(p.ID) === createForm.purchaseOrderId);
		if (po && po.PurchaseOrderItems) {
			createForm.items = po.PurchaseOrderItems.map((item) => ({
				productId: item.ProductID,
				productName: (item as any).Product?.Name,
				quantity: item.ReceivedQuantity || item.OrderedQuantity,
				unitPrice: item.UnitPrice
			}));
		} else {
			createForm.items = [];
		}
	}

	async function handleCreate(e?: SubmitEvent) {
		e?.preventDefault();
		if (!createForm.purchaseOrderId) {
			toast.error('Please select a purchase order');
			return;
		}
		if (!createForm.reason.trim()) {
			toast.error('Please provide a reason');
			return;
		}
		if (createForm.items.length === 0) {
			toast.error('No items to return');
			return;
		}

		creating = true;
		try {
			await purchaseReturnsApi.create({
				purchaseOrderId: Number(createForm.purchaseOrderId),
				reason: createForm.reason,
				items: createForm.items.map((i) => ({
					productId: i.productId,
					quantity: i.quantity,
					unitPrice: i.unitPrice
				}))
			});
			toast.success('Purchase return created');
			isCreateModalOpen = false;
			await loadReturns();
		} catch (e: any) {
			toast.error('Failed to create return', {
				description: e?.response?.data?.error || e.message
			});
		} finally {
			creating = false;
		}
	}
</script>

<div class="mx-auto w-full max-w-7xl px-4 py-8 sm:px-6 lg:px-8 lg:py-10">
	<header class="page-header" data-animate="fade-up">
		<div>
			<p class="overline">Procurement · Supplier Returns</p>
			<h1 class="page-title mt-1">Purchase Returns</h1>
			<p class="page-sub">
				Stock returned <strong>by your shop to suppliers</strong> for credit. Looking for returns from
				customers? Open
				<a href="/returns" class="font-medium text-primary hover:underline">Customer Returns</a>.
			</p>
		</div>
		<Button class="btn-soothe" onclick={openCreateModal}>
			<Plus class="h-4 w-4" />
			New Return
		</Button>
	</header>

	<div class="mt-6" data-animate="fade-up">
		<DataGrid
			caption="Purchase Returns"
			rows={returns}
			{columns}
			getRowKey={(r) => r.ID}
			{loading}
			serverSide
			bind:page={page}
			bind:pageSize={limit}
			totalItems={total}
			bind:searchValue={searchQuery}
			searchPlaceholder="Search return #, supplier, reason…"
			defaultSort={{ key: 'returnDate', direction: 'descending' }}
			exportFilename="purchase-returns"
			itemLabel="returns"
			onPageChange={(p) => {
				page = p;
				void loadReturns();
			}}
			onPageSizeChange={(s) => {
				limit = s;
				page = 1;
				void loadReturns();
			}}
			onSearchChange={(q) => {
				searchQuery = q;
				page = 1;
				void loadReturns();
			}}
			onFilterChange={(f) => {
				columnFilters = f;
				page = 1;
				void loadReturns();
			}}
			onSortChange={(s) => {
				sortState = s;
				page = 1;
				void loadReturns();
			}}
			onRefresh={() => void loadReturns()}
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
							void loadReturns();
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
							void loadReturns();
						}}
					/>
				</div>
			{/snippet}

			{#snippet cell({ row: ret, column })}
				{#if column.key === 'returnNumber'}
					<span class="num-mono font-semibold text-foreground">
						{(ret as any).ReturnNumber || returnNumber(ret.ID)}
					</span>
				{:else if column.key === 'poNumber'}
					<span class="num-mono text-xs text-muted-foreground">
						{poNumber(ret.PurchaseOrderID)}
					</span>
				{:else if column.key === 'supplier'}
					<span class="text-foreground">
						{ret.Supplier?.Name || `Supplier #${ret.SupplierID}`}
					</span>
				{:else if column.key === 'status'}
					<span class={cn('uppercase', getStatusColor(ret.Status))}>
						{ret.Status}
					</span>
				{:else if column.key === 'total'}
					<span class="font-semibold text-foreground">{money((ret as any).RefundAmount ?? ret.TotalAmount ?? 0)}</span>
				{:else if column.key === 'reason'}
					<span class="block max-w-[12rem] truncate text-sm text-muted-foreground">
						{ret.Reason || '—'}
					</span>
				{:else if column.key === 'returnDate'}
					<span class="text-xs whitespace-nowrap text-muted-foreground">
						<TimeAgo date={ret.CreatedAt} />
					</span>
				{:else if column.key === 'actions'}
					<div class="flex items-center justify-end gap-0.5 whitespace-nowrap">
						{#if actionLoading === ret.ID}
							<Loader2 class="h-4 w-4 animate-spin text-primary" />
						{:else}
							{#if ret.Status === 'PENDING'}
								<Button
									variant="ghost"
									size="sm"
									class="h-8 w-8 p-0 text-muted-foreground hover:text-success"
									title="Approve"
									aria-label="Approve purchase return"
									onclick={() => handleApprove(ret)}
								>
									<CheckCircle2 class="h-3.5 w-3.5" />
								</Button>
							{/if}
							{#if ret.Status === 'APPROVED'}
								<Button
									variant="ghost"
									size="sm"
									class="h-8 w-8 p-0 text-muted-foreground hover:text-info"
									title="Complete"
									aria-label="Complete purchase return"
									onclick={() => handleComplete(ret)}
								>
									<PackageCheck class="h-3.5 w-3.5" />
								</Button>
							{/if}
							{#if ret.Status === 'PENDING' || ret.Status === 'APPROVED'}
								<Button
									variant="ghost"
									size="sm"
									class="h-8 w-8 p-0 text-muted-foreground hover:text-danger"
									title="Cancel"
									aria-label="Cancel purchase return"
									onclick={() => handleCancel(ret)}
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
					icon={Undo2}
					title="No purchase returns found"
					description="Return damaged or unwanted stock to suppliers."
					actionLabel="New Return"
					onAction={openCreateModal}
				/>
			{/snippet}
		</DataGrid>
	</div>
</div>

<FormDrawer
	bind:open={isCreateModalOpen}
	size="lg"
	overline="Procurement · Vendor Return"
	title="Create Purchase Return"
	subtitle="Choose a received purchase order and specify quantities to return to the supplier."
	icon={Undo2}
>
	<form id="create-purchase-return-form" method="POST" onsubmit={handleCreate} class="space-y-5">
		<fieldset class="form-section space-y-4">
			<legend class="form-legend">Return Source & Reason</legend>
			<div>
				<Label class="field-label">
					Purchase Order <span class="text-danger" aria-hidden="true">*</span>
				</Label>
				<Select
					value={createForm.purchaseOrderId}
					options={poOptions}
					placeholder="Select a received PO..."
					style="h-10"
					onchange={(val) => {
						createForm.purchaseOrderId = val;
						onPoSelect();
					}}
				/>
			</div>

			<div>
				<Label for="pr-reason" class="field-label">
					Return Reason <span class="text-danger" aria-hidden="true">*</span>
				</Label>
				<Input
					id="pr-reason"
					required
					bind:value={createForm.reason}
					placeholder="e.g. Damaged goods, wrong items, quality issue..."
					class="glass-input h-10 w-full text-sm"
				/>
				<div class="mt-2 flex flex-wrap gap-1.5">
					{#each quickReturnReasons as preset}
						<button
							type="button"
							class="glass-pill rounded-full px-2.5 py-1 text-[11px] font-medium text-muted-foreground transition hover:border-primary/40 hover:text-primary"
							onclick={() => (createForm.reason = preset)}
						>
							{preset}
						</button>
					{/each}
				</div>
			</div>
		</fieldset>

		{#if createForm.items.length > 0}
			<fieldset class="form-section space-y-3">
				<legend class="form-legend">Items to Return ({createForm.items.length})</legend>
				<div class="overflow-hidden rounded-lg border border-border/70">
					<table class="ledger-table">
						<thead>
							<tr>
								<th>Product</th>
								<th class="text-right">Qty</th>
								<th class="text-right">Unit Price</th>
							</tr>
						</thead>
						<tbody>
							{#each createForm.items as item}
								<tr>
									<td class="text-sm font-medium text-foreground">
										<a
											href="/products/{encodeURIComponent(String(item.productId))}?tab=stock"
											class="hover:text-primary hover:underline"
										>
											{item.productName || `Product #${item.productId}`}
										</a>
									</td>
									<td class="text-right">
										<Input
											type="number"
											min="0"
											step="any"
											bind:value={item.quantity}
											class="glass-input num-mono ml-auto h-8 w-20 rounded-md px-2 text-right text-sm"
										/>
									</td>
									<td class="col-num">
										{money(item.unitPrice)}
									</td>
								</tr>
							{/each}
						</tbody>
					</table>
				</div>
			</fieldset>
		{/if}
	</form>

	{#snippet footer()}
		<div class="flex flex-wrap items-center justify-between gap-3">
			<div>
				<p class="text-[11px] font-medium text-muted-foreground uppercase">Estimated Credit</p>
				<p class="font-display text-lg font-bold text-foreground num-mono">
					{money(estimatedReturnTotal)}
				</p>
			</div>
			<div class="flex items-center gap-2">
				<Button type="button" variant="outline" onclick={() => (isCreateModalOpen = false)}>
					Cancel
				</Button>
				<Button
					type="submit"
					form="create-purchase-return-form"
					disabled={creating}
					class="btn-soothe h-10 px-5"
				>
					{#if creating}
						<Loader2 class="mr-2 h-4 w-4 animate-spin" />
					{/if}
					Create Return
				</Button>
			</div>
		</div>
	{/snippet}
</FormDrawer>
