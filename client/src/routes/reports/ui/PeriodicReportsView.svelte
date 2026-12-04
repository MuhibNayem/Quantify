<!-- Analytics → Scheduled reports: history of daily / weekly / monthly sales &
     purchase reports, each opened exactly as it was sent. -->
<script lang="ts">
	import { page } from '$app/stores';
	import { goto } from '$app/navigation';
	import api from '$lib/api';
	import { toast } from 'svelte-sonner';
	import { formatCurrency } from '$lib/utils';
	import { settings } from '$lib/stores/settings';
	import { auth } from '$lib/stores/auth';
	import { CalendarClock, Send, Settings2, Loader2, ArrowUpRight, ArrowDownRight, Minus, Mail, Bell, ShoppingCart, Truck } from 'lucide-svelte';

	type Item = { ID: number; Frequency: string; Label: string; PeriodStart: string; PeriodEnd: string; Trigger: string; DeliveredVia: string; SentAt: string | null };
	type Named = { name: string; quantity: number; amount: number };
	type Totals = { revenue: number; cost: number; grossProfit: number; marginPercent: number; orders: number; units: number; avgOrderValue: number; discounts: number; tax: number };
	type Purchases = { receivedValue: number; receivedUnits: number; receipts: number; posPlaced: number; poValue: number };
	type Data = {
		label: string;
		frequency: string;
		start: string;
		end: string;
		sales: Totals;
		prevSales: Totals;
		purchases: Purchases;
		prevPurchases: Purchases;
		topProducts: Named[];
		purchasedProducts: Named[];
		payments: Named[];
		lowStock: number;
		outOfStock: number;
	};

	let list = $state<Item[]>([]);
	let loadingList = $state(true);
	let data = $state<Data | null>(null);
	let meta = $state<Item | null>(null);
	let loadingReport = $state(false);
	let sending = $state(false);
	const canManage = auth.hasPermission('settings.manage');

	const selected = $derived(Number($page.url.searchParams.get('report')) || 0);
	const money = $derived.by(() => {
		void $settings;
		return (n: number) => formatCurrency(n ?? 0);
	});
	const num = (n: number) => new Intl.NumberFormat($settings.locale || undefined, { maximumFractionDigits: 2 }).format(n ?? 0);

	async function loadList() {
		loadingList = true;
		try {
			list = (await api.get<Item[]>('/reports/periodic')).data;
			if (!selected && list.length) open(list[0].ID);
		} catch {
			list = [];
		} finally {
			loadingList = false;
		}
	}
	$effect(() => {
		void loadList();
	});

	let seq = 0;
	$effect(() => {
		const id = selected;
		if (!id) return;
		const s = ++seq;
		loadingReport = true;
		api
			.get(`/reports/periodic/${id}`)
			.then((r) => {
				if (s !== seq) return;
				meta = r.data.report;
				data = r.data.data;
			})
			.catch(() => {
				if (s === seq) toast.error('Could not open that report');
			})
			.finally(() => {
				if (s === seq) loadingReport = false;
			});
	});

	function open(id: number) {
		const url = new URL($page.url);
		url.searchParams.set('report', String(id));
		goto(url, { replaceState: true, noScroll: true, keepFocus: true });
	}

	async function sendNow(frequency: string) {
		sending = true;
		try {
			const r = await api.post('/reports/periodic/send-now', { frequency });
			toast.success('Report generated', { description: r.data.DeliveredVia ? `Sent via ${r.data.DeliveredVia}` : 'Saved. No delivery channel is turned on.' });
			await loadList();
			open(r.data.ID);
		} catch (e: any) {
			toast.error('Could not generate the report', { description: e?.response?.data?.error });
		} finally {
			sending = false;
		}
	}

	const change = (cur: number, prev: number) => {
		if (!prev) return { text: cur ? 'new' : 'no change', dir: cur ? 1 : 0 };
		const p = ((cur - prev) / Math.abs(prev)) * 100;
		return { text: `${Math.abs(p).toFixed(1)}%`, dir: Math.abs(p) < 0.5 ? 0 : p > 0 ? 1 : -1 };
	};
	const PAY: Record<string, string> = { cash: 'Cash', card: 'Card', bkash: 'bKash', nagad: 'Nagad', bank: 'Bank transfer', credit: 'Store credit', advance: 'Advance', split: 'Split payment', loyalty: 'Loyalty points' };
	const itemName = (block: string, name: string) => (block === 'Payments' ? PAY[name?.toLowerCase()] ?? name : name);
	const freqLabel = (f: string) => ({ daily: 'Daily', weekly: 'Weekly', monthly: 'Monthly' })[f] ?? f;
</script>

<div class="pr-grid">
	<aside class="panel overflow-hidden">
		<header class="pr-head">
			<CalendarClock class="h-4 w-4 text-primary" />
			<h3>Report history</h3>
			{#if canManage}<a href="/settings?view=reports" class="ml-auto inline-flex items-center gap-1 text-xs text-primary hover:underline"><Settings2 class="h-3.5 w-3.5" /> Schedule</a>{/if}
		</header>
		{#if canManage}
			<div class="flex flex-wrap gap-1.5 border-b border-border/60 px-4 py-3">
				<span class="w-full text-xs text-muted-foreground">Send one now for the last:</span>
				{#each ['daily', 'weekly', 'monthly'] as f (f)}
					<button type="button" class="pr-chip" disabled={sending} onclick={() => sendNow(f)}>
						{#if sending}<Loader2 class="h-3 w-3 animate-spin" />{:else}<Send class="h-3 w-3" />{/if}
						{f === 'daily' ? 'Day' : f === 'weekly' ? 'Week' : 'Month'}
					</button>
				{/each}
			</div>
		{/if}
		{#if loadingList}
			<div class="flex items-center justify-center gap-2 py-10 text-sm text-muted-foreground"><Loader2 class="h-4 w-4 animate-spin" /> Loading…</div>
		{:else if !list.length}
			<p class="px-5 py-10 text-center text-sm text-muted-foreground">No reports yet. Turn on scheduled reports in Settings, or send one now.</p>
		{:else}
			<ul class="max-h-[36rem] overflow-y-auto">
				{#each list as r (r.ID)}
					<li>
						<button type="button" class="pr-item" class:pr-on={selected === r.ID} onclick={() => open(r.ID)}>
							<span class="pr-badge" data-f={r.Frequency}>{freqLabel(r.Frequency)}</span>
							<span class="min-w-0 flex-1">
								<span class="block truncate text-sm font-medium">{r.Label}</span>
								<span class="block truncate text-xs text-muted-foreground">
									{r.SentAt ? new Date(r.SentAt).toLocaleString($settings.locale || undefined, { day: 'numeric', month: 'short', hour: 'numeric', minute: '2-digit' }) : '—'} · {r.Trigger === 'manual' ? 'sent manually' : 'scheduled'}
								</span>
							</span>
						</button>
					</li>
				{/each}
			</ul>
		{/if}
	</aside>

	<section class="min-w-0">
		{#if loadingReport && !data}
			<div class="panel flex items-center justify-center gap-2 py-24 text-sm text-muted-foreground"><Loader2 class="h-4 w-4 animate-spin" /> Opening report…</div>
		{:else if data && meta}
			{@const rev = change(data.sales.revenue, data.prevSales.revenue)}
			{@const gp = change(data.sales.grossProfit, data.prevSales.grossProfit)}
			{@const ord = change(data.sales.orders, data.prevSales.orders)}
			{@const pur = change(data.purchases.receivedValue, data.prevPurchases.receivedValue)}
			<div class="space-y-5">
				<div class="panel pr-hero">
					<p class="text-xs font-semibold tracking-wider text-primary uppercase">{freqLabel(data.frequency)} sales & purchase report</p>
					<h2 class="mt-1 text-xl font-semibold">{data.label}</h2>
					<p class="mt-2 flex flex-wrap items-center gap-x-4 gap-y-1 text-xs text-muted-foreground">
						{#each (meta.DeliveredVia || 'not delivered').split('; ') as d (d)}
							<span class="inline-flex items-center gap-1">{#if d.startsWith('email')}<Mail class="h-3.5 w-3.5" />{:else}<Bell class="h-3.5 w-3.5" />{/if}{d}</span>
						{/each}
						<a class="text-primary hover:underline" href="/reports?view=overview&from={data.start.slice(0, 10)}&to={new Date(new Date(data.end).getTime() - 1).toISOString().slice(0, 10)}">Explore this period →</a>
					</p>
				</div>

				<div class="grid gap-5 xl:grid-cols-2">
					<div class="panel overflow-hidden">
						<header class="pr-head"><ShoppingCart class="h-4 w-4 text-primary" /><h3>Sales</h3></header>
						<dl class="pr-stats">
							{#each [['Revenue', money(data.sales.revenue), rev], ['Gross profit', money(data.sales.grossProfit), gp, `${data.sales.marginPercent.toFixed(1)}% margin`], ['Orders', num(data.sales.orders), ord, `avg basket ${money(data.sales.avgOrderValue)}`], ['Items sold', num(data.sales.units), change(data.sales.units, data.prevSales.units)]] as row (row[0])}
								{@const ch = row[2] as { text: string; dir: number }}
								<div>
									<dt>{row[0]}</dt>
									<dd class="num-mono">{row[1]}</dd>
									<p class="pr-ch" data-dir={ch.dir}>
										{#if ch.dir > 0}<ArrowUpRight class="h-3 w-3" />{:else if ch.dir < 0}<ArrowDownRight class="h-3 w-3" />{:else}<Minus class="h-3 w-3" />{/if}
										{ch.text} <span class="text-muted-foreground">vs previous</span>
									</p>
									{#if row[3]}<p class="text-xs text-muted-foreground">{row[3]}</p>{/if}
								</div>
							{/each}
						</dl>
					</div>
					<div class="panel overflow-hidden">
						<header class="pr-head"><Truck class="h-4 w-4 text-primary" /><h3>Purchases</h3></header>
						<dl class="pr-stats">
							<div>
								<dt>Stock received</dt>
								<dd class="num-mono">{money(data.purchases.receivedValue)}</dd>
								<p class="pr-ch" data-dir={pur.dir}>{#if pur.dir > 0}<ArrowUpRight class="h-3 w-3" />{:else if pur.dir < 0}<ArrowDownRight class="h-3 w-3" />{:else}<Minus class="h-3 w-3" />{/if}{pur.text} <span class="text-muted-foreground">vs previous</span></p>
								<p class="text-xs text-muted-foreground">{num(data.purchases.receivedUnits)} units in {data.purchases.receipts} receipt{data.purchases.receipts === 1 ? '' : 's'}</p>
							</div>
							<div>
								<dt>Purchase orders placed</dt>
								<dd class="num-mono">{data.purchases.posPlaced}</dd>
								<p class="text-xs text-muted-foreground">worth {money(data.purchases.poValue)}</p>
							</div>
							<div>
								<dt>Low on stock now</dt>
								<dd class="num-mono">{data.lowStock}</dd>
								<p class="text-xs text-muted-foreground"><a href="/alerts?view=live" class="text-primary hover:underline">See alerts</a></p>
							</div>
							<div>
								<dt>Out of stock now</dt>
								<dd class="num-mono" class:text-destructive={data.outOfStock > 0}>{data.outOfStock}</dd>
							</div>
						</dl>
					</div>
				</div>

				<div class="grid gap-5 xl:grid-cols-3">
					{#each [['Top products', data.topProducts, 'sold'], ['Most purchased', data.purchasedProducts, 'received'], ['Payments', data.payments, 'payments']] as block (block[0])}
						{@const items = block[1] as Named[]}
						<div class="panel overflow-hidden">
							<header class="pr-head"><h3>{block[0]}</h3></header>
							{#if !items.length}
								<p class="px-5 py-8 text-center text-sm text-muted-foreground">None in this period.</p>
							{:else}
								<ul class="divide-y divide-border/60">
									{#each items as it (it.name)}
										<li class="flex items-center justify-between gap-3 px-5 py-2.5 text-sm">
											<span class="min-w-0 break-words">{itemName(block[0] as string, it.name) || '—'}<span class="block text-xs text-muted-foreground">{num(it.quantity)} {block[2]}</span></span>
											<span class="num-mono shrink-0 font-semibold">{money(it.amount)}</span>
										</li>
									{/each}
								</ul>
							{/if}
						</div>
					{/each}
				</div>
			</div>
		{:else if !loadingList}
			<div class="panel flex flex-col items-center gap-2 py-24 text-center">
				<CalendarClock class="h-8 w-8 text-muted-foreground" />
				<p class="text-sm font-medium">Pick a report on the left</p>
			</div>
		{/if}
	</section>
</div>

<style>
	.pr-grid {
		display: grid;
		grid-template-columns: 20rem minmax(0, 1fr);
		gap: 1.25rem;
		align-items: start;
	}
	.pr-head {
		display: flex;
		align-items: center;
		gap: 0.5rem;
		padding: 0.875rem 1.25rem;
		border-bottom: 1px solid hsl(var(--border) / 0.6);
	}
	.pr-head h3 {
		font-size: 0.9375rem;
		font-weight: 600;
	}
	.pr-chip {
		display: inline-flex;
		align-items: center;
		gap: 0.25rem;
		height: 1.75rem;
		padding: 0 0.625rem;
		border-radius: 999px;
		font-size: 0.75rem;
		font-weight: 500;
		color: hsl(var(--primary));
		background: hsl(var(--primary) / 0.1);
	}
	.pr-chip:hover:not(:disabled) {
		background: hsl(var(--primary) / 0.18);
	}
	.pr-item {
		display: flex;
		align-items: center;
		gap: 0.75rem;
		width: 100%;
		padding: 0.75rem 1rem;
		text-align: left;
		border-top: 1px solid hsl(var(--border) / 0.5);
	}
	.pr-item:hover {
		background: hsl(var(--muted) / 0.5);
	}
	.pr-on {
		background: hsl(var(--primary) / 0.07);
		box-shadow: inset 3px 0 0 hsl(var(--primary));
	}
	.pr-badge {
		flex: none;
		width: 4.25rem;
		padding: 0.125rem 0;
		border-radius: 999px;
		font-size: 0.6875rem;
		font-weight: 600;
		text-align: center;
		color: hsl(var(--primary));
		background: hsl(var(--primary) / 0.1);
	}
	.pr-badge[data-f='weekly'] {
		color: hsl(var(--info));
		background: hsl(var(--info) / 0.12);
	}
	.pr-badge[data-f='monthly'] {
		color: hsl(var(--success));
		background: hsl(var(--success) / 0.12);
	}
	.pr-hero {
		padding: 1.25rem 1.5rem;
		background: radial-gradient(120% 140% at 0% 0%, hsl(var(--primary) / 0.08), transparent 60%), hsl(var(--card));
	}
	.pr-stats {
		display: grid;
		grid-template-columns: repeat(2, minmax(0, 1fr));
	}
	.pr-stats > div {
		padding: 1rem 1.25rem;
		border-top: 1px solid hsl(var(--border) / 0.5);
	}
	.pr-stats > div:nth-child(-n + 2) {
		border-top: none;
	}
	.pr-stats > div:nth-child(even) {
		border-left: 1px solid hsl(var(--border) / 0.5);
	}
	.pr-stats dt {
		font-size: 0.75rem;
		color: hsl(var(--muted-foreground));
	}
	.pr-stats dd {
		margin-top: 0.25rem;
		font-size: 1.25rem;
		font-weight: 650;
	}
	.pr-ch {
		display: inline-flex;
		align-items: center;
		gap: 0.25rem;
		margin-top: 0.25rem;
		font-size: 0.75rem;
		font-weight: 600;
		color: hsl(var(--muted-foreground));
	}
	.pr-ch[data-dir='1'] {
		color: hsl(var(--success));
	}
	.pr-ch[data-dir='-1'] {
		color: hsl(var(--destructive));
	}
	@media (max-width: 1100px) {
		.pr-grid {
			grid-template-columns: minmax(0, 1fr);
		}
	}
</style>
