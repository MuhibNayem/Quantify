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

	const moneyParts = $derived.by(() => {
		void $settings;
		return (n: number): { prefix: string; amount: string; full: string } => {
			const full = formatCurrency(n ?? 0);
			const m = full.match(/^([A-Z]{2,4})\s+(.+)$/);
			if (m) return { prefix: m[1], amount: m[2], full };
			return { prefix: '', amount: full, full };
		};
	});

	const change = (cur: number, prev: number) => {
		if (!prev) {
			return {
				text: cur ? 'New' : 'No change',
				title: cur ? 'No activity in previous period' : 'Unchanged from previous period',
				dir: cur ? 1 : 0
			};
		}
		const p = ((cur - prev) / Math.abs(prev)) * 100;
		const exact = `${p >= 0 ? '+' : ''}${p.toLocaleString($settings.locale || undefined, { maximumFractionDigits: 1 })}% vs previous period`;
		const dir = Math.abs(p) < 0.5 ? 0 : p > 0 ? 1 : -1;
		if (dir === 0) return { text: '0%', title: exact, dir: 0 };
		if (Math.abs(p) >= 1000 && prev > 0 && cur > 0) {
			const mult = cur / prev;
			const multText =
				mult >= 100
					? `${Math.round(mult).toLocaleString($settings.locale || undefined)}×`
					: `${mult.toFixed(1)}×`;
			return { text: multText, title: exact, dir };
		}
		const pctText = `${Math.abs(p) >= 100 ? Math.round(Math.abs(p)) : Math.abs(p).toFixed(1)}%`;
		return { text: pctText, title: exact, dir };
	};
	const unitWord = (block: string, qty: number) => {
		if (block === 'Payments') return qty === 1 ? 'payment' : 'payments';
		if (block === 'Top products') return 'sold';
		return 'received';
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

	<section class="pr-main min-w-0">
		{#if loadingReport && !data}
			<div class="panel flex items-center justify-center gap-2 py-24 text-sm text-muted-foreground"><Loader2 class="h-4 w-4 animate-spin" /> Opening report…</div>
		{:else if data && meta}
			{@const rev = change(data.sales.revenue, data.prevSales.revenue)}
			{@const gp = change(data.sales.grossProfit, data.prevSales.grossProfit)}
			{@const ord = change(data.sales.orders, data.prevSales.orders)}
			{@const unitsCh = change(data.sales.units, data.prevSales.units)}
			{@const pur = change(data.purchases.receivedValue, data.prevPurchases.receivedValue)}
			{@const revMoney = moneyParts(data.sales.revenue)}
			{@const gpMoney = moneyParts(data.sales.grossProfit)}
			{@const purMoney = moneyParts(data.purchases.receivedValue)}
			<div class="space-y-5">
				<div class="panel pr-hero">
					<p class="text-xs font-semibold tracking-wider text-primary uppercase">{freqLabel(data.frequency)} sales & purchase report</p>
					<h2 class="mt-1 text-xl font-semibold tracking-tight">{data.label}</h2>
					<p class="mt-2 flex flex-wrap items-center gap-x-4 gap-y-1 text-xs text-muted-foreground">
						{#each (meta.DeliveredVia || 'not delivered').split('; ') as d (d)}
							<span class="inline-flex items-center gap-1">{#if d.startsWith('email')}<Mail class="h-3.5 w-3.5" />{:else}<Bell class="h-3.5 w-3.5" />{/if}{d}</span>
						{/each}
						<a class="font-medium text-primary hover:underline" href="/reports?view=overview&from={data.start.slice(0, 10)}&to={new Date(new Date(data.end).getTime() - 1).toISOString().slice(0, 10)}">Explore this period →</a>
					</p>
				</div>

				<div class="pr-summary-grid">
					<div class="panel pr-card overflow-hidden">
						<header class="pr-head"><ShoppingCart class="h-4 w-4 text-primary" /><h3>Sales</h3></header>
						<dl class="pr-stats">
							<div>
								<dt>Revenue</dt>
								<dd class="pr-val" title={revMoney.full}>
									{#if revMoney.prefix}<span class="pr-cur">{revMoney.prefix}</span>{/if}<span>{revMoney.amount}</span>
								</dd>
								<p class="pr-delta-row">
									<span class="pr-ch" data-dir={rev.dir} title={rev.title}>
										{#if rev.dir > 0}<ArrowUpRight class="h-3 w-3 shrink-0" />{:else if rev.dir < 0}<ArrowDownRight class="h-3 w-3 shrink-0" />{:else}<Minus class="h-3 w-3 shrink-0" />{/if}
										{rev.text}
									</span>
									<span class="pr-prev">vs prev</span>
								</p>
							</div>
							<div>
								<dt>Gross profit</dt>
								<dd class="pr-val" title={gpMoney.full}>
									{#if gpMoney.prefix}<span class="pr-cur">{gpMoney.prefix}</span>{/if}<span>{gpMoney.amount}</span>
								</dd>
								<p class="pr-delta-row">
									<span class="pr-ch" data-dir={gp.dir} title={gp.title}>
										{#if gp.dir > 0}<ArrowUpRight class="h-3 w-3 shrink-0" />{:else if gp.dir < 0}<ArrowDownRight class="h-3 w-3 shrink-0" />{:else}<Minus class="h-3 w-3 shrink-0" />{/if}
										{gp.text}
									</span>
									<span class="pr-prev">vs prev</span>
								</p>
								<p class="pr-sub">{data.sales.marginPercent.toFixed(1)}% margin</p>
							</div>
							<div>
								<dt>Orders</dt>
								<dd class="pr-val">{num(data.sales.orders)}</dd>
								<p class="pr-delta-row">
									<span class="pr-ch" data-dir={ord.dir} title={ord.title}>
										{#if ord.dir > 0}<ArrowUpRight class="h-3 w-3 shrink-0" />{:else if ord.dir < 0}<ArrowDownRight class="h-3 w-3 shrink-0" />{:else}<Minus class="h-3 w-3 shrink-0" />{/if}
										{ord.text}
									</span>
									<span class="pr-prev">vs prev</span>
								</p>
								<p class="pr-sub">avg basket {money(data.sales.avgOrderValue)}</p>
							</div>
							<div>
								<dt>Items sold</dt>
								<dd class="pr-val">{num(data.sales.units)}</dd>
								<p class="pr-delta-row">
									<span class="pr-ch" data-dir={unitsCh.dir} title={unitsCh.title}>
										{#if unitsCh.dir > 0}<ArrowUpRight class="h-3 w-3 shrink-0" />{:else if unitsCh.dir < 0}<ArrowDownRight class="h-3 w-3 shrink-0" />{:else}<Minus class="h-3 w-3 shrink-0" />{/if}
										{unitsCh.text}
									</span>
									<span class="pr-prev">vs prev</span>
								</p>
							</div>
						</dl>
					</div>

					<div class="panel pr-card overflow-hidden">
						<header class="pr-head"><Truck class="h-4 w-4 text-primary" /><h3>Purchases</h3></header>
						<dl class="pr-stats">
							<div>
								<dt>Stock received</dt>
								<dd class="pr-val" title={purMoney.full}>
									{#if purMoney.prefix}<span class="pr-cur">{purMoney.prefix}</span>{/if}<span>{purMoney.amount}</span>
								</dd>
								<p class="pr-delta-row">
									<span class="pr-ch" data-dir={pur.dir} title={pur.title}>
										{#if pur.dir > 0}<ArrowUpRight class="h-3 w-3 shrink-0" />{:else if pur.dir < 0}<ArrowDownRight class="h-3 w-3 shrink-0" />{:else}<Minus class="h-3 w-3 shrink-0" />{/if}
										{pur.text}
									</span>
									<span class="pr-prev">vs prev</span>
								</p>
								<p class="pr-sub">{num(data.purchases.receivedUnits)} units in {data.purchases.receipts} receipt{data.purchases.receipts === 1 ? '' : 's'}</p>
							</div>
							<div>
								<dt>Purchase orders placed</dt>
								<dd class="pr-val">{data.purchases.posPlaced}</dd>
								<p class="pr-sub">worth {money(data.purchases.poValue)}</p>
							</div>
							<div>
								<dt>Low on stock now</dt>
								<dd class="pr-val">{data.lowStock}</dd>
								<p class="pr-sub"><a href="/alerts?view=live" class="font-medium text-primary hover:underline">See alerts →</a></p>
							</div>
							<div>
								<dt>Out of stock now</dt>
								<dd class="pr-val" class:text-destructive={data.outOfStock > 0}>{data.outOfStock}</dd>
							</div>
						</dl>
					</div>
				</div>

				<div class="pr-lists-grid">
					{#each [['Top products', data.topProducts], ['Most purchased', data.purchasedProducts], ['Payments', data.payments]] as block (block[0])}
						{@const items = block[1] as Named[]}
						{@const label = block[0] as string}
						<div class="panel pr-list-card overflow-hidden">
							<header class="pr-head"><h3>{label}</h3></header>
							{#if !items.length}
								<p class="px-5 py-8 text-center text-sm text-muted-foreground">None in this period.</p>
							{:else}
								<ul class="pr-list-ul divide-y divide-border/60">
									{#each items as it (it.name)}
										{@const amt = moneyParts(it.amount)}
										{@const displayName = itemName(label, it.name) || '—'}
										<li class="pr-list-row">
											<span class="pr-list-name" title={displayName}>{displayName}</span>
											<span class="pr-list-qty">{num(it.quantity)} {unitWord(label, it.quantity)}</span>
											<span class="pr-row-amt" title={amt.full}>
												{#if amt.prefix}<span class="pr-row-cur">{amt.prefix}</span>{/if}<span>{amt.amount}</span>
											</span>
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
		grid-template-columns: 18.5rem minmax(0, 1fr);
		gap: 1.25rem;
		align-items: start;
	}
	.pr-main {
		container-type: inline-size;
		container-name: pr-main;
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
	.pr-summary-grid {
		display: grid;
		grid-template-columns: minmax(0, 1fr);
		gap: 1.25rem;
	}
	@container pr-main (min-width: 780px) {
		.pr-summary-grid {
			grid-template-columns: repeat(2, minmax(0, 1fr));
		}
	}
	.pr-lists-grid {
		display: grid;
		grid-template-columns: minmax(0, 1fr);
		gap: 1.25rem;
	}
	@container pr-main (min-width: 580px) and (max-width: 899px) {
		.pr-lists-grid {
			grid-template-columns: repeat(2, minmax(0, 1fr));
		}
		.pr-lists-grid > :nth-child(3) {
			grid-column: 1 / -1;
		}
	}
	@container pr-main (min-width: 900px) {
		.pr-lists-grid {
			grid-template-columns: repeat(3, minmax(0, 1fr));
		}
	}
	.pr-list-card {
		container-type: inline-size;
		container-name: pr-list-card;
		min-width: 0;
	}
	.pr-list-row {
		display: grid;
		grid-template-columns: minmax(0, 1fr) auto;
		grid-template-areas:
			'name amt'
			'qty amt';
		align-items: start;
		column-gap: 0.75rem;
		row-gap: 0.15rem;
		padding: 0.75rem 1rem;
		font-size: 0.875rem;
	}
	.pr-list-name {
		grid-area: name;
		min-width: 0;
		font-weight: 500;
		line-height: 1.35;
		color: hsl(var(--foreground));
		display: -webkit-box;
		-webkit-line-clamp: 2;
		line-clamp: 2;
		-webkit-box-orient: vertical;
		overflow: hidden;
		overflow-wrap: anywhere;
	}
	.pr-list-qty {
		grid-area: qty;
		font-size: 0.75rem;
		color: hsl(var(--muted-foreground));
		white-space: nowrap;
	}
	.pr-list-row .pr-row-amt {
		grid-area: amt;
		justify-self: end;
		align-self: center;
	}
	/* On compact cards (<320px), stack name full-width on row 1 and qty + amount on row 2
	   so even 80-char product names and 10-digit prices never collide or squeeze each other. */
	@container pr-list-card (max-width: 319px) {
		.pr-list-row {
			grid-template-areas:
				'name name'
				'qty amt';
			row-gap: 0.3rem;
		}
		.pr-list-row .pr-row-amt {
			align-self: baseline;
		}
	}
	/* When Payments spans full width in 2-col mode (>=520px wide card), arrange rows in a crisp 2-col grid. */
	@container pr-list-card (min-width: 520px) {
		.pr-list-ul {
			display: grid;
			grid-template-columns: repeat(2, minmax(0, 1fr));
		}
		.pr-list-ul > li {
			border-top: 1px solid hsl(var(--border) / 0.6);
		}
		.pr-list-ul > li:nth-child(-n + 2) {
			border-top: none;
		}
		.pr-list-ul > li:nth-child(even) {
			border-left: 1px solid hsl(var(--border) / 0.6);
		}
	}
	.pr-card {
		container-type: inline-size;
		min-width: 0;
	}
	.pr-stats {
		display: grid;
		grid-template-columns: repeat(2, minmax(0, 1fr));
	}
	.pr-stats > div {
		min-width: 0;
		padding: 1rem 1.125rem;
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
		font-weight: 500;
		color: hsl(var(--muted-foreground));
	}
	.pr-val {
		display: flex;
		align-items: baseline;
		gap: 0.28em;
		margin-top: 0.35rem;
		font-family: var(--font-sans);
		font-variant-numeric: tabular-nums;
		font-size: clamp(1rem, 5.4cqi, 1.375rem);
		font-weight: 700;
		line-height: 1.2;
		letter-spacing: -0.025em;
		color: hsl(var(--foreground));
		white-space: nowrap;
		overflow: hidden;
		text-overflow: ellipsis;
	}
	.pr-cur {
		font-size: 0.68em;
		font-weight: 600;
		letter-spacing: 0.01em;
		color: hsl(var(--muted-foreground));
	}
	.pr-delta-row {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: 0.35rem;
		margin-top: 0.4rem;
		font-size: 0.75rem;
	}
	.pr-ch {
		display: inline-flex;
		align-items: center;
		gap: 0.15rem;
		padding: 0.08rem 0.42rem;
		border-radius: 999px;
		font-size: 0.6875rem;
		font-weight: 600;
		font-variant-numeric: tabular-nums;
		white-space: nowrap;
		color: hsl(var(--muted-foreground));
		background: hsl(var(--muted) / 0.7);
	}
	.pr-ch[data-dir='1'] {
		color: hsl(var(--success));
		background: hsl(var(--success) / 0.12);
	}
	.pr-ch[data-dir='-1'] {
		color: hsl(var(--destructive));
		background: hsl(var(--destructive) / 0.12);
	}
	.pr-prev {
		font-size: 0.6875rem;
		white-space: nowrap;
		color: hsl(var(--muted-foreground));
	}
	.pr-sub {
		margin-top: 0.35rem;
		font-size: 0.75rem;
		color: hsl(var(--muted-foreground));
		white-space: nowrap;
		overflow: hidden;
		text-overflow: ellipsis;
	}
	.pr-row-amt {
		display: inline-flex;
		align-items: baseline;
		gap: 0.25rem;
		font-family: var(--font-sans);
		font-variant-numeric: tabular-nums;
		font-size: 0.8125rem;
		font-weight: 600;
		letter-spacing: -0.015em;
		color: hsl(var(--foreground));
		white-space: nowrap;
	}
	.pr-row-cur {
		font-size: 0.6875rem;
		font-weight: 500;
		color: hsl(var(--muted-foreground));
	}
	@media (max-width: 1100px) {
		.pr-grid {
			grid-template-columns: minmax(0, 1fr);
		}
	}
</style>
