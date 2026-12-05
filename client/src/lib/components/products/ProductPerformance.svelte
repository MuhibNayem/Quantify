<!-- How one product sold in a period: by stock batch (buy cost vs selling
     price), by price point, line by line, and what stock came in. -->
<script lang="ts">
	import api from '$lib/api';
	import { formatCurrency } from '$lib/utils';
	import { settings } from '$lib/stores/settings';
	import { Package, Wallet, TrendingUp, Tag, Layers, Receipt, Truck, Download, Loader2, Info } from 'lucide-svelte';
	import { downloadCsv } from '$lib/analytics/csv';
	import { rangeParams } from '$lib/analytics/range';

	let {
		productId,
		from,
		to,
		tz,
		onviewstock
	}: {
		productId: number;
		from: string;
		to: string;
		tz: string;
		onviewstock?: () => void;
	} = $props();

	type Batch = {
		batchId: number;
		batchNumber: string;
		expiryDate: string | null;
		receivedAt: string | null;
		location: string;
		buyCost: number;
		unitsSold: number;
		revenue: number;
		cost: number;
		profit: number;
		avgSellPrice: number;
		remaining: number;
		untracked?: boolean;
	};
	type Perf = {
		product: { id: number; name: string; sku: string; sellingPrice: number; purchasePrice: number; baseUnit: string };
		summary: {
			orders: number;
			units: number;
			revenue: number;
			cost: number;
			profit: number;
			marginPercent: number;
			avgSellPrice: number;
			avgUnitCost: number;
			firstSale: string | null;
			lastSale: string | null;
		};
		batches: Batch[];
		pricePoints: { unitPrice: number; unit: string; priceSource: string; quantity: number; revenue: number; orders: number }[];
		series: { date: string; units: number; revenue: number; profit: number }[];
		lines: {
			orderNumber: string;
			orderDate: string;
			quantity: number;
			unit: string;
			baseQty: number;
			unitPrice: number;
			total: number;
			unitCost: number;
			profit: number;
			priceSource: string;
			batches: string;
			cashier: string;
			customer: string;
		}[];
		receipts: { date: string; reason: string; quantity: number; unitCost: number; total: number; notes: string }[];
	};

	let loading = $state(true);
	let error = $state('');
	let data = $state<Perf | null>(null);

	const money = $derived.by(() => {
		void $settings;
		return (n: number) => formatCurrency(n ?? 0);
	});
	const num = (n: number) => new Intl.NumberFormat($settings.locale || undefined, { maximumFractionDigits: 3 }).format(n ?? 0);
	const date = (d?: string | null) => (d ? new Date(d).toLocaleDateString($settings.locale || undefined, { day: 'numeric', month: 'short', year: 'numeric' }) : '—');
	const when = (d: string) => new Date(d).toLocaleString($settings.locale || undefined, { day: 'numeric', month: 'short', hour: 'numeric', minute: '2-digit' });

	let seq = 0;
	$effect(() => {
		const id = productId;
		const range = rangeParams(from, to, tz);
		if (!id) return;
		const s = ++seq;
		loading = true;
		error = '';
		api
			.get<Perf>(`/reports/products/${id}/performance`, { params: { ...range, timezone: tz } })
			.then((r) => {
				if (s === seq) data = r.data;
			})
			.catch((e) => {
				if (s === seq) error = e?.response?.data?.error || 'Could not load this product’s performance.';
			})
			.finally(() => {
				if (s === seq) loading = false;
			});
	});

	const sold = $derived((data?.batches ?? []).filter((b) => b.unitsSold > 0));
	const unsoldInStock = $derived((data?.batches ?? []).filter((b) => b.unitsSold <= 0 && b.remaining > 0));
	const margin = (b: { revenue: number; profit: number }) => (b.revenue ? (b.profit / b.revenue) * 100 : 0);
	const expiry = (d: string | null) => {
		if (!d) return { label: 'No expiry', tone: '' };
		const days = Math.round((new Date(d).getTime() - Date.now()) / 86400000);
		if (days < 0) return { label: `Expired ${date(d)}`, tone: 'bad' };
		if (days <= 30) return { label: `${days} days left`, tone: 'warn' };
		return { label: date(d), tone: '' };
	};
	const sourceLabel = (s: string) =>
		({ catalog: 'List price', override: 'Bargained', price_book: 'Price book', customer_price: 'Customer price', promotion: 'Promotion', tier: 'Tier price' })[s] ??
		(s || 'List price').replace(/_/g, ' ');
	const reasonLabel = (r: string) => (r || '').replace(/_/g, ' ').toLowerCase().replace(/^\w/, (c) => c.toUpperCase());
</script>

{#if loading}
	<div class="pp-empty"><Loader2 class="h-5 w-5 animate-spin text-primary" /> Loading performance…</div>
{:else if error}
	<div class="pp-empty text-destructive">{error}</div>
{:else if data}
	{@const s = data.summary}
	<div class="space-y-5">
		<div class="pp-kpis">
			<div class="pp-kpi"><span class="pp-kpi-i"><Package class="h-4 w-4" /></span><p>Units sold</p><strong class="num-mono">{num(s.units)}</strong><small>{s.orders} order{s.orders === 1 ? '' : 's'}</small></div>
			<div class="pp-kpi"><span class="pp-kpi-i"><Wallet class="h-4 w-4" /></span><p>Revenue</p><strong class="num-mono">{money(s.revenue)}</strong><small>Cost {money(s.cost)}</small></div>
			<div class="pp-kpi"><span class="pp-kpi-i"><TrendingUp class="h-4 w-4" /></span><p>Gross profit</p><strong class="num-mono" class:text-destructive={s.profit < 0}>{money(s.profit)}</strong><small>{s.marginPercent.toFixed(1)}% margin</small></div>
			<div class="pp-kpi"><span class="pp-kpi-i"><Tag class="h-4 w-4" /></span><p>Avg sell vs buy</p><strong class="num-mono">{money(s.avgSellPrice)}</strong><small>bought at {money(s.avgUnitCost)} per {data.product.baseUnit}</small></div>
		</div>

		<section class="panel overflow-hidden">
			<header class="pp-head">
				<div class="flex items-center gap-2"><Layers class="h-4 w-4 text-primary" /><h3>By batch</h3></div>
				<p class="text-xs text-muted-foreground">Which stock lot each sale came from, its buying cost, and the price it sold at.</p>
				<div class="pp-csv flex items-center gap-3">
					{#if onviewstock}
						<button type="button" class="text-xs font-medium text-primary hover:underline" onclick={onviewstock}>
							Stock & batches →
						</button>
					{/if}
					{#if sold.length}
						<button type="button" class="inline-flex items-center gap-1 text-xs font-medium text-primary hover:underline" onclick={() => downloadCsv(`${data!.product.sku}-batches-${from}-${to}`, (data?.batches ?? []).map((b) => ({ Batch: b.batchNumber, Location: b.location, Received: b.receivedAt ?? '', Expiry: b.expiryDate ?? '', 'Buy cost': b.buyCost, 'Units sold': b.unitsSold, 'Avg sell price': b.avgSellPrice, Revenue: b.revenue, Profit: b.profit, Remaining: b.remaining })))}><Download class="h-3.5 w-3.5" /> CSV</button>
					{/if}
				</div>
			</header>
			{#if !sold.length && !unsoldInStock.length}
				<p class="pp-none">No sales and no stock in this period.</p>
			{:else}
				<div class="overflow-x-auto">
					<table class="pp-t">
						<thead>
							<tr><th>Batch</th><th>Received · Expiry</th><th class="r">Buy cost</th><th class="r">Units sold</th><th class="r">Avg sell price</th><th class="r">Revenue</th><th class="r">Profit</th><th class="r">Left in stock</th></tr>
						</thead>
						<tbody>
							{#each sold as b (b.batchId + b.batchNumber)}
								{@const ex = expiry(b.expiryDate)}
								<tr>
									<td>
										<span class="num-mono font-semibold break-all">{b.batchNumber}</span>
										{#if b.untracked}
											<span class="pp-note" title="Sold before batch tracking was switched on, or oversold offline: the batch wasn't recorded."><Info class="h-3 w-3" /> before batch tracking</span>
										{:else if b.location}<span class="block text-xs text-muted-foreground">{b.location}</span>{/if}
									</td>
									<td class="text-xs">{#if !b.untracked}{date(b.receivedAt)}<span class="block" class:text-destructive={ex.tone === 'bad'} class:text-warning={ex.tone === 'warn'}>{ex.label}</span>{:else}—{/if}</td>
									<td class="r num-mono">{money(b.buyCost)}</td>
									<td class="r num-mono font-semibold">{num(b.unitsSold)}</td>
									<td class="r num-mono">{money(b.avgSellPrice)}</td>
									<td class="r num-mono">{money(b.revenue)}</td>
									<td class="r num-mono" class:text-destructive={b.profit < 0}>{money(b.profit)}<span class="block text-xs text-muted-foreground">{margin(b).toFixed(1)}%</span></td>
									<td class="r num-mono">{b.untracked ? '—' : num(b.remaining)}</td>
								</tr>
							{/each}
							{#each unsoldInStock as b (b.batchId)}
								{@const ex = expiry(b.expiryDate)}
								<tr class="pp-idle">
									<td><span class="num-mono font-semibold">{b.batchNumber}</span>{#if b.location}<span class="block text-xs text-muted-foreground">{b.location}</span>{/if}</td>
									<td class="text-xs">{date(b.receivedAt)}<span class="block" class:text-destructive={ex.tone === 'bad'} class:text-warning={ex.tone === 'warn'}>{ex.label}</span></td>
									<td class="r num-mono">{money(b.buyCost)}</td>
									<td class="r text-xs text-muted-foreground" colspan="4">No sales from this batch in the period</td>
									<td class="r num-mono">{num(b.remaining)}</td>
								</tr>
							{/each}
						</tbody>
					</table>
				</div>
			{/if}
		</section>

		<div class="grid gap-5 xl:grid-cols-3">
			<section class="panel overflow-hidden xl:col-span-1">
				<header class="pp-head"><div class="flex items-center gap-2"><Tag class="h-4 w-4 text-primary" /><h3>Selling prices</h3></div><p class="text-xs text-muted-foreground">Every price it sold at, and how much at each.</p></header>
				{#if !data.pricePoints.length}
					<p class="pp-none">No sales in this period.</p>
				{:else}
					<ul class="divide-y divide-border/60">
						{#each data.pricePoints as p, i (i)}
							<li class="flex items-center justify-between gap-3 px-5 py-3">
								<span>
									<span class="num-mono block text-sm font-semibold">{money(p.unitPrice)}<span class="text-xs font-normal text-muted-foreground"> / {p.unit || data.product.baseUnit}</span></span>
									<span class="block text-xs text-muted-foreground">{sourceLabel(p.priceSource)} · {p.orders} order{p.orders === 1 ? '' : 's'}</span>
								</span>
								<span class="text-right"><span class="num-mono block text-sm">{num(p.quantity)} sold</span><span class="num-mono block text-xs text-muted-foreground">{money(p.revenue)}</span></span>
							</li>
						{/each}
					</ul>
				{/if}
			</section>

			<section class="panel overflow-hidden xl:col-span-2">
				<header class="pp-head"><div class="flex items-center gap-2"><Truck class="h-4 w-4 text-primary" /><h3>Stock received</h3></div><p class="text-xs text-muted-foreground">Purchases and other stock coming in during the period.</p></header>
				{#if !data.receipts.length}
					<p class="pp-none">No stock received in this period.</p>
				{:else}
					<div class="overflow-x-auto">
						<table class="pp-t">
							<thead><tr><th>Date</th><th>Type</th><th class="r">Quantity</th><th class="r">Unit cost</th><th class="r">Value</th></tr></thead>
							<tbody>
								{#each data.receipts as r, i (i)}
									<tr><td class="text-xs">{when(r.date)}</td><td>{reasonLabel(r.reason)}</td><td class="r num-mono">{num(r.quantity)}</td><td class="r num-mono">{money(r.unitCost)}</td><td class="r num-mono">{money(r.total)}</td></tr>
								{/each}
							</tbody>
						</table>
					</div>
				{/if}
			</section>
		</div>

		<section class="panel overflow-hidden">
			<header class="pp-head">
				<div class="flex items-center gap-2"><Receipt class="h-4 w-4 text-primary" /><h3>Every sale</h3></div>
				<p class="text-xs text-muted-foreground">Newest first. Click an order to open it.</p>
				{#if data.lines.length}
					<button type="button" class="pp-csv" onclick={() => downloadCsv(`${data!.product.sku}-sales-${from}-${to}`, (data?.lines ?? []).map((l) => ({ Order: l.orderNumber, Date: l.orderDate, Quantity: l.quantity, Unit: l.unit, 'Unit price': l.unitPrice, Total: l.total, 'Buy cost': l.unitCost, Profit: l.profit, Batches: l.batches, Price: sourceLabel(l.priceSource), Cashier: l.cashier, Customer: l.customer })))}><Download class="h-3.5 w-3.5" /> CSV</button>
				{/if}
			</header>
			{#if !data.lines.length}
				<p class="pp-none">No sales in this period.</p>
			{:else}
				<div class="max-h-[28rem] overflow-auto">
					<table class="pp-t">
						<thead class="sticky top-0"><tr><th>Order</th><th>Date</th><th class="r">Qty</th><th class="r">Sold at</th><th class="r">Bought at</th><th class="r">Total</th><th class="r">Profit</th><th>From batch</th></tr></thead>
						<tbody>
							{#each data.lines as l, i (i)}
								<tr>
									<td><a href="/orders/{encodeURIComponent(l.orderNumber)}" class="num-mono text-xs font-medium text-primary hover:underline">{l.orderNumber}</a><span class="block text-xs text-muted-foreground">{l.cashier}{l.customer ? ` · ${l.customer}` : ''}</span></td>
									<td class="text-xs">{when(l.orderDate)}</td>
									<td class="r num-mono">{num(l.quantity)}<span class="text-xs text-muted-foreground"> {l.unit}</span></td>
									<td class="r num-mono">{money(l.unitPrice)}<span class="block text-[0.6875rem] text-muted-foreground">{sourceLabel(l.priceSource)}</span></td>
									<td class="r num-mono">{money(l.unitCost)}</td>
									<td class="r num-mono">{money(l.total)}</td>
									<td class="r num-mono" class:text-destructive={l.profit < 0}>{money(l.profit)}</td>
									<td class="num-mono text-xs">{l.batches || '—'}</td>
								</tr>
							{/each}
						</tbody>
					</table>
				</div>
			{/if}
		</section>
	</div>
{/if}

<style>
	.pp-empty {
		display: flex;
		align-items: center;
		justify-content: center;
		gap: 0.5rem;
		min-height: 12rem;
		font-size: 0.875rem;
		color: hsl(var(--muted-foreground));
	}
	.pp-kpis {
		display: grid;
		grid-template-columns: repeat(4, minmax(0, 1fr));
		gap: 0.75rem;
	}
	.pp-kpi {
		position: relative;
		padding: 1rem 1.125rem;
		border-radius: var(--radius-lg);
		background: hsl(var(--card));
		box-shadow:
			var(--shadow-xs),
			0 0 0 1px hsl(var(--border));
	}
	.pp-kpi p {
		font-size: 0.75rem;
		color: hsl(var(--muted-foreground));
	}
	.pp-kpi strong {
		display: block;
		margin-top: 0.25rem;
		font-size: 1.375rem;
		font-weight: 650;
		overflow-wrap: anywhere;
	}
	.pp-kpi small {
		display: block;
		margin-top: 0.125rem;
		font-size: 0.75rem;
		color: hsl(var(--muted-foreground));
	}
	.pp-kpi-i {
		position: absolute;
		top: 0.875rem;
		right: 0.875rem;
		display: grid;
		place-items: center;
		width: 1.75rem;
		height: 1.75rem;
		border-radius: var(--radius-sm);
		color: hsl(var(--primary));
		background: hsl(var(--primary) / 0.1);
	}
	.pp-head {
		position: relative;
		padding: 0.875rem 1.25rem;
		border-bottom: 1px solid hsl(var(--border) / 0.6);
	}
	.pp-head h3 {
		font-size: 0.9375rem;
		font-weight: 600;
	}
	.pp-csv {
		position: absolute;
		top: 0.875rem;
		right: 1.25rem;
		display: inline-flex;
		align-items: center;
		gap: 0.25rem;
		font-size: 0.75rem;
		font-weight: 500;
		color: hsl(var(--primary));
	}
	.pp-none {
		padding: 2.5rem 1.25rem;
		text-align: center;
		font-size: 0.8125rem;
		color: hsl(var(--muted-foreground));
	}
	.pp-t {
		width: 100%;
		border-collapse: collapse;
		font-size: 0.8125rem;
	}
	.pp-t th {
		padding: 0.625rem 1rem;
		font-size: 0.6875rem;
		font-weight: 600;
		letter-spacing: 0.04em;
		text-align: left;
		text-transform: uppercase;
		color: hsl(var(--muted-foreground));
		background: hsl(var(--muted) / 0.5);
		white-space: nowrap;
	}
	.pp-t td {
		padding: 0.625rem 1rem;
		border-top: 1px solid hsl(var(--border) / 0.6);
		vertical-align: top;
	}
	.pp-t .r {
		text-align: right;
		white-space: nowrap;
	}
	.pp-idle td {
		background: hsl(var(--muted) / 0.25);
	}
	.pp-note {
		display: inline-flex;
		align-items: center;
		gap: 0.25rem;
		margin-top: 0.125rem;
		font-size: 0.6875rem;
		color: hsl(var(--muted-foreground));
	}
	@media (max-width: 900px) {
		.pp-kpis {
			grid-template-columns: repeat(2, minmax(0, 1fr));
		}
	}
</style>
