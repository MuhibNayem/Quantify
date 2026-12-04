<script lang="ts">
	import api from '$lib/api';
	import { reportsApi } from '$lib/api/resources';
	import { formatCurrency } from '$lib/utils';
	import { settings } from '$lib/stores/settings';
	import {
		Wallet,
		TrendingUp,
		ShoppingBag,
		Receipt,
		Users,
		Package,
		LineChart,
		CreditCard,
		Trophy,
		Lightbulb,
		ArrowRight,
		Download
	} from 'lucide-svelte';
	import KpiTile from './KpiTile.svelte';
	import ReportCard from './ReportCard.svelte';
	import TrendChart from './TrendChart.svelte';
	import BarList from './BarList.svelte';
	import { eachDay, rangeParams } from '$lib/analytics/range';
	import { downloadCsv } from '$lib/analytics/csv';
	import { openDrill } from './drill';

	let { from, to, tz, refreshKey = 0 }: { from: string; to: string; tz: string; refreshKey?: number } = $props();

	type Totals = {
		revenue: number;
		cost: number;
		grossProfit: number;
		marginPercent: number;
		orders: number;
		units: number;
		customers: number;
		avgOrderValue: number;
		discounts: number;
		tax: number;
	};
	type Overview = {
		current: Totals;
		previous: Totals;
		series: { date: string; revenue: number; profit: number; orders: number }[];
		topProducts: { productId: number; name: string; sku: string; units: number; revenue: number; profit: number }[];
		payments: { method: string; amount: number; count: number }[];
	};

	let loading = $state(true);
	let error = $state('');
	let data = $state<Overview | null>(null);
	let signals = $state<{ deadValue: number; deadCount: number; shrinkValue: number; variance: number; varianceSessions: number }>({
		deadValue: 0,
		deadCount: 0,
		shrinkValue: 0,
		variance: 0,
		varianceSessions: 0
	});

	const money = $derived.by(() => {
		void $settings;
		return (n: number) => formatCurrency(n ?? 0);
	});
	const num = (n: number) => new Intl.NumberFormat($settings.locale || undefined, { maximumFractionDigits: 1 }).format(n ?? 0);

	let seq = 0;
	async function load() {
		const id = ++seq;
		loading = true;
		error = '';
		const params = rangeParams(from, to, tz);
		const [ov, dead, shrink, cash] = await Promise.allSettled([
			api.get<Overview>('/reports/overview', { params: { ...params, timezone: tz } }).then((r) => r.data),
			reportsApi.deadStock(),
			reportsApi.shrinkage(params),
			reportsApi.cashReconciliation(params)
		]);
		if (id !== seq) return;
		if (ov.status === 'fulfilled') data = ov.value;
		else {
			data = null;
			error = (ov.reason as any)?.response?.status === 403 ? 'You do not have access to sales reports.' : 'Could not load the overview.';
		}
		const deadRows = dead.status === 'fulfilled' && Array.isArray(dead.value) ? dead.value : [];
		const shrinkRows = shrink.status === 'fulfilled' && Array.isArray(shrink.value) ? shrink.value : [];
		const cashRows = cash.status === 'fulfilled' && Array.isArray(cash.value) ? cash.value : [];
		const varianceRows = cashRows.filter((c: any) => c.Status !== 'OPEN' && Math.abs(Number(c.Variance) || 0) >= 0.01);
		signals = {
			deadValue: deadRows.reduce((s: number, r: any) => s + (Number(r.Value) || 0), 0),
			deadCount: deadRows.length,
			shrinkValue: shrinkRows.reduce((s: number, r: any) => s + (Number(r.LostValue) || 0), 0),
			variance: varianceRows.reduce((s: number, r: any) => s + (Number(r.Variance) || 0), 0),
			varianceSessions: varianceRows.length
		};
		loading = false;
	}

	$effect(() => {
		void from;
		void to;
		void tz;
		void refreshKey;
		load();
	});

	// Zero-fill missing days so the chart shows quiet days honestly.
	const series = $derived.by(() => {
		if (!data) return [];
		const byDay = new Map(data.series.map((p) => [p.date, p]));
		return eachDay(from, to).map((d) => byDay.get(d) ?? { date: d, revenue: 0, profit: 0, orders: 0 });
	});
	const best = $derived(series.reduce<(typeof series)[number] | null>((b, p) => (!b || p.revenue > b.revenue ? p : b), null));
	const c = $derived(data?.current);
	const p = $derived(data?.previous);

	const periodOrders = (title: string, filters = {}) =>
		openDrill({ kind: 'orders', title, subtitle: 'Orders in the selected period', filters });
	const fmtDay = (d: string) =>
		new Date(d + 'T00:00:00').toLocaleDateString($settings.locale || undefined, { weekday: 'long', day: 'numeric', month: 'long' });

	const methodLabel = (m: string) =>
		({ cash: 'Cash', card: 'Card', mobile: 'Mobile money', bkash: 'bKash', nagad: 'Nagad', credit: 'Store credit', loyalty: 'Loyalty points', bank: 'Bank transfer' })[
			m?.toLowerCase()
		] ?? (m ? m.charAt(0).toUpperCase() + m.slice(1).replace(/_/g, ' ') : 'Other');
	const paymentTotal = $derived((data?.payments ?? []).reduce((s, r) => s + r.amount, 0));

	const insights = $derived.by(() => {
		const out: { tone: 'warning' | 'danger' | 'info' | 'success'; title: string; detail: string; href: string }[] = [];
		if (!c) return out;
		if (c.revenue > 0 && c.marginPercent < 15)
			out.push({ tone: 'warning', title: `Gross margin is ${c.marginPercent.toFixed(1)}%`, detail: 'Below 15%. Check discounts and cost prices on your best sellers.', href: '/reports?view=financial' });
		if (signals.deadCount)
			out.push({ tone: 'warning', title: `${money(signals.deadValue)} tied up in slow stock`, detail: `${signals.deadCount} product${signals.deadCount === 1 ? ' has' : 's have'} not sold recently.`, href: '/reports?view=inventory' });
		if (signals.shrinkValue > 0)
			out.push({ tone: 'danger', title: `${money(signals.shrinkValue)} lost to shrinkage`, detail: 'Damage, theft, samples and write-offs this period.', href: '/reports?view=inventory' });
		if (signals.varianceSessions)
			out.push({ tone: 'danger', title: `Cash drawer off by ${money(signals.variance)}`, detail: `${signals.varianceSessions} closed session${signals.varianceSessions === 1 ? '' : 's'} didn't balance.`, href: '/reports?view=financial' });
		if (c.discounts > 0 && c.revenue > 0)
			out.push({ tone: 'info', title: `${money(c.discounts)} given in discounts`, detail: `${((c.discounts / (c.revenue + c.discounts)) * 100).toFixed(1)}% of gross sales.`, href: '/reports?view=financial' });
		if (best && best.revenue > 0)
			out.push({ tone: 'success', title: `Best day: ${new Date(best.date + 'T00:00:00').toLocaleDateString(undefined, { weekday: 'long', day: 'numeric', month: 'short' })}`, detail: `${money(best.revenue)} from ${best.orders} order${best.orders === 1 ? '' : 's'}.`, href: '/reports?view=sales' });
		return out;
	});
</script>

{#if error}
	<div class="panel p-8 text-center text-sm text-muted-foreground">{error}</div>
{:else}
	<div class="space-y-5">
		<div class="grid grid-cols-2 gap-3 md:grid-cols-3 min-[1700px]:grid-cols-6">
			<KpiTile label="Revenue" onclick={() => periodOrders('Revenue')} icon={Wallet} value={money(c?.revenue ?? 0)} current={c?.revenue} previous={p?.revenue} {loading} />
			<KpiTile label="Gross profit" onclick={() => periodOrders('Gross profit')} icon={TrendingUp} value={money(c?.grossProfit ?? 0)} sub={c ? `${c.marginPercent.toFixed(1)}% margin` : ''} current={c?.grossProfit} previous={p?.grossProfit} {loading} />
			<KpiTile label="Orders" onclick={() => periodOrders('Orders')} icon={Receipt} value={num(c?.orders ?? 0)} current={c?.orders} previous={p?.orders} {loading} />
			<KpiTile label="Average basket" onclick={() => periodOrders('Average basket')} icon={ShoppingBag} value={money(c?.avgOrderValue ?? 0)} current={c?.avgOrderValue} previous={p?.avgOrderValue} {loading} />
			<KpiTile label="Items sold" onclick={() => periodOrders('Items sold')} icon={Package} value={num(c?.units ?? 0)} current={c?.units} previous={p?.units} {loading} />
			<KpiTile label="Known customers" onclick={() => periodOrders('Orders from known customers', { hasCustomer: true })} icon={Users} value={num(c?.customers ?? 0)} sub="With a customer profile" current={c?.customers} previous={p?.customers} {loading} />
		</div>

		<div class="grid gap-5 xl:grid-cols-3">
			<ReportCard
				class="xl:col-span-2"
				title="Revenue & profit"
				subtitle="Daily, in your business timezone"
				icon={LineChart}
				{loading}
				empty={!series.some((s) => s.revenue > 0)}
				emptyText="No sales in this period yet."
			>
				{#snippet actions()}
					<div class="flex items-center gap-3 text-xs text-muted-foreground">
						<span class="inline-flex items-center gap-1.5"><span class="h-2.5 w-2.5 rounded-sm bg-primary/80"></span>Revenue</span>
						<span class="inline-flex items-center gap-1.5"><span class="h-0.5 w-3 rounded bg-success"></span>Gross profit</span>
					</div>
				{/snippet}
				<TrendChart
					points={series}
					format={money}
					locale={$settings.locale || undefined}
					onselect={(d) => openDrill({ kind: 'orders', title: fmtDay(d), subtitle: 'Orders on this day', from: d, to: d })}
				/>
			</ReportCard>

			<ReportCard title="How customers paid" subtitle="Share of money collected" icon={CreditCard} {loading} empty={!data?.payments.length}>
				<ul class="space-y-1 p-3">
					{#each data?.payments ?? [] as pm (pm.method)}
						{@const share = paymentTotal ? (pm.amount / paymentTotal) * 100 : 0}
						<li>
							<button
								type="button"
								class="pm-row"
								onclick={() => openDrill({ kind: 'orders', title: `Paid by ${methodLabel(pm.method)}`, subtitle: 'Orders that used this payment method', filters: { paymentMethod: pm.method } })}
							>
							<div class="flex items-baseline justify-between gap-3 text-sm">
								<span class="font-medium">{methodLabel(pm.method)}</span>
								<span class="num-mono font-semibold">{money(pm.amount)}</span>
							</div>
							<div class="mt-1.5 flex items-center gap-2">
								<div class="h-2 flex-1 overflow-hidden rounded-full bg-muted"><div class="h-full rounded-full bg-primary" style="width:{share}%"></div></div>
								<span class="num-mono w-10 text-right text-xs text-muted-foreground">{share.toFixed(0)}%</span>
							</div>
							<p class="mt-0.5 text-xs text-muted-foreground">{pm.count} payment{pm.count === 1 ? '' : 's'}</p>
							</button>
						</li>
					{/each}
				</ul>
			</ReportCard>
		</div>

		<div class="grid gap-5 xl:grid-cols-3">
			<ReportCard
				class="xl:col-span-2"
				title="Top products"
				subtitle="By revenue this period"
				icon={Trophy}
				{loading}
				empty={!data?.topProducts.length}
			>
				{#snippet actions()}
					{#if data?.topProducts.length}
						<button
							type="button"
							class="inline-flex items-center gap-1 text-xs font-medium text-primary hover:underline"
							onclick={() =>
								downloadCsv(`top-products-${from}-to-${to}`, (data?.topProducts ?? []).map((t) => ({ Product: t.name, SKU: t.sku, Units: t.units, Revenue: t.revenue, 'Gross profit': t.profit })))}
						>
							<Download class="h-3.5 w-3.5" /> CSV
						</button>
					{/if}
				{/snippet}
				<BarList
					rows={(data?.topProducts ?? []).map((t) => ({
						label: t.name,
						value: t.revenue,
						display: money(t.revenue),
						sub: `${num(t.units)} sold · ${money(t.profit)} profit · ${t.revenue ? ((t.profit / t.revenue) * 100).toFixed(0) : 0}% margin`,
						tone: t.revenue && t.profit / t.revenue < 0.1 ? 'warning' : 'primary',
						onclick: () =>
							openDrill({
								kind: 'orders',
								title: t.name,
								subtitle: `SKU ${t.sku} · orders that included this product`,
								filters: { productId: t.productId },
								link: { label: 'Sales performance', href: `/products/${encodeURIComponent(t.sku || String(t.productId))}?tab=performance` }
							})
					}))}
				/>
			</ReportCard>

			<ReportCard title="Worth a look" subtitle="Things that changed or need attention" icon={Lightbulb} {loading} empty={!insights.length} emptyText="Nothing unusual this period.">
				<ul class="divide-y divide-border/60">
					{#each insights as it (it.title)}
						<li>
							<a href={it.href} class="ins" data-tone={it.tone}>
								<span class="ins-dot"></span>
								<span class="min-w-0 flex-1">
									<span class="block text-sm font-medium text-foreground">{it.title}</span>
									<span class="block text-xs text-muted-foreground">{it.detail}</span>
								</span>
								<ArrowRight class="h-4 w-4 shrink-0 text-muted-foreground" />
							</a>
						</li>
					{/each}
				</ul>
			</ReportCard>
		</div>
	</div>
{/if}

<style>
	.pm-row {
		display: block;
		width: 100%;
		padding: 0.625rem 0.75rem;
		border-radius: var(--radius-md);
		text-align: left;
	}
	.pm-row:hover {
		background: hsl(var(--muted) / 0.5);
	}
	.ins {
		display: flex;
		align-items: center;
		gap: 0.75rem;
		padding: 0.875rem 1.25rem;
	}
	.ins:hover {
		background: hsl(var(--muted) / 0.45);
	}
	.ins-dot {
		width: 0.5rem;
		height: 0.5rem;
		flex: none;
		border-radius: 999px;
		background: hsl(var(--info));
	}
	[data-tone='warning'] .ins-dot {
		background: hsl(var(--warning));
	}
	[data-tone='danger'] .ins-dot {
		background: hsl(var(--destructive));
	}
	[data-tone='success'] .ins-dot {
		background: hsl(var(--success));
	}
</style>
