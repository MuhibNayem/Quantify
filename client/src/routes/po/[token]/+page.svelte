<script lang="ts">
	import { onMount } from 'svelte';
	import { page } from '$app/stores';
	import { publicPoApi } from '$lib/api/resources';
	import type { PublicPurchaseOrder } from '$lib/types';
	import { Button } from '$lib/components/ui/button';
	import { Input } from '$lib/components/ui/input';
	import { Label } from '$lib/components/ui/label';
	import { toast } from 'svelte-sonner';
	import {
		Building2,
		Calendar,
		CheckCircle2,
		FileText,
		Loader2,
		Mail,
		MapPin,
		Package,
		Phone,
		Printer,
		ShieldCheck,
		Truck
	} from 'lucide-svelte';

	const token = $derived($page.params.token || '');

	let po = $state<PublicPurchaseOrder | null>(null);
	let loading = $state(true);
	let errorMsg = $state<string | null>(null);

	let ackNote = $state('');
	let ackDeliveryDate = $state('');
	let ackSubmitting = $state(false);

	function fmtMoney(amount: number): string {
		const currency = po?.business?.currency || 'BDT';
		const locale = po?.business?.locale || 'en-US';
		try {
			return new Intl.NumberFormat(locale, { style: 'currency', currency }).format(amount);
		} catch {
			return `${currency} ${amount.toFixed(2)}`;
		}
	}

	function fmtDate(raw?: string | null): string {
		if (!raw) return 'Not specified';
		const d = new Date(raw);
		if (Number.isNaN(d.getTime())) return raw;
		return d.toLocaleDateString(po?.business?.locale || 'en-US', {
			year: 'numeric',
			month: 'short',
			day: 'numeric'
		});
	}

	const accent = $derived(po?.template_accent || '#4f46e5');
	const showSKU = $derived(po?.template_config?.showSKU !== false);
	const showUnitPrices = $derived(po?.template_config?.showUnitPrices !== false);
	const showSignature = $derived(po?.template_config?.showSignature !== false);
	const paymentTerms = $derived(String(po?.template_config?.paymentTerms || 'Net 30'));
	const shippingInstructions = $derived(String(po?.template_config?.shippingInstructions || ''));
	const footerNote = $derived(
		String(po?.template_config?.footerNote || 'Authorized Purchase Order')
	);

	async function loadPO() {
		loading = true;
		errorMsg = null;
		try {
			po = await publicPoApi.get(token);
			if (po.expected_delivery_date) {
				ackDeliveryDate = new Date(po.expected_delivery_date).toISOString().slice(0, 10);
			}
			if (po.supplier_note) {
				ackNote = po.supplier_note;
			}
		} catch (err: any) {
			errorMsg =
				err?.response?.data?.error ||
				'This purchase order link is invalid or no longer available.';
		} finally {
			loading = false;
		}
	}

	async function handleAcknowledge(e: Event) {
		e.preventDefault();
		if (!po) return;
		ackSubmitting = true;
		try {
			const res = await publicPoApi.acknowledge(token, {
				note: ackNote.trim(),
				expected_delivery_date: ackDeliveryDate || undefined
			});
			po = {
				...po,
				supplier_acknowledged_at: res.supplier_acknowledged_at,
				supplier_note: res.supplier_note,
				expected_delivery_date: ackDeliveryDate || po.expected_delivery_date
			};
			toast.success('Order confirmed — the buyer has been notified.');
		} catch (err: any) {
			toast.error('Could not submit confirmation', {
				description: err?.response?.data?.error || err?.message || 'Please try again.'
			});
		} finally {
			ackSubmitting = false;
		}
	}

	onMount(() => {
		void loadPO();
	});
</script>

<svelte:head>
	<title>{po ? `${po.po_number} · ${po.business.name}` : 'Purchase Order Portal'}</title>
</svelte:head>

<div class="po-portal min-h-screen overflow-y-auto bg-slate-50 px-4 py-8 text-slate-900 sm:px-6 lg:px-8 print:bg-white print:p-0">
	{#if loading}
		<div class="mx-auto flex max-w-3xl flex-col items-center justify-center rounded-2xl border border-slate-200 bg-white px-8 py-20 shadow-sm">
			<Loader2 class="h-8 w-8 animate-spin text-indigo-600" />
			<p class="mt-4 text-sm font-medium text-slate-600">Loading purchase order…</p>
		</div>
	{:else if errorMsg || !po}
		<div class="mx-auto flex max-w-lg flex-col items-center rounded-2xl border border-slate-200 bg-white px-8 py-14 text-center shadow-sm">
			<div class="flex h-12 w-12 items-center justify-center rounded-2xl bg-rose-50 text-rose-600">
				<FileText class="h-6 w-6" />
			</div>
			<h1 class="mt-4 text-lg font-semibold text-slate-900">Purchase Order Unavailable</h1>
			<p class="mt-2 text-sm text-slate-500">{errorMsg}</p>
		</div>
	{:else}
		<div class="mx-auto max-w-4xl space-y-5">
			<!-- Action Bar (hidden when printing) -->
			<div class="flex flex-wrap items-center justify-between gap-3 print:hidden">
				<div class="flex items-center gap-2 text-xs text-slate-500">
					<ShieldCheck class="h-4 w-4 text-emerald-600" />
					<span>Verified Supplier Order Portal · {po.business.name}</span>
				</div>
				<div class="flex items-center gap-2">
					<Button
						type="button"
						variant="outline"
						size="sm"
						onclick={() => window.print()}
						class="gap-1.5 border-slate-300 bg-white text-slate-700 hover:bg-slate-50"
					>
						<Printer class="h-3.5 w-3.5" />
						Print / Save PDF
					</Button>
				</div>
			</div>

			<!-- Main Printable Purchase Order Sheet -->
			<article class="overflow-hidden rounded-2xl border border-slate-200 bg-white shadow-[0_8px_30px_-12px_rgba(15,23,42,0.09)] print:rounded-none print:border-0 print:shadow-none">
				<!-- Header -->
				<div class="flex flex-col justify-between gap-6 border-b border-slate-100 px-6 py-7 sm:flex-row sm:items-start sm:px-9">
					<div class="space-y-1.5">
						<div class="inline-flex items-center gap-2">
							<span
								class="flex h-8 w-8 items-center justify-center rounded-xl text-white shadow-xs"
								style="background: {accent};"
							>
								<Building2 class="h-4 w-4" />
							</span>
							<span class="text-lg font-bold tracking-tight text-slate-900">
								{po.business.name}
							</span>
						</div>
						{#if po.business.address}
							<p class="flex items-center gap-1.5 text-xs text-slate-500">
								<MapPin class="h-3.5 w-3.5 shrink-0" />
								{po.business.address}
							</p>
						{/if}
						<div class="flex flex-wrap items-center gap-3 text-xs text-slate-500">
							{#if po.business.phone}
								<span class="inline-flex items-center gap-1">
									<Phone class="h-3 w-3" />
									{po.business.phone}
								</span>
							{/if}
							{#if po.business.email}
								<span class="inline-flex items-center gap-1">
									<Mail class="h-3 w-3" />
									{po.business.email}
								</span>
							{/if}
						</div>
					</div>

					<div class="sm:text-right">
						<p class="text-[11px] font-bold tracking-[0.14em] uppercase" style="color: {accent};">
							Purchase Order
						</p>
						<h1 class="num-mono mt-1 text-2xl font-bold text-slate-900">{po.po_number}</h1>
						<div class="mt-2 flex flex-wrap items-center gap-2 sm:justify-end">
							<span
								class="inline-flex items-center rounded-full px-2.5 py-0.5 text-[11px] font-semibold uppercase {po.status === 'CANCELLED'
									? 'bg-rose-100 text-rose-700'
									: po.status === 'RECEIVED'
										? 'bg-emerald-100 text-emerald-700'
										: 'bg-indigo-50 text-indigo-700'}"
							>
								{po.status.replace(/_/g, ' ')}
							</span>
							{#if po.supplier_acknowledged_at}
								<span class="inline-flex items-center gap-1 rounded-full bg-emerald-100 px-2.5 py-0.5 text-[11px] font-semibold text-emerald-800">
									<CheckCircle2 class="h-3 w-3" />
									Confirmed
								</span>
							{/if}
						</div>
					</div>
				</div>

				<!-- Supplier & Order Metadata -->
				<div class="grid grid-cols-1 gap-6 border-b border-slate-100 bg-slate-50/60 px-6 py-5 sm:grid-cols-2 sm:px-9">
					<div class="space-y-1">
						<p class="text-[10.5px] font-semibold tracking-wider text-slate-400 uppercase">
							Vendor / Supplier
						</p>
						<p class="text-sm font-semibold text-slate-900">{po.supplier.name}</p>
						{#if po.supplier.contact_person}
							<p class="text-xs text-slate-600">Attn: {po.supplier.contact_person}</p>
						{/if}
						{#if po.supplier.email}
							<p class="text-xs text-slate-500">{po.supplier.email}</p>
						{/if}
						{#if po.supplier.phone}
							<p class="text-xs text-slate-500">{po.supplier.phone}</p>
						{/if}
						{#if po.supplier.address}
							<p class="text-xs text-slate-500">{po.supplier.address}</p>
						{/if}
					</div>

					<div class="grid grid-cols-2 gap-3 text-xs sm:text-right">
						<div>
							<p class="text-[10.5px] font-semibold tracking-wider text-slate-400 uppercase">
								Order Date
							</p>
							<p class="mt-0.5 font-medium text-slate-800">{fmtDate(po.order_date)}</p>
						</div>
						<div>
							<p class="text-[10.5px] font-semibold tracking-wider text-slate-400 uppercase">
								Expected Delivery
							</p>
							<p class="mt-0.5 font-medium text-slate-800">{fmtDate(po.expected_delivery_date)}</p>
						</div>
						<div>
							<p class="text-[10.5px] font-semibold tracking-wider text-slate-400 uppercase">
								Payment Terms
							</p>
							<p class="mt-0.5 font-medium text-slate-800">{paymentTerms}</p>
						</div>
						<div>
							<p class="text-[10.5px] font-semibold tracking-wider text-slate-400 uppercase">
								Currency
							</p>
							<p class="mt-0.5 font-medium text-slate-800">{po.business.currency}</p>
						</div>
					</div>
				</div>

				<!-- Line Items Table -->
				<div class="overflow-x-auto px-6 py-6 sm:px-9">
					<table class="w-full border-collapse text-left text-sm">
						<thead>
							<tr class="border-b-2 border-slate-200 text-[11px] font-semibold tracking-wider text-slate-500 uppercase">
								<th class="py-2.5 pr-4">#</th>
								<th class="py-2.5 pr-4">Item Description</th>
								{#if showSKU}
									<th class="py-2.5 pr-4">SKU</th>
								{/if}
								<th class="py-2.5 pr-4 text-right">Ordered Qty</th>
								{#if showUnitPrices}
									<th class="py-2.5 pr-4 text-right">Unit Price</th>
									<th class="py-2.5 text-right">Line Total</th>
								{/if}
							</tr>
						</thead>
						<tbody class="divide-y divide-slate-100">
							{#each po.items as item, idx (item.id)}
								<tr>
									<td class="num-mono py-3.5 pr-4 text-xs text-slate-400">{idx + 1}</td>
									<td class="py-3.5 pr-4 font-semibold text-slate-900">
										<div class="flex items-center gap-2">
											<Package class="h-3.5 w-3.5 shrink-0 text-slate-400 print:hidden" />
											<span>{item.product_name}</span>
										</div>
									</td>
									{#if showSKU}
										<td class="num-mono py-3.5 pr-4 text-xs text-slate-500">{item.sku || '—'}</td>
									{/if}
									<td class="num-mono py-3.5 pr-4 text-right font-medium text-slate-800">
										{item.ordered_quantity} {item.unit_symbol}
									</td>
									{#if showUnitPrices}
										<td class="num-mono py-3.5 pr-4 text-right text-slate-600">
											{fmtMoney(item.unit_price)}
										</td>
										<td class="num-mono py-3.5 text-right font-semibold text-slate-900">
											{fmtMoney(item.line_total)}
										</td>
									{/if}
								</tr>
							{/each}
						</tbody>
					</table>

					<!-- Totals -->
					{#if showUnitPrices}
						<div class="mt-6 flex justify-end border-t border-slate-200 pt-5">
							<div class="w-full max-w-xs space-y-2 text-sm">
								<div class="flex justify-between text-slate-500">
									<span>Subtotal ({po.items.length} {po.items.length === 1 ? 'item' : 'items'})</span>
									<span class="num-mono font-medium text-slate-800">{fmtMoney(po.subtotal)}</span>
								</div>
								<div class="flex justify-between border-t border-slate-200 pt-2.5 text-base font-bold text-slate-900">
									<span>Total Amount</span>
									<span class="num-mono" style="color: {accent};">{fmtMoney(po.total_amount)}</span>
								</div>
							</div>
						</div>
					{/if}
				</div>

				<!-- Notes & Shipping Terms -->
				{#if po.notes || shippingInstructions}
					<div class="space-y-2 border-t border-slate-100 bg-slate-50/50 px-6 py-4 text-xs text-slate-600 sm:px-9">
						{#if po.notes}
							<p><strong class="text-slate-800">Order Notes:</strong> {po.notes}</p>
						{/if}
						{#if shippingInstructions}
							<p class="flex items-start gap-1.5">
								<Truck class="mt-0.5 h-3.5 w-3.5 shrink-0 text-slate-400" />
								<span><strong class="text-slate-800">Delivery Instructions:</strong> {shippingInstructions}</span>
							</p>
						{/if}
					</div>
				{/if}

				<!-- Signature & Footer -->
				<div class="border-t border-slate-100 px-6 py-5 sm:px-9">
					{#if showSignature}
						<div class="mb-4 grid grid-cols-2 gap-8 pt-4 text-xs text-slate-500">
							<div>
								<div class="h-8 border-b border-slate-300"></div>
								<p class="mt-1.5">Authorized Buyer Signature ({po.business.name})</p>
							</div>
							<div>
								<div class="h-8 border-b border-slate-300"></div>
								<p class="mt-1.5">Supplier Confirmation ({po.supplier.name})</p>
							</div>
						</div>
					{/if}
					<p class="text-center text-[11px] text-slate-400">{footerNote}</p>
				</div>
			</article>

			<!-- Interactive Supplier Acknowledgement Card (hidden on print) -->
			<section class="rounded-2xl border border-slate-200 bg-white p-6 shadow-xs print:hidden">
				{#if po.supplier_acknowledged_at}
					<div class="flex items-start gap-3.5">
						<div class="flex h-10 w-10 shrink-0 items-center justify-center rounded-xl bg-emerald-100 text-emerald-700">
							<CheckCircle2 class="h-5 w-5" />
						</div>
						<div class="min-w-0 flex-1">
							<h2 class="text-sm font-semibold text-slate-900">
								Order Confirmed by Supplier
							</h2>
							<p class="mt-0.5 text-xs text-slate-500">
								Confirmed on {fmtDate(po.supplier_acknowledged_at)}.
								{#if po.expected_delivery_date}
									Expected delivery: <strong class="text-slate-700">{fmtDate(po.expected_delivery_date)}</strong>.
								{/if}
							</p>
							{#if po.supplier_note}
								<p class="mt-2 rounded-lg bg-slate-50 px-3 py-2 text-xs text-slate-700">
									“{po.supplier_note}”
								</p>
							{/if}
						</div>
					</div>
				{:else if po.status !== 'CANCELLED'}
					<form onsubmit={handleAcknowledge} class="space-y-4">
						<div>
							<h2 class="text-sm font-semibold text-slate-900">
								Confirm Receipt of {po.po_number}
							</h2>
							<p class="mt-0.5 text-xs text-slate-500">
								Let {po.business.name} know you received this purchase order and share your expected delivery date or dispatch notes.
							</p>
						</div>
						<div class="grid grid-cols-1 gap-3 sm:grid-cols-2">
							<div class="space-y-1.5">
								<Label for="sup-eta" class="text-xs text-slate-700">
									<span class="inline-flex items-center gap-1">
										<Calendar class="h-3 w-3" />
										Expected Delivery Date (optional)
									</span>
								</Label>
								<Input id="sup-eta" type="date" bind:value={ackDeliveryDate} class="bg-white" />
							</div>
							<div class="space-y-1.5">
								<Label for="sup-note" class="text-xs text-slate-700">Note to Buyer (optional)</Label>
								<Input
									id="sup-note"
									type="text"
									bind:value={ackNote}
									placeholder="e.g. All items in stock, dispatching tomorrow morning"
									class="bg-white"
								/>
							</div>
						</div>
						<Button
							type="submit"
							disabled={ackSubmitting}
							style="background: {accent};"
							class="text-white hover:opacity-95"
						>
							{#if ackSubmitting}
								<Loader2 class="mr-2 h-4 w-4 animate-spin" />
								Confirming…
							{:else}
								<CheckCircle2 class="mr-2 h-4 w-4" />
								Acknowledge &amp; Confirm Purchase Order
							{/if}
						</Button>
					</form>
				{/if}
			</section>
		</div>
	{/if}
</div>

<style>
	.po-portal {
		height: 100vh;
	}
	@media print {
		.po-portal {
			height: auto !important;
			overflow: visible !important;
		}
	}
</style>
