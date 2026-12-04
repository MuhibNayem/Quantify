<script lang="ts">
	import * as Dialog from '$lib/components/ui/dialog';
	import { Button } from '$lib/components/ui/button';
	import { settings } from '$lib/stores/settings';
	import { formatCurrency, formatDate } from '$lib/utils';
	import type { OrderPayment } from '$lib/types';
	import { Printer, Receipt } from 'lucide-svelte';

	export type ReceiptOrderItem = {
		ID?: number;
		Product?: { Name?: string; SKU?: string };
		Unit?: { Symbol?: string; Name?: string } | null;
		Quantity: number;
		UnitPrice: number;
		TotalPrice: number;
		TaxRate?: number;
		TaxAmount?: number;
		TaxInclusive?: boolean;
	};

	export type ReceiptOrder = {
		ID?: number;
		OrderNumber: string;
		OrderDate: string;
		Subtotal: number;
		TaxAmount: number;
		DiscountAmount?: number;
		TotalAmount: number;
		PaymentMethod: string;
		Status?: string;
		Customer?: { FirstName?: string; LastName?: string; Username?: string } | null;
		OrderItems?: ReceiptOrderItem[];
		Payments?: OrderPayment[];
	};

	type Props = {
		open: boolean;
		order: ReceiptOrder | null;
		paperWidth?: '58mm' | '80mm';
		onClose?: () => void;
	};

	let {
		open = $bindable(false),
		order,
		paperWidth = $bindable<'58mm' | '80mm'>('80mm'),
		onClose
	}: Props = $props();

	let wasOpen = false;
	$effect(() => {
		if (wasOpen && !open) {
			onClose?.();
		}
		wasOpen = open;
	});

	function handleReceiptKeydown(e: KeyboardEvent) {
		if (!open || !order) return;
		if (e.key === 'p' || e.key === 'P' || e.key === 'Enter') {
			e.preventDefault();
			triggerPrint();
		} else if (e.key === 'Escape') {
			e.preventDefault();
			open = false;
		}
	}

	function paymentLabel(method: string): string {
		switch (method?.toLowerCase()) {
			case 'cash':
				return 'Cash';
			case 'card':
				return 'Card';
			case 'bkash':
				return 'bKash / Mobile';
			case 'bank':
				return 'Bank Transfer';
			case 'credit':
				return 'Credit (Due / Baki)';
			case 'advance':
				return 'Customer Advance';
			case 'split':
				return 'Split Payment';
			default:
				return method || 'Payment';
		}
	}

	function customerDisplay(o: ReceiptOrder): string {
		if (!o.Customer) return 'Walk-in Customer';
		const full = `${o.Customer.FirstName || ''} ${o.Customer.LastName || ''}`.trim();
		return full || o.Customer.Username || 'Customer';
	}

	function triggerPrint() {
		window.print();
	}
</script>

<svelte:window onkeydown={handleReceiptKeydown} />

<Dialog.Root bind:open>
	<Dialog.Content class="max-h-[90vh] overflow-y-auto sm:max-w-[460px]">
		<Dialog.Header class="no-print">
			<Dialog.Title class="flex items-center gap-2">
				<Receipt class="h-4 w-4 text-primary" />
				Thermal Receipt Preview
			</Dialog.Title>
			<Dialog.Description>
				Choose paper roll width (58mm mobile or 80mm counter) and print cleanly.
			</Dialog.Description>
		</Dialog.Header>

		{#if order}
			<div class="no-print flex items-center justify-between gap-2 pb-2">
				<div class="inline-flex rounded-lg border border-border bg-muted/40 p-0.5 text-xs">
					<button
						type="button"
						onclick={() => (paperWidth = '58mm')}
						class="rounded-md px-3 py-1 font-medium transition-colors {paperWidth === '58mm'
							? 'bg-card text-foreground shadow-xs'
							: 'text-muted-foreground hover:text-foreground'}"
					>
						58mm
					</button>
					<button
						type="button"
						onclick={() => (paperWidth = '80mm')}
						class="rounded-md px-3 py-1 font-medium transition-colors {paperWidth === '80mm'
							? 'bg-card text-foreground shadow-xs'
							: 'text-muted-foreground hover:text-foreground'}"
					>
						80mm
					</button>
				</div>
				<Button onclick={triggerPrint} size="sm" class="btn-soothe h-8 gap-1.5 text-xs">
					<Printer class="h-3.5 w-3.5" />
					Print Receipt
					<kbd class="rounded bg-primary-foreground/20 px-1 py-0 text-[9px] font-mono">P</kbd>
				</Button>
			</div>

			<div class="flex justify-center rounded-xl border border-border/80 bg-muted/30 p-3">
				<div
					id="thermal-receipt-sheet"
					data-width={paperWidth}
					class="thermal-receipt-printable rounded border border-border/60 bg-white p-4 font-mono text-[11px] leading-relaxed text-black shadow-sm"
					style="width: {paperWidth === '58mm' ? '230px' : '310px'};"
				>
					<div class="border-b border-dashed border-neutral-400 pb-2 text-center">
						<div class="text-sm font-bold tracking-tight uppercase">
							{$settings.business_name || 'Quantify Store'}
						</div>
						<div class="mt-0.5 text-[10px] text-neutral-600">Official Sales Receipt</div>
					</div>

					<div class="mt-2 space-y-0.5 border-b border-dashed border-neutral-400 pb-2 text-[10px]">
						<div class="flex justify-between">
							<span>Invoice:</span>
							<span class="font-semibold">{order.OrderNumber}</span>
						</div>
						<div class="flex justify-between">
							<span>Date:</span>
							<span>{formatDate(order.OrderDate)}</span>
						</div>
						<div class="flex justify-between">
							<span>Customer:</span>
							<span>{customerDisplay(order)}</span>
						</div>
					</div>

					<div class="mt-2 space-y-1.5 border-b border-dashed border-neutral-400 pb-2">
						{#each order.OrderItems ?? [] as item, i (item.ID ?? i)}
							<div>
								<div class="flex justify-between gap-2 font-medium">
									<span class="truncate">{item.Product?.Name || 'Item'}</span>
									<span>{formatCurrency(item.TotalPrice)}</span>
								</div>
								<div class="flex justify-between text-[10px] text-neutral-600">
									<span>
										{item.Quantity}
										{item.Unit?.Symbol || 'pc'} × {formatCurrency(item.UnitPrice)}
									</span>
									{#if item.TaxRate && item.TaxRate > 0}
										<span>VAT {item.TaxRate}% {item.TaxInclusive ? '(incl)' : '(excl)'}</span>
									{:else}
										<span>0% tax</span>
									{/if}
								</div>
							</div>
						{/each}
					</div>

					<div class="mt-2 space-y-0.5 border-b border-dashed border-neutral-400 pb-2 text-[11px]">
						<div class="flex justify-between">
							<span>Subtotal (Net)</span>
							<span>{formatCurrency(order.Subtotal)}</span>
						</div>
						{#if (order.DiscountAmount || 0) > 0}
							<div class="flex justify-between">
								<span>Discounts</span>
								<span>-{formatCurrency(order.DiscountAmount || 0)}</span>
							</div>
						{/if}
						<div class="flex justify-between">
							<span>Tax / VAT</span>
							<span>{formatCurrency(order.TaxAmount)}</span>
						</div>
						<div class="mt-1 flex justify-between border-t border-neutral-300 pt-1 text-xs font-bold">
							<span>TOTAL</span>
							<span>{formatCurrency(order.TotalAmount)}</span>
						</div>
					</div>

					<div class="mt-2 space-y-0.5 border-b border-dashed border-neutral-400 pb-2 text-[10px]">
						<div class="font-semibold uppercase">Payment Breakdown</div>
						{#if order.Payments && order.Payments.length > 0}
							{#each order.Payments as leg, i (leg.ID ?? i)}
								<div class="flex justify-between">
									<span>
										{paymentLabel(leg.Method)}{leg.Reference ? ` (${leg.Reference})` : ''}
									</span>
									<span>{formatCurrency(Number(leg.Amount))}</span>
								</div>
							{/each}
						{:else}
							<div class="flex justify-between">
								<span>{paymentLabel(order.PaymentMethod)}</span>
								<span>{formatCurrency(order.TotalAmount)}</span>
							</div>
						{/if}
					</div>

					<div class="mt-2 text-center text-[10px] text-neutral-600">
						<div>Status: {order.Status || 'COMPLETED'}</div>
						<div class="mt-1 font-medium text-black">Thank you for shopping with us!</div>
					</div>
				</div>
			</div>
		{/if}

		<Dialog.Footer class="no-print">
			<Button variant="outline" onclick={() => (open = false)}>
				Close <kbd class="ml-1.5 rounded bg-muted px-1 py-0 text-[9px] font-mono">Esc</kbd>
			</Button>
		</Dialog.Footer>
	</Dialog.Content>
</Dialog.Root>

<style>
	@media print {
		:global(body *) {
			visibility: hidden !important;
		}
		:global(#thermal-receipt-sheet),
		:global(#thermal-receipt-sheet *) {
			visibility: visible !important;
		}
		:global(#thermal-receipt-sheet) {
			position: fixed !important;
			left: 0 !important;
			top: 0 !important;
			box-shadow: none !important;
			border: none !important;
			margin: 0 !important;
			padding: 4mm !important;
			width: 100% !important;
			max-width: 80mm !important;
		}
	}
</style>
