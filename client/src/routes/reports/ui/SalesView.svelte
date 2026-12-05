<script lang="ts">
	import { reportsApi } from '$lib/api/resources';
	import { formatCurrency } from '$lib/utils';
	import { settings } from '$lib/stores/settings';
	import { Clock, UserRound, Shapes, Crown, Link2, Undo2, Download } from 'lucide-svelte';
	import ReportCard from './ReportCard.svelte';
	import BarList from './BarList.svelte';
	import { rangeParams } from '$lib/analytics/range';
	import { downloadCsv } from '$lib/analytics/csv';
	import './reports.css';
	import { clickable, openDrill } from './drill';

	let { from, to, tz, refreshKey = 0 }: { from: string; to: string; tz: string; refreshKey?: number } = $props();

	let loading = $state(true);
	let heat = $state<{ DayOfWeek: number; HourOfDay: number; TotalSales: number }[]>([]);
	let staff = $state<any[]>([]);
	let categories = $state<any[]>([]);
	let customers = $state<any[]>([]);
	let basket = $state<any[]>([]);
	let returns = $state<any[]>([]);

	const money = $derived.by(() => {
		void $settings;
		return (n: number) => formatCurrency(n ?? 0);
	});

	let seq = 0;
	async function load() {
		const id = ++seq;
		loading = true;
		const params = rangeParams(from, to, tz);
		const r = await Promise.allSettled([
			reportsApi.hourlyHeatmap(params),
			reportsApi.salesByEmployee(params),
			reportsApi.categoryDrilldown(params),
			reportsApi.customerInsights(params),
			reportsApi.basketAnalysis(params),
			reportsApi.returnsAnalysis(params)
		]);
		if (id !== seq) return;
		const val = (i: number) => (r[i].status === 'fulfilled' ? (r[i] as PromiseFulfilledResult<any>).value : null);
		heat = Array.isArray(val(0)) ? val(0) : [];
		staff = (Array.isArray(val(1)) ? val(1) : []).sort((a: any, b: any) => (b.TotalSales || 0) - (a.TotalSales || 0));
		categories = (Array.isArray(val(2)) ? val(2) : []).sort((a: any, b: any) => (b.TotalSales || 0) - (a.TotalSales || 0));
		customers = Array.isArray(val(3)) ? val(3) : [];
		const b = val(4);
		basket = Array.isArray(b) ? b : (b?.items ?? []);
		returns = Array.isArray(val(5)) ? val(5) : [];
		loading = false;
	}
	$effect(() => {
		void from;
		void to;
		void tz;
		void refreshKey;
		load();
	});

	// The heatmap API uses server time; days are Sunday = 0.
	const DAYS = ['Sun', 'Mon', 'Tue', 'Wed', 'Thu', 'Fri', 'Sat'];
	const DAY_NAMES = ['Sunday', 'Monday', 'Tuesday', 'Wednesday', 'Thursday', 'Friday', 'Saturday'];
	const ORDER = [1, 2, 3, 4, 5, 6, 0]; // show Monday first
	const cell = $derived.by(() => {
		const m = new Map<string, number>();
		for (const h of heat) m.set(`${h.DayOfWeek}:${h.HourOfDay}`, h.TotalSales || 0);
		return m;
	});
	const heatMax = $derived(Math.max(1, ...heat.map((h) => h.TotalSales || 0)));
	const activeHours = $derived.by(() => {
		const hours = heat.filter((h) => h.TotalSales > 0).map((h) => h.HourOfDay);
		const lo = Math.min(8, ...hours);
		const hi = Math.max(21, ...hours);
		return Array.from({ length: hi - lo + 1 }, (_, i) => lo + i);
	});
	const peak = $derived(heat.reduce<(typeof heat)[number] | null>((b, h) => (!b || h.TotalSales > b.TotalSales ? h : b), null));
	const hourLabel = (h: number) => new Date(2000, 0, 1, h).toLocaleTimeString($settings.locale || undefined, { hour: 'numeric' });
	const level = (v: number) => (v <= 0 ? 0 : Math.max(0.12, Math.sqrt(v / heatMax)));

	const catTotal = $derived(categories.reduce((s, c) => s + (c.TotalSales || 0), 0));
</script>

<div class="grid gap-5 xl:grid-cols-3">
	<ReportCard
		class="xl:col-span-2"
		title="When you sell"
		subtitle={peak && peak.TotalSales > 0 ? `Busiest: ${DAYS[peak.DayOfWeek]} around ${hourLabel(peak.HourOfDay)}` : 'Sales by weekday and hour'}
		icon={Clock}
		help="Darker cells mean more sales in that hour (valued at current shelf prices). Use it to plan staffing and opening hours."
		{loading}
		empty={!heat.some((h) => h.TotalSales > 0)}
	>
		<div class="hm">
			<div class="hm-grid" style="grid-template-columns: 2.5rem repeat({activeHours.length}, minmax(0, 1fr));">
				<span></span>
				{#each activeHours as h (h)}<span class="hm-hour">{h % 3 === 0 ? hourLabel(h) : ''}</span>{/each}
				{#each ORDER as d (d)}
					<span class="hm-day">{DAYS[d]}</span>
					{#each activeHours as h (h)}
						{@const v = cell.get(`${d}:${h}`) ?? 0}
						<button
							type="button"
							class="hm-cell"
							style="--a:{level(v)}"
							title="{DAYS[d]} {hourLabel(h)}: {money(v)}"
							aria-label="{DAYS[d]} {hourLabel(h)}: {money(v)}"
							disabled={v <= 0}
							onclick={() => openDrill({ kind: 'orders', title: `${DAY_NAMES[d]}s around ${hourLabel(h)}`, subtitle: 'Orders in this hour, across the period', filters: { dow: d, hour: h } })}
						></button>
					{/each}
				{/each}
			</div>
			<div class="mt-3 flex items-center justify-end gap-2 text-xs text-muted-foreground">
				Less
				{#each [0, 0.25, 0.5, 0.75, 1] as a (a)}<span class="hm-cell hm-key" style="--a:{a}"></span>{/each}
				More
			</div>
		</div>
	</ReportCard>

	<ReportCard title="Staff" subtitle="Sales by cashier" icon={UserRound} {loading} empty={!staff.length}>
		<BarList
			rows={staff.map((s) => ({
				label: s.Username || s.EmployeeName || 'Unknown',
				value: s.TotalSales || 0,
				display: money(s.TotalSales || 0),
				sub: `${s.TotalOrders || 0} orders · ${money((s.TotalSales || 0) / Math.max(1, s.TotalOrders || 0))} avg`,
				onclick: () => openDrill({ kind: 'orders', title: `Sales by ${s.Username || 'cashier'}`, subtitle: 'Orders this person rang up', filters: { userId: s.UserID } })
			}))}
		/>
	</ReportCard>

	<ReportCard class="xl:col-span-2" title="Categories" subtitle="Revenue, margin and share" icon={Shapes} {loading} empty={!categories.length}>
		{#snippet actions()}
			{#if categories.length}
				<button type="button" class="rpt-csv" onclick={() => downloadCsv(`categories-${from}-to-${to}`, categories.map((c) => ({ Category: c.CategoryName, Revenue: c.TotalSales, Cost: c.TotalCost, 'Gross margin': c.GrossMargin, 'Margin %': Number(c.MarginPercent?.toFixed?.(2) ?? 0), Items: c.ItemCount })))}><Download class="h-3.5 w-3.5" /> CSV</button>
			{/if}
		{/snippet}
		<div class="overflow-x-auto">
			<table class="rpt-t">
				<thead><tr><th>Category</th><th class="text-right">Revenue</th><th class="text-right">Gross margin</th><th class="text-right">Margin</th><th class="w-1/4">Share</th></tr></thead>
				<tbody>
					{#each categories as cat (cat.CategoryID)}
						{@const share = catTotal ? ((cat.TotalSales || 0) / catTotal) * 100 : 0}
						<tr class="rpt-click" use:clickable onclick={() => openDrill({ kind: 'orders', title: cat.CategoryName || 'Uncategorised', subtitle: 'Orders with products from this category', filters: { categoryId: cat.CategoryID } })}>
							<td class="font-medium">{cat.CategoryName || 'Uncategorised'}</td>
							<td class="num-mono text-right">{money(cat.TotalSales || 0)}</td>
							<td class="num-mono text-right">{money(cat.GrossMargin || 0)}</td>
							<td class="num-mono text-right" class:text-warning={(cat.MarginPercent || 0) < 15}>{(cat.MarginPercent || 0).toFixed(1)}%</td>
							<td><div class="flex items-center gap-2"><div class="h-1.5 flex-1 overflow-hidden rounded-full bg-muted"><div class="h-full rounded-full bg-primary" style="width:{share}%"></div></div><span class="num-mono w-9 text-right text-xs text-muted-foreground">{share.toFixed(0)}%</span></div></td>
						</tr>
					{/each}
				</tbody>
			</table>
		</div>
	</ReportCard>

	<ReportCard title="Bought together" subtitle="Pairs that appear in the same basket" icon={Link2} help="Place these near each other or bundle them in a promotion." {loading} empty={!basket.length}>
		<ul class="divide-y divide-border/60">
			{#each basket.slice(0, 8) as pair, i (i)}
				<li>
					<button type="button" class="rpt-li" onclick={() => openDrill({ kind: 'orders', title: `${pair.ProductAName} + ${pair.ProductBName}`, subtitle: 'Orders that had both', filters: { productId: pair.ProductA, withProductId: pair.ProductB } })}>
					<span class="min-w-0 flex-1 text-sm">
						<span class="font-medium">{pair.ProductAName}</span>
						<span class="text-muted-foreground"> + </span>
						<span class="font-medium">{pair.ProductBName}</span>
					</span>
					<span class="rpt-pill">{pair.Frequency}×</span>
					</button>
				</li>
			{/each}
		</ul>
	</ReportCard>

	<ReportCard class="xl:col-span-2" title="Top customers" subtitle="Net of refunds" icon={Crown} {loading} empty={!customers.length} emptyText="No sales to customers with a profile in this period.">
		<div class="overflow-x-auto">
			<table class="rpt-t">
				<thead><tr><th>Customer</th><th class="text-right">Orders</th><th class="text-right">Spent</th><th class="text-right">Refunded</th><th class="text-right">Last visit</th></tr></thead>
				<tbody>
					{#each customers.slice(0, 10) as cu (cu.UserID)}
						<tr class="rpt-click" use:clickable onclick={() => openDrill({ kind: 'orders', title: cu.FullName || cu.Username, subtitle: 'This customer’s orders in the period', filters: { customerId: cu.UserID }, link: { label: 'Open customer profile', href: `/crm?view=customers&id=${cu.UserID}` } })}>
							<td class="font-medium">{cu.FullName || cu.Username}</td>
							<td class="num-mono text-right">{cu.OrderCount}</td>
							<td class="num-mono text-right font-semibold">{money(cu.NetRevenue ?? cu.TotalSpent)}</td>
							<td class="num-mono text-right text-muted-foreground">{cu.TotalRefunded ? money(cu.TotalRefunded) : '—'}</td>
							<td class="text-right text-muted-foreground">{cu.DaysSinceLastOrder === 0 ? 'Today' : `${cu.DaysSinceLastOrder} days ago`}</td>
						</tr>
					{/each}
				</tbody>
			</table>
		</div>
	</ReportCard>

	<ReportCard title="Returns" subtitle="Most returned products" icon={Undo2} {loading} empty={!returns.length} emptyText="No returns in this period.">
		<BarList
			rows={returns.slice(0, 8).map((r) => ({
				label: r.ProductName,
				value: r.ReturnCount,
				display: `${r.ReturnCount}`,
				sub: [r.ReturnRate ? `${(r.ReturnRate * (r.ReturnRate <= 1 ? 100 : 1)).toFixed(1)}% return rate` : '', r.Reason].filter(Boolean).join(' · '),
				tone: 'warning',
				href: `/products/${r.ProductID}?tab=performance`
			}))}
		/>
	</ReportCard>
</div>

<style>
	.hm {
		padding: 1rem 1.25rem 1.125rem;
		overflow-x: auto;
	}
	.hm-grid {
		display: grid;
		gap: 3px;
		min-width: 34rem;
	}
	.hm-hour {
		font-size: 0.625rem;
		color: hsl(var(--muted-foreground));
		white-space: nowrap;
	}
	.hm-day {
		display: flex;
		align-items: center;
		font-size: 0.6875rem;
		font-weight: 500;
		color: hsl(var(--muted-foreground));
	}
	.hm-cell {
		aspect-ratio: 1.35;
		border-radius: 4px;
		background: color-mix(in srgb, hsl(var(--primary)) calc(var(--a) * 100%), hsl(var(--muted)));
		transition: transform 120ms ease-out;
	}
	.hm-cell:hover:not(:disabled) {
		transform: scale(1.12);
		cursor: pointer;
		box-shadow: 0 0 0 2px hsl(var(--ring) / 0.5);
	}
	.hm-cell:disabled {
		cursor: default;
	}
	.hm-key {
		width: 0.875rem;
		aspect-ratio: 1;
	}
</style>
