<script lang="ts">
	import { reportsApi } from '$lib/api/resources';
	import { formatCurrency } from '$lib/utils';
	import { settings } from '$lib/stores/settings';
	import { Boxes, Hourglass, Snowflake, ShieldAlert, Truck, RefreshCw, Download } from 'lucide-svelte';
	import KpiTile from './KpiTile.svelte';
	import ReportCard from './ReportCard.svelte';
	import BarList from './BarList.svelte';
	import { rangeParams, daysBetween } from '$lib/analytics/range';
	import { downloadCsv } from '$lib/analytics/csv';
	import './reports.css';
	import { clickable } from './drill';
	import { goto } from '$app/navigation';

	let { from, to, tz, refreshKey = 0 }: { from: string; to: string; tz: string; refreshKey?: number } = $props();

	type AgeRow = { ProductID: number; ProductName: string; SKU: string; AgeDays: number; Quantity: number; Value: number; bucket: string };
	let loading = $state(true);
	let aging = $state<AgeRow[]>([]);
	let dead = $state<any[]>([]);
	let shrink = $state<any[]>([]);
	let suppliers = $state<any[]>([]);
	let turnover = $state<{ inventoryTurnoverRate: number; averageInventoryValue: number; totalCostOfGoodsSold: number } | null>(null);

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
			reportsApi.stockAging(),
			reportsApi.deadStock(),
			reportsApi.shrinkage(params),
			reportsApi.supplierPerformance(params),
			reportsApi.inventoryTurnover({ startDate: params.startDate, endDate: params.endDate })
		]);
		if (id !== seq) return;
		const val = (i: number) => (r[i].status === 'fulfilled' ? (r[i] as PromiseFulfilledResult<any>).value : null);
		const ag = val(0) ?? {};
		aging = Object.entries(ag).flatMap(([bucket, items]) =>
			Array.isArray(items) ? (items as any[]).map((it) => ({ ...it, bucket })) : []
		);
		dead = Array.isArray(val(1)) ? val(1) : [];
		shrink = Array.isArray(val(2)) ? val(2) : [];
		const sp = val(3);
		suppliers = Array.isArray(sp) ? sp : sp ? [sp] : [];
		turnover = val(4);
		loading = false;
	}
	$effect(() => {
		void from;
		void to;
		void tz;
		void refreshKey;
		load();
	});

	const BUCKETS = [
		{ key: '0-30', label: 'Under 30 days', tone: 'fresh' },
		{ key: '31-60', label: '31–60 days', tone: 'ok' },
		{ key: '61-90', label: '61–90 days', tone: 'aging' },
		{ key: '90+', label: 'Over 90 days', tone: 'old' }
	];
	const stockValue = $derived(aging.reduce((s, a) => s + (a.Value || 0), 0));
	const bucketValue = (k: string) => aging.filter((a) => a.bucket === k).reduce((s, a) => s + (a.Value || 0), 0);
	const deadValue = $derived(dead.reduce((s, d) => s + (d.Value || 0), 0));
	const shrinkValue = $derived(shrink.reduce((s, d) => s + (d.LostValue || 0), 0));
	const daysOfCover = $derived.by(() => {
		if (!turnover?.totalCostOfGoodsSold) return null;
		const perDay = turnover.totalCostOfGoodsSold / Math.max(1, daysBetween(from, to));
		return perDay > 0 ? stockValue / perDay : null;
	});
	const reasonLabel = (r: string) => (r || 'Other').replace(/_/g, ' ').toLowerCase().replace(/^\w/, (c) => c.toUpperCase());
</script>

<div class="space-y-5">
	<div class="grid grid-cols-2 gap-3 xl:grid-cols-4">
		<KpiTile href="#stock-age" label="Stock value at cost" icon={Boxes} value={money(stockValue)} sub="{aging.length} products in stock" {loading} />
		<KpiTile
			label="Days of cover"
			icon={RefreshCw}
			value={daysOfCover === null ? '—' : `${Math.round(daysOfCover)} days`}
			sub={turnover ? `Turnover ${turnover.inventoryTurnoverRate.toFixed(2)}× this period` : 'At the current sales pace'}
			{loading}
		/>
		<KpiTile href="#slow-stock" label="Slow-moving stock" icon={Snowflake} value={money(deadValue)} sub="{dead.length} product{dead.length === 1 ? '' : 's'} not selling" {loading} />
		<KpiTile href="#shrinkage" label="Shrinkage" icon={ShieldAlert} value={money(shrinkValue)} sub="Lost, damaged or written off" {loading} />
	</div>

	<div class="grid gap-5 xl:grid-cols-3">
		<ReportCard
			class="xl:col-span-2"
			id="stock-age"
			title="Stock age"
			subtitle="How long current stock has been on the shelf"
			icon={Hourglass}
			help="Older stock ties up cash and risks expiry. Consider promotions for anything over 90 days."
			{loading}
			empty={!aging.length}
			emptyText="No stock on hand."
		>
			{#snippet actions()}
				{#if aging.length}
					<button type="button" class="rpt-csv" onclick={() => downloadCsv('stock-age', aging.map((a) => ({ Product: a.ProductName, SKU: a.SKU, 'Age (days)': a.AgeDays, Quantity: a.Quantity, Value: a.Value, Bucket: a.bucket })))}><Download class="h-3.5 w-3.5" /> CSV</button>
				{/if}
			{/snippet}
			<div class="px-5 pt-5">
				<div class="age-bar" role="img" aria-label="Stock value by age">
					{#each BUCKETS as b (b.key)}
						{@const v = bucketValue(b.key)}
						{#if v > 0}<span data-tone={b.tone} style="flex:{v}" title="{b.label}: {money(v)}"></span>{/if}
					{/each}
				</div>
				<div class="mt-3 grid grid-cols-2 gap-2 sm:grid-cols-4">
					{#each BUCKETS as b (b.key)}
						{@const v = bucketValue(b.key)}
						<div class="age-key" data-tone={b.tone}>
							<span class="age-sw"></span>
							<span class="min-w-0">
								<span class="block text-xs text-muted-foreground">{b.label}</span>
								<span class="num-mono block text-sm font-semibold">{money(v)}</span>
								<span class="block text-xs text-muted-foreground">{stockValue ? ((v / stockValue) * 100).toFixed(0) : 0}% of stock</span>
							</span>
						</div>
					{/each}
				</div>
			</div>
			<div class="mt-4 overflow-x-auto">
				<table class="rpt-t">
					<thead><tr><th>Oldest stock</th><th class="text-right">Age</th><th class="text-right">Qty</th><th class="text-right">Value</th></tr></thead>
					<tbody>
						{#each [...aging].sort((a, b) => b.AgeDays - a.AgeDays).slice(0, 6) as a (a.ProductID + a.bucket)}
							<tr class="rpt-click" use:clickable onclick={() => goto(`/products/${encodeURIComponent(a.SKU || String(a.ProductID))}?tab=stock`)}>
								<td><span class="font-medium">{a.ProductName}</span> <span class="num-mono text-xs text-muted-foreground">{a.SKU}</span></td>
								<td class="num-mono text-right">{a.AgeDays} d</td>
								<td class="num-mono text-right">{a.Quantity}</td>
								<td class="num-mono text-right">{money(a.Value)}</td>
							</tr>
						{/each}
					</tbody>
				</table>
			</div>
		</ReportCard>

		<ReportCard id="shrinkage" title="Shrinkage by product" subtitle="Value lost this period" icon={ShieldAlert} {loading} empty={!shrink.length} emptyText="No losses recorded this period.">
			<BarList
				rows={shrink.slice(0, 8).map((s) => ({
					label: s.ProductName,
					value: s.LostValue || 0,
					display: money(s.LostValue || 0),
					sub: `${s.Quantity ?? s.LostQuantity ?? 0} units · ${reasonLabel(s.Reason)}`,
					tone: 'danger',
					href: `/products/${s.ProductID}?tab=stock`
				}))}
			/>
		</ReportCard>

		<ReportCard
			class="xl:col-span-2"
			id="slow-stock"
			title="Slow-moving stock"
			subtitle="Products with stock that haven't sold recently"
			icon={Snowflake}
			help="Candidates for markdowns, bundles or returning to the supplier."
			{loading}
			empty={!dead.length}
			emptyText="Everything in stock has sold recently."
		>
			<div class="overflow-x-auto">
				<table class="rpt-t">
					<thead><tr><th>Product</th><th class="text-right">Qty</th><th class="text-right">Value</th><th class="text-right">Last sold</th></tr></thead>
					<tbody>
						{#each dead.slice(0, 12) as d (d.ProductID)}
							<tr class="rpt-click" use:clickable onclick={() => goto(`/products/${encodeURIComponent(d.SKU || String(d.ProductID))}?tab=stock`)}>
								<td><span class="font-medium">{d.ProductName}</span> <span class="num-mono text-xs text-muted-foreground">{d.SKU}</span></td>
								<td class="num-mono text-right">{d.Quantity}</td>
								<td class="num-mono text-right">{money(d.Value)}</td>
								<td class="text-right text-muted-foreground">{d.LastSaleDate && !d.LastSaleDate.startsWith('0001') ? `${d.DaysSinceLastSale} days ago` : 'Never'}</td>
							</tr>
						{/each}
					</tbody>
				</table>
			</div>
		</ReportCard>

		<ReportCard title="Suppliers" subtitle="Delivery reliability" icon={Truck} {loading} empty={!suppliers.length} emptyText="No received purchase orders in this period.">
			<ul class="divide-y divide-border/60">
				{#each suppliers as s (s.supplierId ?? s.SupplierID)}
					{@const rate = (s.onTimeDeliveryRate ?? s.OnTimeDeliveryRate ?? 0) * ((s.onTimeDeliveryRate ?? 0) <= 1 ? 100 : 1)}
					<li>
						<a href="/suppliers/{s.supplierId ?? s.SupplierID}" class="rpt-li justify-between">
						<span class="min-w-0">
							<span class="block truncate text-sm font-medium">{s.supplierName ?? s.SupplierName}</span>
							<span class="block text-xs text-muted-foreground">Avg lead time {(s.averageLeadTimeDays ?? s.AverageLeadTimeDays ?? 0).toFixed(1)} days</span>
						</span>
						<span class="rpt-badge" data-tone={rate >= 90 ? 'success' : rate >= 70 ? 'warning' : 'danger'}>{rate.toFixed(0)}% on time</span>
						</a>
					</li>
				{/each}
			</ul>
		</ReportCard>
	</div>
</div>

<style>
	.age-bar {
		display: flex;
		height: 0.875rem;
		gap: 2px;
		overflow: hidden;
		border-radius: 999px;
		background: hsl(var(--muted));
	}
	.age-bar span,
	.age-sw {
		background: hsl(var(--success));
	}
	[data-tone='ok'] .age-sw,
	.age-bar [data-tone='ok'] {
		background: hsl(var(--primary));
	}
	[data-tone='aging'] .age-sw,
	.age-bar [data-tone='aging'] {
		background: hsl(var(--warning));
	}
	[data-tone='old'] .age-sw,
	.age-bar [data-tone='old'] {
		background: hsl(var(--destructive));
	}
	.age-key {
		display: flex;
		gap: 0.5rem;
		padding: 0.5rem 0.625rem;
		border-radius: var(--radius-md);
		background: hsl(var(--muted) / 0.4);
	}
	.age-sw {
		width: 0.25rem;
		flex: none;
		border-radius: 999px;
	}
</style>
