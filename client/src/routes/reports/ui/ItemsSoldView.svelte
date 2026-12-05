<!-- Every product sold in the period: quantity (net of returns), average
     selling price and buying cost per unit, revenue, COGS, profit, margin. -->
<script lang="ts">
	import { Download, FileText, Search, ArrowUpDown, Loader2, Layers } from 'lucide-svelte';
	import { formatCurrency } from '$lib/utils';
	import { settings } from '$lib/stores/settings';
	import { rangeParams } from '$lib/analytics/range';
	import { downloadCsv } from '$lib/analytics/csv';
	import { itemsSoldApi, type ItemsSoldRow, type ItemsSoldTotals } from '$lib/api/commerce';
	import { productHref } from '$lib/products/links';
	import './reports.css';

	let { from, to, tz, refreshKey = 0 }: { from: string; to: string; tz: string; refreshKey?: number } = $props();

	let rows = $state<ItemsSoldRow[]>([]);
	let totals = $state<ItemsSoldTotals | null>(null);
	let loading = $state(true);
	let q = $state('');
	type SortKey = 'name' | 'qtySold' | 'avgSellPrice' | 'avgBuyCost' | 'revenue' | 'cogs' | 'profit' | 'marginPercent';
	let sortKey = $state<SortKey>('revenue');
	let sortDir = $state<'asc' | 'desc'>('desc');

	const money = $derived.by(() => {
		void $settings;
		return (n: number) => formatCurrency(n ?? 0);
	});
	const qty = (n: number) => Number((n ?? 0).toFixed(3)).toLocaleString($settings.locale || undefined);
	const pct = (n: number) => `${(n ?? 0).toFixed(1)}%`;

	let seq = 0;
	async function load() {
		const id = ++seq;
		loading = true;
		try {
			const r = await itemsSoldApi.get({ ...rangeParams(from, to, tz) });
			if (id !== seq) return;
			rows = r.items ?? [];
			totals = r.totals;
		} catch {
			if (id === seq) {
				rows = [];
				totals = null;
			}
		} finally {
			if (id === seq) loading = false;
		}
	}
	$effect(() => {
		void from;
		void to;
		void refreshKey;
		load();
	});

	const visible = $derived.by(() => {
		const needle = q.trim().toLowerCase();
		const list = needle
			? rows.filter((r) => r.name.toLowerCase().includes(needle) || r.sku.toLowerCase().includes(needle) || r.category.toLowerCase().includes(needle))
			: rows.slice();
		const dir = sortDir === 'asc' ? 1 : -1;
		list.sort((a, b) => {
			const av = a[sortKey];
			const bv = b[sortKey];
			if (typeof av === 'string' && typeof bv === 'string') return av.localeCompare(bv) * dir;
			return ((av as number) - (bv as number)) * dir;
		});
		return list;
	});
	const visibleTotals = $derived.by(() => {
		const revenue = visible.reduce((a, r) => a + r.revenue, 0);
		const cogs = visible.reduce((a, r) => a + r.cogs, 0);
		return { revenue, cogs, profit: revenue - cogs, margin: revenue > 0 ? ((revenue - cogs) / revenue) * 100 : 0 };
	});
	const collected = $derived(totals ? totals.revenue - totals.orderDiscounts + totals.tax : 0);

	function sortBy(k: SortKey) {
		if (sortKey === k) sortDir = sortDir === 'asc' ? 'desc' : 'asc';
		else {
			sortKey = k;
			sortDir = k === 'name' ? 'asc' : 'desc';
		}
	}

	function exportRows() {
		return visible.map((r) => ({
			Product: r.name,
			SKU: r.sku,
			Category: r.category,
			'Qty sold': r.qtySold,
			Unit: r.unit || 'unit',
			'Qty returned': r.qtyReturned,
			'Avg sell price': r.avgSellPrice,
			'Avg buy cost': r.avgBuyCost,
			Revenue: r.revenue,
			COGS: r.cogs,
			Profit: r.profit,
			'Margin %': r.marginPercent,
			Orders: r.orders
		}));
	}
	function exportCsv() {
		downloadCsv(`items-sold_${from}_to_${to}.csv`, exportRows());
	}
	function exportPdf() {
		const esc = (s: string) => s.replace(/[&<>"]/g, (c) => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;' })[c]!);
		const biz = esc(String($settings.business_name || 'Sales report'));
		const body = visible
			.map(
				(r) =>
					`<tr><td>${esc(r.name)}<div class="sku">${esc(r.sku)}</div></td><td class="n">${qty(r.qtySold)} ${esc(r.unit || '')}</td><td class="n">${money(r.avgSellPrice)}</td><td class="n">${money(r.avgBuyCost)}</td><td class="n">${money(r.revenue)}</td><td class="n">${money(r.cogs)}</td><td class="n ${r.profit < 0 ? 'neg' : ''}">${money(r.profit)}</td><td class="n">${pct(r.marginPercent)}</td></tr>`
			)
			.join('');
		const w = window.open('', '_blank', 'width=1000,height=800');
		if (!w) return;
		w.document.write(`<!doctype html><html><head><title>Items sold ${from} – ${to}</title>
<style>body{font:12px system-ui,sans-serif;color:#111;margin:24px}h1{font-size:18px;margin:0}p{margin:2px 0 14px;color:#555}
table{width:100%;border-collapse:collapse}th,td{padding:6px 8px;border-bottom:1px solid #e5e7eb;text-align:left;vertical-align:top}
th{font-size:11px;text-transform:uppercase;letter-spacing:.04em;color:#555;border-bottom:2px solid #111}.n{text-align:right;white-space:nowrap;font-variant-numeric:tabular-nums}
.sku{font:10px ui-monospace,monospace;color:#777}.neg{color:#b91c1c}tfoot td{font-weight:700;border-top:2px solid #111}
.k{display:flex;gap:28px;margin:10px 0 16px}.k div span{display:block;font-size:10px;color:#666;text-transform:uppercase}.k div b{font-size:15px}</style></head><body>
<h1>${biz} — Items sold</h1><p>${from} to ${to} · ${visible.length} products · Revenue is net of returns, before order-level discounts and tax.</p>
<div class="k"><div><span>Revenue</span><b>${money(visibleTotals.revenue)}</b></div><div><span>COGS</span><b>${money(visibleTotals.cogs)}</b></div><div><span>Gross profit</span><b>${money(visibleTotals.profit)}</b></div><div><span>Margin</span><b>${pct(visibleTotals.margin)}</b></div></div>
<table><thead><tr><th>Product</th><th class="n">Qty sold</th><th class="n">Avg sell</th><th class="n">Avg buy</th><th class="n">Revenue</th><th class="n">COGS</th><th class="n">Profit</th><th class="n">Margin</th></tr></thead>
<tbody>${body}</tbody><tfoot><tr><td>Total</td><td></td><td></td><td></td><td class="n">${money(visibleTotals.revenue)}</td><td class="n">${money(visibleTotals.cogs)}</td><td class="n">${money(visibleTotals.profit)}</td><td class="n">${pct(visibleTotals.margin)}</td></tr></tfoot></table>
<script>window.onload=()=>{window.print()}<\/script></body></html>`);
		w.document.close();
	}

	const COLS: Array<{ k: SortKey; label: string; num?: boolean; hint?: string }> = [
		{ k: 'name', label: 'Product' },
		{ k: 'qtySold', label: 'Qty sold', num: true, hint: 'Net of customer returns, in the base unit' },
		{ k: 'avgSellPrice', label: 'Avg sell', num: true, hint: 'Revenue ÷ quantity, per unit' },
		{ k: 'avgBuyCost', label: 'Avg buy', num: true, hint: 'Actual cost of the batches sold ÷ quantity' },
		{ k: 'revenue', label: 'Revenue', num: true },
		{ k: 'cogs', label: 'COGS', num: true, hint: 'Cost of goods sold, from the batches actually consumed' },
		{ k: 'profit', label: 'Profit', num: true },
		{ k: 'marginPercent', label: 'Margin', num: true }
	];
</script>

<div class="space-y-4">
	<div class="items-kpi-grid grid grid-cols-2 gap-3 sm:grid-cols-3 lg:grid-cols-5">
		{#each [{ l: 'Revenue', v: money(totals?.revenue ?? 0) }, { l: 'Cost of goods sold', v: money(totals?.cogs ?? 0) }, { l: 'Gross profit', v: money(totals?.profit ?? 0), tone: (totals?.profit ?? 0) < 0 ? 'text-destructive' : 'text-emerald-600' }, { l: 'Margin', v: pct(totals?.marginPercent ?? 0) }, { l: 'Products · orders', v: `${totals?.products ?? 0} · ${totals?.orders ?? 0}` }] as k (k.l)}
			<div class="panel min-w-0 p-4">
				<p class="truncate text-xs text-muted-foreground">{k.l}</p>
				<p class="mt-1 truncate font-sans text-lg font-bold tracking-tight tabular-nums {k.tone ?? ''}" title={k.v}>{loading ? '…' : k.v}</p>
			</div>
		{/each}
	</div>
	{#if totals && !loading}
		<p class="text-xs text-muted-foreground">
			Reconciles to the till: item revenue {money(totals.revenue)}
			{#if totals.orderDiscounts > 0}− order discounts {money(totals.orderDiscounts)}{/if}
			+ tax {money(totals.tax)} = <span class="font-medium text-foreground">{money(collected)}</span> collected.
			Profit uses the real cost of each batch sold.
		</p>
	{/if}

	<div class="panel overflow-hidden">
		<div class="flex flex-wrap items-center gap-2 border-b border-border/70 p-3">
			<div class="relative">
				<Search class="pointer-events-none absolute top-1/2 left-2.5 h-4 w-4 -translate-y-1/2 text-muted-foreground" />
				<input
					bind:value={q}
					placeholder="Filter by product, SKU or category"
					class="h-9 w-72 rounded-lg border border-input bg-background pr-3 pl-8 text-sm outline-none focus:ring-2 focus:ring-ring"
					aria-label="Filter items"
				/>
			</div>
			<span class="text-xs text-muted-foreground">{visible.length} of {rows.length} products</span>
			<div class="ml-auto flex gap-2">
				<button type="button" class="exp-btn" onclick={exportCsv} disabled={!visible.length}><Download class="h-4 w-4" /> CSV</button>
				<button type="button" class="exp-btn" onclick={exportPdf} disabled={!visible.length}><FileText class="h-4 w-4" /> PDF</button>
			</div>
		</div>

		{#if loading}
			<div class="flex justify-center p-12"><Loader2 class="h-5 w-5 animate-spin text-muted-foreground" /></div>
		{:else if !visible.length}
			<p class="p-12 text-center text-sm text-muted-foreground">No sales in this period.</p>
		{:else}
			<div class="max-h-[70vh] overflow-auto">
				<table class="w-full text-sm">
					<thead class="sticky top-0 z-10 bg-card text-xs text-muted-foreground shadow-[0_1px_0_hsl(var(--border))]">
						<tr>
							{#each COLS as c (c.k)}
								<th class="px-3 py-2 font-medium {c.num ? 'text-right' : 'text-left'}" title={c.hint}>
									<button type="button" class="inline-flex items-center gap-1 hover:text-foreground {sortKey === c.k ? 'text-foreground' : ''}" onclick={() => sortBy(c.k)}>
										{c.label}<ArrowUpDown class="h-3 w-3 opacity-60" />
									</button>
								</th>
							{/each}
						</tr>
					</thead>
					<tbody>
						{#each visible as r (r.productId)}
							<tr class="border-b border-border/50 hover:bg-muted/40">
								<td class="px-3 py-2">
									<a href={productHref({ ID: r.productId, SKU: r.sku }, { tab: 'performance' })} class="font-medium hover:text-primary hover:underline">{r.name}</a>
									<span class="block font-mono text-[11px] text-muted-foreground">
										{r.sku}{r.category ? ` · ${r.category}` : ''}
										{#if r.batchPricedQty > 0}
											<span class="ml-1 inline-flex items-center gap-0.5 rounded bg-teal-500/12 px-1 text-[10px] font-semibold text-teal-700 dark:text-teal-300" title="Some units were sold at a batch-specific price">
												<Layers class="h-2.5 w-2.5" />batch priced
											</span>
										{/if}
									</span>
								</td>
								<td class="num-mono px-3 py-2 text-right">
									{qty(r.qtySold)} <span class="text-xs text-muted-foreground">{r.unit || 'unit'}</span>
									{#if r.qtyReturned > 0}<span class="block text-[10px] text-amber-600">{qty(r.qtyReturned)} returned</span>{/if}
								</td>
								<td class="num-mono px-3 py-2 text-right">{money(r.avgSellPrice)}</td>
								<td class="num-mono px-3 py-2 text-right text-muted-foreground">{money(r.avgBuyCost)}</td>
								<td class="num-mono px-3 py-2 text-right">{money(r.revenue)}</td>
								<td class="num-mono px-3 py-2 text-right text-muted-foreground">{money(r.cogs)}</td>
								<td class="num-mono px-3 py-2 text-right font-medium {r.profit < 0 ? 'text-destructive' : ''}">{money(r.profit)}</td>
								<td class="num-mono px-3 py-2 text-right">
									<span class="rounded px-1.5 py-0.5 text-xs {r.marginPercent < 0 ? 'bg-destructive/12 text-destructive' : r.marginPercent < 10 ? 'bg-amber-500/12 text-amber-700' : 'bg-emerald-500/10 text-emerald-700 dark:text-emerald-300'}">{pct(r.marginPercent)}</span>
								</td>
							</tr>
						{/each}
					</tbody>
					<tfoot class="sticky bottom-0 bg-card text-sm font-semibold shadow-[0_-1px_0_hsl(var(--border))]">
						<tr>
							<td class="px-3 py-2">Total{q ? ' (filtered)' : ''}</td>
							<td></td>
							<td></td>
							<td></td>
							<td class="num-mono px-3 py-2 text-right">{money(visibleTotals.revenue)}</td>
							<td class="num-mono px-3 py-2 text-right">{money(visibleTotals.cogs)}</td>
							<td class="num-mono px-3 py-2 text-right {visibleTotals.profit < 0 ? 'text-destructive' : ''}">{money(visibleTotals.profit)}</td>
							<td class="num-mono px-3 py-2 text-right">{pct(visibleTotals.margin)}</td>
						</tr>
					</tfoot>
				</table>
			</div>
		{/if}
	</div>
</div>

<style>
	.exp-btn {
		display: inline-flex;
		align-items: center;
		gap: 0.375rem;
		height: 2.25rem;
		padding: 0 0.8rem;
		border-radius: var(--radius-md);
		border: 1px solid hsl(var(--border));
		font-size: 0.8125rem;
		font-weight: 500;
		background: hsl(var(--background));
	}
	.exp-btn:hover:not(:disabled) {
		background: hsl(var(--muted));
	}
	.exp-btn:disabled {
		opacity: 0.5;
		cursor: not-allowed;
	}
</style>
