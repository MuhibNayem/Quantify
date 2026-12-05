<script lang="ts">
	import * as Dialog from '$lib/components/ui/dialog';
	import { Button } from '$lib/components/ui/button';
	import { settings } from '$lib/stores/settings';
	import { formatCurrency, formatDate } from '$lib/utils';
	import type { OrderPayment } from '$lib/types';
	import { FileText, Printer, Receipt, Settings2 } from 'lucide-svelte';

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
		SerialNumbers?: string;
		PriceSource?: string;
		Warranties?: Array<{
			WarrantyNumber: string;
			SerialNumber?: string;
			EndDate: string;
			DurationDays: number;
			Type?: string;
			Provider?: string;
		}>;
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
		Customer?: {
			FirstName?: string;
			LastName?: string;
			Username?: string;
			PhoneNumber?: string;
			Email?: string;
			Address?: string;
		} | null;
		OrderItems?: ReceiptOrderItem[];
		Payments?: OrderPayment[];
	};

	type PrintMode = 'thermal' | 'pdf';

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

	let printMode = $state<PrintMode>('thermal');
	let pdfPaperSize = $state<'A4' | 'Letter'>('A4');
	let thermalSheetEl = $state<HTMLDivElement | null>(null);
	let pdfSheetEl = $state<HTMLDivElement | null>(null);

	const money = $derived.by(() => {
		void $settings.currency_code;
		void $settings.locale;
		return (n: number) => formatCurrency(Number.isFinite(n) ? n : 0);
	});

	// If order.Subtotal is already net of Discounts (Subtotal + Tax == TotalAmount),
	// show Gross Subtotal = Subtotal + Discount so Subtotal − Discounts + Tax = Total Due reconciles cleanly.
	const subtotalDisplay = $derived.by(() => {
		if (!order) return { label: 'Subtotal', amount: 0 };
		const sub = Number(order.Subtotal) || 0;
		const disc = Number(order.DiscountAmount) || 0;
		const tax = Number(order.TaxAmount) || 0;
		const tot = Number(order.TotalAmount) || 0;
		if (disc > 0.005 && Math.abs(sub + tax - tot) < 0.05) {
			return { label: 'Subtotal (Gross)', amount: sub + disc };
		}
		return { label: 'Subtotal', amount: sub };
	});

	const showSku = $derived($settings.print_show_sku !== 'false');
	const showWarranty = $derived($settings.warranty_print_on_receipt !== 'false');
	const warrantyFooter = $derived(($settings.warranty_terms_footer as string | undefined) || '');
	const hasWarranties = $derived(
		(order?.OrderItems ?? []).some((it) => (it.Warranties?.length ?? 0) > 0)
	);
	const warrantyDate = (v: string) =>
		new Date(v).toLocaleDateString(undefined, { day: 'numeric', month: 'short', year: 'numeric' });
	const showTax = $derived($settings.print_show_tax_breakdown !== 'false');
	const storeName = $derived($settings.business_name || 'Quantify Store');
	const storeAddress = $derived(($settings.print_business_address || '').trim());
	const storePhone = $derived(($settings.print_business_phone || '').trim());
	const storeTaxId = $derived(($settings.print_tax_id || '').trim());
	const headerNote = $derived(($settings.print_header_note || '').trim());
	const footerNote = $derived(
		($settings.print_footer_note || '').trim() || 'Thank you for your business!'
	);

	let wasOpen = false;
	$effect(() => {
		if (!wasOpen && open) {
			// Hydrate defaults from store settings each time the print dialog opens.
			printMode = $settings.print_default_format === 'pdf' ? 'pdf' : 'thermal';
			paperWidth = $settings.print_thermal_width === '58mm' ? '58mm' : '80mm';
			pdfPaperSize = $settings.print_pdf_paper_size === 'Letter' ? 'Letter' : 'A4';
		} else if (wasOpen && !open) {
			onClose?.();
		}
		wasOpen = open;
	});

	function handleReceiptKeydown(e: KeyboardEvent) {
		if (!open || !order) return;
		const el = e.target as HTMLElement | null;
		if (el && ['INPUT', 'TEXTAREA', 'SELECT'].includes(el.tagName)) return;

		if (e.key === 'p' || e.key === 'P' || e.key === 'Enter') {
			e.preventDefault();
			triggerPrint();
		} else if (e.key === 't' || e.key === 'T') {
			e.preventDefault();
			printMode = 'thermal';
		} else if (e.key === 'i' || e.key === 'I') {
			e.preventDefault();
			printMode = 'pdf';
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

	function formatQty(v: number): string {
		if (!Number.isFinite(v)) return '0';
		return Number(v.toFixed(4)).toString();
	}

	function escapeHtml(str: string): string {
		return str
			.replaceAll('&', '&amp;')
			.replaceAll('<', '&lt;')
			.replaceAll('>', '&gt;')
			.replaceAll('"', '&quot;');
	}

	/**
	 * Prints strictly the active sheet (Thermal 58mm/80mm OR Normal A4/Letter PDF)
	 * via an isolated hidden iframe with exact @page dimensions and clean PDF filename.
	 */
	function triggerPrint() {
		if (!order) return;
		const sourceEl = printMode === 'pdf' ? pdfSheetEl : thermalSheetEl;
		if (!sourceEl) {
			window.print();
			return;
		}

		const docTitle =
			printMode === 'pdf'
				? `Invoice-${order.OrderNumber}`
				: `Receipt-${order.OrderNumber}`;

		const pageCss =
			printMode === 'thermal'
				? `
					@page { size: ${paperWidth} auto; margin: 2mm; }
					html, body {
						margin: 0;
						padding: 0;
						background: #fff;
						color: #000;
						font-family: ui-monospace, 'SF Mono', Menlo, Consolas, monospace;
						font-size: ${paperWidth === '58mm' ? '10px' : '11px'};
						line-height: 1.45;
					}
					.sheet-root {
						width: ${paperWidth === '58mm' ? '54mm' : '74mm'};
						margin: 0 auto;
						padding: 0;
						border: none !important;
						box-shadow: none !important;
					}
				`
				: `
					@page { size: ${pdfPaperSize === 'Letter' ? 'letter portrait' : 'A4 portrait'}; margin: 12mm; }
					html, body {
						margin: 0;
						padding: 0;
						background: #fff;
						color: #0f172a;
						font-family: -apple-system, BlinkMacSystemFont, 'SF Pro Text', 'Segoe UI', Roboto, sans-serif;
						font-size: 12px;
						line-height: 1.5;
						-webkit-print-color-adjust: exact;
						print-color-adjust: exact;
					}
					.sheet-root {
						width: 100%;
						max-width: none !important;
						margin: 0;
						padding: 0 !important;
						border: none !important;
						box-shadow: none !important;
					}
				`;

		const sharedUtilityCss = `
			* { box-sizing: border-box; }
			.flex { display: flex; }
			.grid { display: grid; }
			.grid-cols-2 { grid-template-columns: repeat(2, minmax(0, 1fr)); }
			.items-start { align-items: flex-start; }
			.items-center { align-items: center; }
			.justify-between { justify-content: space-between; }
			.justify-end { justify-content: flex-end; }
			.gap-2 { gap: 8px; }
			.gap-4 { gap: 16px; }
			.gap-6 { gap: 24px; }
			.text-center { text-align: center; }
			.text-right { text-align: right; }
			.text-left { text-align: left; }
			.uppercase { text-transform: uppercase; }
			.tracking-tight { letter-spacing: -0.02em; }
			.tracking-wider { letter-spacing: 0.08em; }
			.font-bold { font-weight: 700; }
			.font-semibold { font-weight: 600; }
			.font-medium { font-weight: 500; }
			.font-mono, .num-mono { font-family: ui-monospace, 'SF Mono', Menlo, Consolas, monospace; font-variant-numeric: tabular-nums; }
			.truncate { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
			.w-full { width: 100%; }
			.w-64 { width: 256px; }
			.mt-0\\.5 { margin-top: 2px; }
			.mt-1 { margin-top: 4px; }
			.mt-2 { margin-top: 8px; }
			.mt-4 { margin-top: 16px; }
			.mt-6 { margin-top: 24px; }
			.mt-8 { margin-top: 32px; }
			.pt-1 { padding-top: 4px; }
			.pt-2 { padding-top: 8px; }
			.pt-3 { padding-top: 12px; }
			.pt-4 { padding-top: 16px; }
			.pb-2 { padding-bottom: 8px; }
			.pb-4 { padding-bottom: 16px; }
			.px-2 { padding-left: 8px; padding-right: 8px; }
			.px-3 { padding-left: 12px; padding-right: 12px; }
			.py-1 { padding-top: 4px; padding-bottom: 4px; }
			.py-2 { padding-top: 8px; padding-bottom: 8px; }
			.p-3 { padding: 12px; }
			.space-y-0\\.5 > * + * { margin-top: 2px; }
			.space-y-1 > * + * { margin-top: 4px; }
			.space-y-1\\.5 > * + * { margin-top: 6px; }
			.border-t { border-top: 1px solid #cbd5e1; }
			.border-b { border-bottom: 1px solid #cbd5e1; }
			.border { border: 1px solid #e2e8f0; }
			.border-dashed { border-style: dashed; }
			.border-neutral-400 { border-color: #94a3b8; }
			.border-neutral-300 { border-color: #cbd5e1; }
			.border-slate-200 { border-color: #e2e8f0; }
			.border-slate-300 { border-color: #cbd5e1; }
			.rounded { border-radius: 6px; }
			.rounded-lg { border-radius: 8px; }
			.rounded-full { border-radius: 9999px; }
			.bg-slate-50 { background: #f8fafc; }
			.bg-slate-900 { background: #0f172a; color: #fff; }
			.bg-emerald-50 { background: #ecfdf5; }
			.text-emerald-700 { color: #047857; }
			.bg-amber-50 { background: #fffbeb; }
			.text-amber-700 { color: #b45309; }
			.text-neutral-600, .text-slate-500 { color: #64748b; }
			.text-slate-600 { color: #475569; }
			.text-slate-900, .text-black { color: #0f172a; }
			.text-white { color: #ffffff; }
			.text-\\[9px\\] { font-size: 9px; }
			.text-\\[10px\\] { font-size: 10px; }
			.text-\\[11px\\] { font-size: 11px; }
			.text-xs { font-size: 12px; }
			.text-sm { font-size: 13px; }
			.text-base { font-size: 15px; }
			.text-lg { font-size: 17px; }
			.text-xl { font-size: 20px; }
			.text-2xl { font-size: 22px; }
			table { width: 100%; border-collapse: collapse; }
			thead th { background: #f8fafc; color: #475569; font-size: 10px; font-weight: 600; text-transform: uppercase; letter-spacing: 0.06em; padding: 8px 10px; border-bottom: 1px solid #cbd5e1; }
			tbody td { padding: 8px 10px; border-bottom: 1px solid #e2e8f0; vertical-align: top; }
			.sig-line { border-top: 1px solid #94a3b8; padding-top: 4px; margin-top: 32px; font-size: 10px; color: #64748b; text-align: center; }
		`;

		const iframe = document.createElement('iframe');
		iframe.style.position = 'fixed';
		iframe.style.right = '0';
		iframe.style.bottom = '0';
		iframe.style.width = '0';
		iframe.style.height = '0';
		iframe.style.border = '0';
		document.body.appendChild(iframe);

		const win = iframe.contentWindow;
		if (!win) {
			iframe.remove();
			window.print();
			return;
		}

		win.document.open();
		win.document.write(`<!doctype html>
<html>
<head>
	<meta charset="utf-8" />
	<title>${escapeHtml(docTitle)}</title>
	<style>${sharedUtilityCss}\n${pageCss}</style>
</head>
<body>
	<div class="sheet-root">${sourceEl.innerHTML}</div>
</body>
</html>`);
		win.document.close();

		const cleanup = () => {
			setTimeout(() => iframe.remove(), 500);
		};
		win.onafterprint = cleanup;
		setTimeout(() => {
			win.focus();
			win.print();
			setTimeout(() => iframe.remove(), 60_000);
		}, 120);
	}
</script>

<svelte:window onkeydown={handleReceiptKeydown} />

<Dialog.Root bind:open>
	<Dialog.Content
		class="max-h-[92vh] overflow-y-auto transition-[max-width] duration-200 {printMode === 'pdf'
			? 'sm:max-w-[820px]'
			: 'sm:max-w-[500px]'}"
	>
		<Dialog.Header class="no-print">
			<Dialog.Title class="flex items-center gap-2">
				{#if printMode === 'pdf'}
					<FileText class="h-4 w-4 text-primary" />
					Invoice Print & PDF Preview
				{:else}
					<Receipt class="h-4 w-4 text-primary" />
					Thermal Receipt Preview
				{/if}
			</Dialog.Title>
			<Dialog.Description>
				Switch between Thermal roll receipts (58mm / 80mm) and standard A4 / Letter PDF invoices.
			</Dialog.Description>
		</Dialog.Header>

		{#if order}
			<!-- Format & Paper Toolbar -->
			<div class="no-print flex flex-wrap items-center justify-between gap-2 pb-2">
				<div class="flex flex-wrap items-center gap-2">
					<!-- Mode Switcher: Thermal vs Normal PDF -->
					<div class="inline-flex rounded-lg border border-border bg-muted/40 p-0.5 text-xs">
						<button
							type="button"
							onclick={() => (printMode = 'thermal')}
							class="inline-flex items-center gap-1.5 rounded-md px-2.5 py-1 font-medium transition-colors {printMode === 'thermal'
								? 'bg-card text-foreground shadow-xs'
								: 'text-muted-foreground hover:text-foreground'}"
						>
							<Receipt class="h-3.5 w-3.5" />
							Thermal
							<kbd class="hidden rounded bg-muted px-1 font-mono text-[9px] text-muted-foreground sm:inline">T</kbd>
						</button>
						<button
							type="button"
							onclick={() => (printMode = 'pdf')}
							class="inline-flex items-center gap-1.5 rounded-md px-2.5 py-1 font-medium transition-colors {printMode === 'pdf'
								? 'bg-card text-foreground shadow-xs'
								: 'text-muted-foreground hover:text-foreground'}"
						>
							<FileText class="h-3.5 w-3.5" />
							Normal / PDF
							<kbd class="hidden rounded bg-muted px-1 font-mono text-[9px] text-muted-foreground sm:inline">I</kbd>
						</button>
					</div>

					<!-- Paper Size Switcher -->
					<div class="inline-flex rounded-lg border border-border bg-muted/40 p-0.5 text-xs">
						{#if printMode === 'thermal'}
							<button
								type="button"
								onclick={() => (paperWidth = '58mm')}
								class="rounded-md px-2.5 py-1 font-medium transition-colors {paperWidth === '58mm'
									? 'bg-card text-foreground shadow-xs'
									: 'text-muted-foreground hover:text-foreground'}"
							>
								58mm
							</button>
							<button
								type="button"
								onclick={() => (paperWidth = '80mm')}
								class="rounded-md px-2.5 py-1 font-medium transition-colors {paperWidth === '80mm'
									? 'bg-card text-foreground shadow-xs'
									: 'text-muted-foreground hover:text-foreground'}"
							>
								80mm
							</button>
						{:else}
							<button
								type="button"
								onclick={() => (pdfPaperSize = 'A4')}
								class="rounded-md px-2.5 py-1 font-medium transition-colors {pdfPaperSize === 'A4'
									? 'bg-card text-foreground shadow-xs'
									: 'text-muted-foreground hover:text-foreground'}"
							>
								A4
							</button>
							<button
								type="button"
								onclick={() => (pdfPaperSize = 'Letter')}
								class="rounded-md px-2.5 py-1 font-medium transition-colors {pdfPaperSize === 'Letter'
									? 'bg-card text-foreground shadow-xs'
									: 'text-muted-foreground hover:text-foreground'}"
							>
								Letter
							</button>
						{/if}
					</div>
				</div>

				<div class="flex items-center gap-1.5">
					<a
						href="/settings?view=sales"
						onclick={() => (open = false)}
						title="Configure default printing preferences"
						aria-label="Printing settings"
						class="inline-flex h-8 w-8 items-center justify-center rounded-lg border border-border/80 bg-card text-muted-foreground transition hover:bg-muted hover:text-foreground"
					>
						<Settings2 class="h-3.5 w-3.5" />
					</a>
					<Button onclick={triggerPrint} size="sm" class="btn-soothe h-8 gap-1.5 text-xs">
						<Printer class="h-3.5 w-3.5" />
						{printMode === 'pdf' ? 'Print / Save PDF' : 'Print Receipt'}
						<kbd class="rounded bg-primary-foreground/20 px-1 py-0 text-[9px] font-mono">P</kbd>
					</Button>
				</div>
			</div>

			<!-- Preview Surface -->
			<div class="flex justify-center overflow-x-auto rounded-xl border border-border/80 bg-muted/30 p-3 sm:p-4">
				{#if printMode === 'thermal'}
					<!-- ── THERMAL RECEIPT TEMPLATE (58mm / 80mm) ── -->
					<div
						bind:this={thermalSheetEl}
						id="thermal-receipt-sheet"
						data-width={paperWidth}
						class="rounded border border-border/60 bg-white p-4 font-mono text-[11px] leading-relaxed text-black shadow-sm"
						style="width: {paperWidth === '58mm' ? '230px' : '310px'};"
					>
						<div class="border-b border-dashed border-neutral-400 pb-2 text-center">
							<div class="text-sm font-bold tracking-tight uppercase">{storeName}</div>
							{#if headerNote}
								<div class="mt-0.5 text-[10px] text-neutral-600">{headerNote}</div>
							{/if}
							{#if storeAddress}
								<div class="mt-0.5 text-[10px] text-neutral-600">{storeAddress}</div>
							{/if}
							{#if storePhone || storeTaxId}
								<div class="mt-0.5 text-[10px] text-neutral-600">
									{[storePhone, storeTaxId ? `Tax ID: ${storeTaxId}` : ''].filter(Boolean).join(' · ')}
								</div>
							{/if}
							<div class="mt-1 text-[10px] font-semibold uppercase">Official Sales Receipt</div>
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
											{formatQty(item.Quantity)} {item.Unit?.Symbol || 'pc'} × {formatCurrency(item.UnitPrice)}
											{#if showSku && item.Product?.SKU} · {item.Product.SKU}{/if}
										</span>
										{#if showTax}
											{#if item.TaxRate && item.TaxRate > 0}
												<span>VAT {item.TaxRate}% {item.TaxInclusive ? '(incl)' : '(excl)'}</span>
											{:else}
												<span>0% tax</span>
											{/if}
										{/if}
									</div>
									{#if item.SerialNumbers}
										<div class="text-[10px] text-neutral-700">S/N: {item.SerialNumbers.split(',').join(', ')}</div>
									{/if}
									{#if showWarranty && item.Warranties && item.Warranties.length > 0}
										<div class="text-[10px] text-neutral-700">
											Warranty until {warrantyDate(item.Warranties[0].EndDate)} · {item.Warranties
												.map((w) => w.WarrantyNumber)
												.join(', ')}
										</div>
									{/if}
								</div>
							{/each}
						</div>

						<div class="mt-2 space-y-0.5 border-b border-dashed border-neutral-400 pb-2 text-[11px]">
							<div class="flex justify-between">
								<span>{subtotalDisplay.label}</span>
								<span>{money(subtotalDisplay.amount)}</span>
							</div>
							{#if (order.DiscountAmount || 0) > 0}
								<div class="flex justify-between">
									<span>Discounts</span>
									<span>-{money(order.DiscountAmount || 0)}</span>
								</div>
							{/if}
							{#if showTax || (order.TaxAmount || 0) > 0}
								<div class="flex justify-between">
									<span>Tax / VAT</span>
									<span>{money(order.TaxAmount)}</span>
								</div>
							{/if}
							<div class="mt-1 flex justify-between border-t border-neutral-300 pt-1 text-xs font-bold">
								<span>TOTAL</span>
								<span>{money(order.TotalAmount)}</span>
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
							{#if showWarranty && hasWarranties && warrantyFooter}
								<div class="mt-1 whitespace-pre-line text-[10px] text-neutral-700">{warrantyFooter}</div>
							{/if}
							<div class="mt-1 font-medium text-black">{footerNote}</div>
						</div>
					</div>
				{:else}
					<!-- ── NORMAL A4 / LETTER PDF INVOICE TEMPLATE ── -->
					<div
						bind:this={pdfSheetEl}
						id="pdf-invoice-sheet"
						data-paper={pdfPaperSize}
						class="w-full max-w-[720px] rounded-lg border border-slate-200 bg-white p-6 text-xs text-slate-900 shadow-sm sm:p-8"
					>
						<!-- Invoice Header -->
						<div class="flex items-start justify-between gap-6 border-b border-slate-200 pb-4">
							<div>
								<div class="text-xl font-bold tracking-tight text-slate-900">{storeName}</div>
								{#if headerNote}
									<div class="mt-0.5 text-xs text-slate-600">{headerNote}</div>
								{/if}
								{#if storeAddress}
									<div class="mt-1 text-xs text-slate-500">{storeAddress}</div>
								{/if}
								{#if storePhone || storeTaxId}
									<div class="mt-0.5 text-xs text-slate-500">
										{[storePhone, storeTaxId ? `Tax / BIN: ${storeTaxId}` : ''].filter(Boolean).join('  ·  ')}
									</div>
								{/if}
							</div>

							<div class="text-right">
								<div class="text-2xl font-bold tracking-tight text-slate-900 uppercase">Invoice</div>
								<div class="num-mono mt-1 text-xs font-semibold text-slate-900">{order.OrderNumber}</div>
								<div class="mt-0.5 text-[11px] text-slate-500">{formatDate(order.OrderDate)}</div>
								<div class="mt-1.5">
									<span
										class="rounded-full px-2.5 py-0.5 text-[10px] font-semibold uppercase {(order.Status || 'COMPLETED') === 'COMPLETED'
											? 'bg-emerald-50 text-emerald-700'
											: 'bg-amber-50 text-amber-700'}"
									>
										{order.Status || 'COMPLETED'}
									</span>
								</div>
							</div>
						</div>

						<!-- Bill To & Payment Summary -->
						<div class="mt-4 grid grid-cols-2 gap-4">
							<div class="rounded-lg border border-slate-200 bg-slate-50 p-3">
								<div class="text-[10px] font-semibold tracking-wider text-slate-500 uppercase">Bill To</div>
								<div class="mt-1 text-sm font-semibold text-slate-900">{customerDisplay(order)}</div>
								{#if order.Customer?.PhoneNumber}
									<div class="num-mono mt-0.5 text-[11px] text-slate-600">{order.Customer.PhoneNumber}</div>
								{/if}
								{#if order.Customer?.Email}
									<div class="mt-0.5 text-[11px] text-slate-600">{order.Customer.Email}</div>
								{/if}
								{#if order.Customer?.Address}
									<div class="mt-0.5 text-[11px] text-slate-600">{order.Customer.Address}</div>
								{/if}
							</div>

							<div class="rounded-lg border border-slate-200 bg-slate-50 p-3">
								<div class="text-[10px] font-semibold tracking-wider text-slate-500 uppercase">Payment Summary</div>
								<div class="mt-1.5 space-y-1 text-[11px]">
									{#if order.Payments && order.Payments.length > 0}
										{#each order.Payments as leg, i (leg.ID ?? i)}
											<div class="flex justify-between gap-2">
												<span class="text-slate-600">
													{paymentLabel(leg.Method)}{leg.Reference ? ` (${leg.Reference})` : ''}
												</span>
												<span class="num-mono font-semibold text-slate-900">
													{formatCurrency(Number(leg.Amount))}
												</span>
											</div>
										{/each}
									{:else}
										<div class="flex justify-between gap-2">
											<span class="text-slate-600">{paymentLabel(order.PaymentMethod)}</span>
											<span class="num-mono font-semibold text-slate-900">
												{formatCurrency(order.TotalAmount)}
											</span>
										</div>
									{/if}
								</div>
							</div>
						</div>

						<!-- Line Items Table -->
						<div class="mt-6 overflow-x-auto">
							<table class="w-full border-collapse text-xs">
								<thead>
									<tr class="border-b-2 border-slate-200 bg-slate-50/80 text-[10px] font-semibold tracking-wider text-slate-600 uppercase">
										<th class="px-2.5 py-2 text-left" style="width: 34px;">#</th>
										<th class="px-2.5 py-2 text-left">Item</th>
										<th class="px-2.5 py-2 text-right whitespace-nowrap">Qty</th>
										<th class="px-2.5 py-2 text-right whitespace-nowrap">Unit Price</th>
										{#if showTax}
											<th class="px-2.5 py-2 text-right whitespace-nowrap">Tax</th>
										{/if}
										<th class="px-2.5 py-2 text-right whitespace-nowrap">Amount</th>
									</tr>
								</thead>
								<tbody class="divide-y divide-slate-100">
									{#each order.OrderItems ?? [] as item, i (item.ID ?? i)}
										<tr>
											<td class="num-mono px-2.5 py-2.5 align-top text-slate-500">{i + 1}</td>
											<td class="px-2.5 py-2.5 align-top">
												<div class="font-medium text-slate-900">{item.Product?.Name || 'Item'}</div>
												{#if showSku && item.Product?.SKU}
													<div class="num-mono mt-0.5 text-[10px] text-slate-500">SKU: {item.Product.SKU}</div>
												{/if}
												{#if item.SerialNumbers}
													<div class="num-mono mt-0.5 text-[10px] text-slate-600">S/N: {item.SerialNumbers.split(',').join(', ')}</div>
												{/if}
												{#if showWarranty && item.Warranties && item.Warranties.length > 0}
													<div class="mt-0.5 text-[10px] text-emerald-700">
														Warranty to {warrantyDate(item.Warranties[0].EndDate)} · {item.Warranties
															.map((w) => w.WarrantyNumber)
															.join(', ')}
													</div>
												{/if}
											</td>
											<td class="num-mono px-2.5 py-2.5 text-right align-top whitespace-nowrap">
												{formatQty(item.Quantity)} <span class="text-slate-500">{item.Unit?.Symbol || 'pc'}</span>
											</td>
											<td class="num-mono px-2.5 py-2.5 text-right align-top whitespace-nowrap">{money(item.UnitPrice)}</td>
											{#if showTax}
												<td class="num-mono px-2.5 py-2.5 text-right align-top whitespace-nowrap text-slate-600">
													{#if item.TaxRate && item.TaxRate > 0}
														{item.TaxRate}%{item.TaxInclusive ? ' incl' : ''}
													{:else}
														0%
													{/if}
												</td>
											{/if}
											<td class="num-mono px-2.5 py-2.5 text-right align-top font-semibold whitespace-nowrap text-slate-900">
												{money(item.TotalPrice)}
											</td>
										</tr>
									{/each}
								</tbody>
							</table>
						</div>

						<!-- Totals Summary -->
						<div class="mt-6 flex justify-end">
							<div class="w-64 space-y-1.5 text-xs">
								<div class="flex justify-between text-slate-600">
									<span>{subtotalDisplay.label}</span>
									<span class="num-mono font-medium text-slate-900">{money(subtotalDisplay.amount)}</span>
								</div>
								{#if (order.DiscountAmount || 0) > 0}
									<div class="flex justify-between text-slate-600">
										<span>Discounts</span>
										<span class="num-mono font-medium text-emerald-700">
											-{money(order.DiscountAmount || 0)}
										</span>
									</div>
								{/if}
								{#if showTax || (order.TaxAmount || 0) > 0}
									<div class="flex justify-between text-slate-600">
										<span>Tax / VAT</span>
										<span class="num-mono font-medium text-slate-900">{formatCurrency(order.TaxAmount)}</span>
									</div>
								{/if}
								<div class="flex justify-between border-t border-slate-300 pt-2 text-base font-bold text-slate-900">
									<span>Total Due</span>
									<span class="num-mono">{formatCurrency(order.TotalAmount)}</span>
								</div>
							</div>
						</div>

						<!-- Footer & Signatures -->
						<div class="mt-8 border-t border-slate-200 pt-4">
							{#if showWarranty && hasWarranties && warrantyFooter}
								<p class="mb-1 whitespace-pre-line text-[10px] text-slate-500">{warrantyFooter}</p>
							{/if}
							<p class="text-[11px] text-slate-600">{footerNote}</p>
							<div class="grid grid-cols-2 gap-6">
								<div class="sig-line">Authorized Signature</div>
								<div class="sig-line">Customer Signature</div>
							</div>
						</div>
					</div>
				{/if}
			</div>
		{/if}

		<Dialog.Footer class="no-print flex items-center justify-between gap-2">
			<span class="hidden text-[11px] text-muted-foreground sm:inline">
				Tip: Choose <strong>Save as PDF</strong> in your browser's print destination to download a PDF invoice.
			</span>
			<Button variant="outline" onclick={() => (open = false)}>
				Close <kbd class="ml-1.5 rounded bg-muted px-1 py-0 text-[9px] font-mono">Esc</kbd>
			</Button>
		</Dialog.Footer>
	</Dialog.Content>
</Dialog.Root>
