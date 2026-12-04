<script lang="ts">
	import { onMount } from 'svelte';
	import { ordersApi } from '$lib/api/orders';
	import { returnsApi } from '$lib/api/returns';
	import { settings } from '$lib/stores/settings';
	import { formatCurrency, orderNumber } from '$lib/utils';
	import { Button } from '$lib/components/ui/button';
	import { Input } from '$lib/components/ui/input';
	import { Label } from '$lib/components/ui/label';
	import { Checkbox } from '$lib/components/ui/checkbox';
	import { Select } from '$lib/components/ui/select';
	import FormDrawer from '$lib/components/ui/form-drawer.svelte';
	import { toast } from 'svelte-sonner';
	import { Loader2, Search, Undo2 } from 'lucide-svelte';

	type Props = {
		open: boolean;
		initialOrder?: any | null;
		onsubmitted?: () => void | Promise<void>;
	};

	let { open = $bindable(false), initialOrder = null, onsubmitted }: Props = $props();

	let availableOrders = $state<any[]>([]);
	let orderSearch = $state('');
	let selectedOrder = $state<any | null>(null);
	let loadingOrders = $state(false);

	let selectedItems = $state<Record<number, boolean>>({});
	let quantities = $state<Record<number, number>>({});
	let reasons = $state<Record<number, string>>({});
	let conditions = $state<Record<number, string>>({});
	let isSubmitting = $state(false);

	const reasonOptions = [
		{ value: 'DAMAGED', label: 'Damaged / Defective' },
		{ value: 'WRONG_ITEM', label: 'Wrong Item Sold' },
		{ value: 'DONT_WANT', label: 'Customer Changed Mind' },
		{ value: 'SIZE_ISSUE', label: 'Wrong Size / Specification' }
	];

	const conditionOptions = [
		{ value: 'GOOD', label: 'Resellable (Restock to inventory)' },
		{ value: 'DAMAGED', label: 'Damaged / Unsellable (Write off)' }
	];

	function money(v: number): string {
		void $settings.currency_code;
		void $settings.locale;
		return formatCurrency(Number.isFinite(v) ? v : 0);
	}

	function customerName(ord: any): string {
		if (!ord?.Customer) return 'Walk-in Customer';
		const full = `${ord.Customer.FirstName || ''} ${ord.Customer.LastName || ''}`.trim();
		return full || ord.Customer.Username || 'Customer';
	}

	const orderItems = $derived.by(() => {
		if (!selectedOrder) return [] as any[];
		return (selectedOrder.OrderItems || selectedOrder.Items || []).map((it: any) => {
			const returned = Number(it.ReturnedQty || 0);
			const remaining = Math.max(0, Number(it.Quantity || 0) - returned);
			return { ...it, remainingQty: remaining };
		});
	});

	const filteredOrders = $derived.by(() => {
		const q = orderSearch.trim().toLowerCase();
		return availableOrders.filter((o) => {
			if (o.Status !== 'COMPLETED') return false;
			if (!q) return true;
			return (
				orderNumber(o).toLowerCase().includes(q) ||
				customerName(o).toLowerCase().includes(q)
			);
		});
	});

	const estimatedRefund = $derived.by(() => {
		return orderItems.reduce((sum: number, item: any) => {
			if (!selectedItems[item.ID]) return sum;
			const qty = Number(quantities[item.ID]) || 0;
			return sum + qty * Number(item.UnitPrice || 0);
		}, 0);
	});

	const selectedCount = $derived(
		Object.values(selectedItems).filter(Boolean).length
	);

	function resetSelections() {
		selectedItems = {};
		quantities = {};
		reasons = {};
		conditions = {};
	}

	function pickOrder(ord: any) {
		selectedOrder = ord;
		resetSelections();
	}

	function toggleItem(item: any) {
		const next = !selectedItems[item.ID];
		selectedItems = { ...selectedItems, [item.ID]: next };
		if (next) {
			quantities = { ...quantities, [item.ID]: Math.min(1, item.remainingQty || 1) };
			reasons = { ...reasons, [item.ID]: 'DONT_WANT' };
			conditions = { ...conditions, [item.ID]: 'GOOD' };
		}
	}

	async function loadEligibleOrders() {
		loadingOrders = true;
		try {
			const data = await ordersApi.listOrders();
			availableOrders = data.data || data.items || (data as any).orders || [];
		} catch {
			availableOrders = [];
		} finally {
			loadingOrders = false;
		}
	}

	$effect(() => {
		if (open) {
			if (initialOrder) {
				selectedOrder = initialOrder;
				resetSelections();
			} else {
				selectedOrder = null;
				resetSelections();
				void loadEligibleOrders();
			}
		}
	});

	async function submitReturn(e?: SubmitEvent) {
		e?.preventDefault();
		if (!selectedOrder) {
			toast.error('Select a sales order first');
			return;
		}
		const itemsToReturn = Object.keys(selectedItems)
			.filter((id) => selectedItems[Number(id)])
			.map((id) => {
				const numId = Number(id);
				return {
					order_item_id: numId,
					quantity: Number(quantities[numId]) || 0,
					reason: reasons[numId] || 'DONT_WANT',
					condition: conditions[numId] || 'GOOD'
				};
			})
			.filter((it) => it.quantity > 0);

		if (itemsToReturn.length === 0) {
			toast.error('Select at least one item and enter a valid quantity');
			return;
		}

		isSubmitting = true;
		try {
			await returnsApi.requestReturn(selectedOrder.OrderNumber, itemsToReturn);
			toast.success('Customer return request logged', {
				description: `Return submitted for ${orderNumber(selectedOrder)} — pending review`
			});
			open = false;
			await onsubmitted?.();
		} catch (err) {
			const msg =
				(err as { response?: { data?: { error?: string } } })?.response?.data?.error ||
				'Failed to submit return request';
			toast.error('Return request failed', { description: msg });
		} finally {
			isSubmitting = false;
		}
	}

	onMount(() => {
		if (open && !initialOrder) void loadEligibleOrders();
	});
</script>

<FormDrawer
	bind:open
	size="lg"
	overline="Customer RMA · New Return"
	title={selectedOrder ? `Return for ${orderNumber(selectedOrder)}` : 'Log Customer Return'}
	subtitle="Select the customer's sales order and items being returned. Resellable items restock automatically upon approval."
	icon={Undo2}
>
	<form id="customer-return-form" method="POST" onsubmit={submitReturn} class="space-y-5">
		{#if !selectedOrder}
			<fieldset class="form-section space-y-3">
				<legend class="form-legend">1. Choose Customer Sales Order</legend>
				<div class="relative">
					<Search
						class="pointer-events-none absolute top-1/2 left-3 h-4 w-4 -translate-y-1/2 text-muted-foreground"
					/>
					<Input
						bind:value={orderSearch}
						placeholder="Search completed orders by Order # or customer name…"
						class="h-10 pl-9 text-sm"
					/>
				</div>

				{#if loadingOrders}
					<div class="py-8 text-center text-sm text-muted-foreground">Loading completed orders…</div>
				{:else if filteredOrders.length === 0}
					<div class="rounded-lg border border-dashed border-border/70 py-8 text-center text-sm text-muted-foreground">
						No completed sales orders match your search.
					</div>
				{:else}
					<ul class="max-h-80 space-y-2 overflow-y-auto pr-1">
						{#each filteredOrders.slice(0, 20) as ord (ord.ID)}
							<li>
								<button
									type="button"
									onclick={() => pickOrder(ord)}
									class="flex w-full items-center justify-between gap-3 rounded-xl border border-border/70 bg-card/70 px-4 py-3 text-left transition-colors hover:border-primary/40 hover:bg-muted/40"
								>
									<div class="min-w-0">
										<p class="num-mono text-sm font-semibold text-foreground">
											{orderNumber(ord)}
										</p>
										<p class="mt-0.5 text-xs text-muted-foreground">
											{customerName(ord)} · {(ord.OrderItems || ord.Items || []).length} items ·
											{ord.PaymentMethod || 'cash'}
										</p>
									</div>
									<span class="num-mono text-sm font-semibold text-foreground">
										{money(ord.TotalAmount)}
									</span>
								</button>
							</li>
						{/each}
					</ul>
				{/if}
			</fieldset>
		{:else}
			<!-- Selected Order Summary -->
			<div
				class="flex items-center justify-between gap-3 rounded-xl border border-border/70 bg-muted/30 px-4 py-3"
			>
				<div class="min-w-0">
					<p class="num-mono text-sm font-semibold text-foreground">
						{orderNumber(selectedOrder)}
					</p>
					<p class="mt-0.5 text-xs text-muted-foreground">
						Customer: <strong class="text-foreground">{customerName(selectedOrder)}</strong> · Total
						{money(selectedOrder.TotalAmount)}
					</p>
				</div>
				{#if !initialOrder}
					<Button
						type="button"
						variant="outline"
						size="sm"
						class="h-8 text-xs"
						onclick={() => {
							selectedOrder = null;
							resetSelections();
						}}
					>
						Change Order
					</Button>
				{/if}
			</div>

			<fieldset class="form-section space-y-3">
				<legend class="form-legend">Select Items Returned by Customer</legend>

				{#if orderItems.length === 0}
					<p class="py-4 text-center text-sm text-muted-foreground">
						No line items found on this order.
					</p>
				{:else}
					<div class="space-y-3">
						{#each orderItems as item (item.ID)}
							{@const disabled = item.remainingQty <= 0}
							<div
								class="rounded-xl border border-border/70 bg-card/70 p-4 transition-colors {selectedItems[
									item.ID
								]
									? 'border-primary/45 bg-primary/[0.03]'
									: ''}"
							>
								<div class="flex items-start gap-3">
									<Checkbox
										checked={Boolean(selectedItems[item.ID])}
										{disabled}
										onCheckedChange={() => toggleItem(item)}
									/>
									<div class="min-w-0 flex-1">
										<p class="font-medium text-foreground">
											{item.Product?.Name || `Product #${item.ProductID}`}
										</p>
										<p class="mt-0.5 text-xs text-muted-foreground">
											Purchased <span class="num-mono">{item.Quantity}</span> · Returnable
											<span class="num-mono font-semibold text-foreground">{item.remainingQty}</span>
											· Unit price <span class="num-mono">{money(item.UnitPrice)}</span>
										</p>
									</div>
								</div>

								{#if selectedItems[item.ID]}
									<div class="mt-3.5 ml-7 grid gap-3 border-l border-border/80 pl-4 sm:grid-cols-3">
										<div>
											<Label for="ret-qty-{item.ID}" class="field-label">Return Qty</Label>
											<Input
												id="ret-qty-{item.ID}"
												type="number"
												step="any"
												min="0.0001"
												max={item.remainingQty}
												bind:value={quantities[item.ID]}
												class="num-mono h-9 text-sm"
											/>
										</div>
										<div>
											<Label class="field-label">Condition</Label>
											<Select
												options={conditionOptions}
												bind:value={conditions[item.ID]}
												style="h-9 text-xs"
											/>
										</div>
										<div>
											<Label class="field-label">Reason</Label>
											<Select
												options={reasonOptions}
												bind:value={reasons[item.ID]}
												style="h-9 text-xs"
											/>
										</div>
									</div>
								{/if}
							</div>
						{/each}
					</div>
				{/if}
			</fieldset>

			{#if selectedCount > 0}
				<div
					class="flex items-center justify-between rounded-xl border border-border/70 bg-muted/35 px-4 py-3 text-sm"
				>
					<span class="text-muted-foreground">
						Estimated base refund ({selectedCount} {selectedCount === 1 ? 'line' : 'lines'})
					</span>
					<span class="num-mono font-semibold text-foreground">{money(estimatedRefund)}</span>
				</div>
			{/if}
		{/if}
	</form>

	{#snippet footer()}
		<div class="flex items-center justify-between gap-3">
			<Button type="button" variant="ghost" onclick={() => (open = false)}>Cancel</Button>
			<Button
				type="submit"
				form="customer-return-form"
				disabled={isSubmitting || !selectedOrder || selectedCount === 0}
				class="btn-soothe h-10 gap-2 px-5 text-sm font-semibold"
			>
				{#if isSubmitting}
					<Loader2 class="h-4 w-4 animate-spin" />
				{:else}
					<Undo2 class="h-4 w-4" />
				{/if}
				Submit Return Request
			</Button>
		</div>
	{/snippet}
</FormDrawer>
