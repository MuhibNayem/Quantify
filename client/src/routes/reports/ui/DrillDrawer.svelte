<!-- Side drawer listing the records behind an analytics figure. -->
<script lang="ts">
	import * as Sheet from '$lib/components/ui/sheet';
	import api from '$lib/api';
	import { formatCurrency } from '$lib/utils';
	import { settings } from '$lib/stores/settings';
	import { ArrowUpRight, Loader2, Receipt, Download } from 'lucide-svelte';
	import { drill } from './drill';
	import { rangeParams } from '$lib/analytics/range';
	import { downloadCsv } from '$lib/analytics/csv';

	let { from, to, tz }: { from: string; to: string; tz: string } = $props();

	type Row = {
		orderId: number;
		orderNumber: string;
		orderDate: string;
		status: string;
		paymentMethod: string;
		cashier: string;
		customer: string;
		orderTotal: number;
		revenue: number;
		units: number;
		profit: number;
		tax: number;
		discount: number;
	};

	let open = $state(false);
	let loading = $state(false);
	let error = $state('');
	let rows = $state<Row[]>([]);
	let totals = $state({ revenue: 0, units: 0, profit: 0, tax: 0 });
	let truncated = $state(false);
	const spec = $derived($drill);

	const money = $derived.by(() => {
		void $settings;
		return (n: number) => formatCurrency(n ?? 0);
	});

	let seq = 0;
	$effect(() => {
		const s = $drill;
		open = !!s;
		if (!s || s.kind !== 'orders') return;
		const id = ++seq;
		loading = true;
		error = '';
		rows = [];
		const params: Record<string, unknown> = { ...rangeParams(s.from ?? from, s.to ?? to, tz), timezone: tz };
		for (const [k, v] of Object.entries(s.filters ?? {})) if (v !== undefined && v !== '') params[k] = v;
		api
			.get('/reports/drill/orders', { params })
			.then((r) => {
				if (id !== seq) return;
				rows = r.data.orders ?? [];
				totals = r.data.totals ?? totals;
				truncated = !!r.data.truncated;
			})
			.catch((e) => {
				if (id === seq) error = e?.response?.data?.error || 'Could not load the orders.';
			})
			.finally(() => {
				if (id === seq) loading = false;
			});
	});

	function onOpenChange(v: boolean) {
		open = v;
		if (!v) drill.set(null);
	}
	const when = (d: string) =>
		new Date(d).toLocaleString($settings.locale || undefined, { day: 'numeric', month: 'short', hour: 'numeric', minute: '2-digit' });
	const scoped = $derived(spec?.kind === 'orders' && !!(spec.filters?.productId || spec.filters?.categoryId));
</script>

<Sheet.Root {open} onOpenChange={onOpenChange}>
	<Sheet.Content side="right" class="w-full gap-0 p-0 sm:max-w-xl">
		{#if spec}
			<div class="dd-head">
				<Sheet.Title class="text-lg font-semibold">{spec.title}</Sheet.Title>
				{#if spec.subtitle}<Sheet.Description class="text-sm text-muted-foreground">{spec.subtitle}</Sheet.Description>{/if}
				{#if spec.link}
					<a href={spec.link.href} class="mt-2 inline-flex items-center gap-1 text-sm font-medium text-primary hover:underline">
						{spec.link.label} <ArrowUpRight class="h-3.5 w-3.5" />
					</a>
				{/if}
			</div>

			{#if spec.kind === 'facts'}
				<dl class="dd-facts">
					{#each spec.facts as f (f.label)}
						<div>
							<dt>{f.label}</dt>
							<dd class="num-mono" class:text-success={f.tone === 'good'} class:text-destructive={f.tone === 'bad'}>{f.value}</dd>
						</div>
					{/each}
				</dl>
			{:else}
				<div class="dd-sum">
					<div><span>Orders</span><strong class="num-mono">{loading ? '…' : rows.length}{truncated ? '+' : ''}</strong></div>
					<div><span>{scoped ? 'Line revenue' : 'Revenue'}</span><strong class="num-mono">{loading ? '…' : money(totals.revenue)}</strong></div>
					<div><span>Gross profit</span><strong class="num-mono">{loading ? '…' : money(totals.profit)}</strong></div>
					<div><span>Units</span><strong class="num-mono">{loading ? '…' : totals.units.toLocaleString()}</strong></div>
				</div>
				<div class="dd-list">
					{#if loading}
						<div class="flex items-center justify-center gap-2 py-16 text-sm text-muted-foreground"><Loader2 class="h-4 w-4 animate-spin" /> Loading orders…</div>
					{:else if error}
						<p class="py-16 text-center text-sm text-destructive">{error}</p>
					{:else if !rows.length}
						<p class="py-16 text-center text-sm text-muted-foreground">No orders behind this figure.</p>
					{:else}
						<div class="flex items-center justify-between px-5 py-2">
							<span class="text-xs text-muted-foreground">Newest first · click an order to open it</span>
							<button
								type="button"
								class="inline-flex items-center gap-1 text-xs font-medium text-primary hover:underline"
								onclick={() =>
									downloadCsv(`orders-${spec.title.replace(/\W+/g, '-').toLowerCase()}`, rows.map((r) => ({ Order: r.orderNumber, Date: r.orderDate, Status: r.status, Payment: r.paymentMethod, Cashier: r.cashier, Customer: r.customer, Units: r.units, Revenue: r.revenue, 'Gross profit': r.profit, 'Order total': r.orderTotal })))}
							>
								<Download class="h-3.5 w-3.5" /> CSV
							</button>
						</div>
						<ul>
							{#each rows as r (r.orderId)}
								<li>
									<a href="/orders/{encodeURIComponent(r.orderNumber)}" class="dd-row">
										<span class="dd-ico"><Receipt class="h-4 w-4" /></span>
										<span class="min-w-0 flex-1">
											<span class="num-mono block truncate text-sm font-medium">{r.orderNumber}</span>
											<span class="block truncate text-xs text-muted-foreground">
												{when(r.orderDate)} · {r.paymentMethod || '—'}{r.cashier ? ` · by ${r.cashier}` : ''}{r.customer ? ` · ${r.customer}` : ''}
											</span>
										</span>
										<span class="text-right">
											<span class="num-mono block text-sm font-semibold">{money(scoped ? r.revenue : r.orderTotal)}</span>
											<span class="block text-xs text-muted-foreground">{r.units.toLocaleString()} item{r.units === 1 ? '' : 's'}{r.status !== 'COMPLETED' ? ` · ${r.status.toLowerCase()}` : ''}</span>
										</span>
									</a>
								</li>
							{/each}
						</ul>
						{#if truncated}<p class="px-5 py-3 text-xs text-muted-foreground">Showing the latest 300 orders. Narrow the date range to see older ones.</p>{/if}
					{/if}
				</div>
			{/if}
		{/if}
	</Sheet.Content>
</Sheet.Root>

<style>
	.dd-head {
		padding: 1.25rem 1.5rem 1rem;
		border-bottom: 1px solid hsl(var(--border) / 0.7);
	}
	.dd-sum {
		display: grid;
		grid-template-columns: repeat(4, minmax(0, 1fr));
		border-bottom: 1px solid hsl(var(--border) / 0.7);
	}
	.dd-sum > div {
		padding: 0.75rem 1rem;
	}
	.dd-sum > div + div {
		border-left: 1px solid hsl(var(--border) / 0.6);
	}
	.dd-sum span {
		display: block;
		font-size: 0.6875rem;
		color: hsl(var(--muted-foreground));
	}
	.dd-sum strong {
		font-size: 0.9375rem;
	}
	.dd-list {
		flex: 1;
		min-height: 0;
		overflow-y: auto;
	}
	.dd-row {
		display: flex;
		align-items: center;
		gap: 0.75rem;
		padding: 0.625rem 1.25rem;
		border-top: 1px solid hsl(var(--border) / 0.5);
	}
	.dd-row:hover {
		background: hsl(var(--muted) / 0.5);
	}
	.dd-ico {
		display: grid;
		place-items: center;
		width: 2rem;
		height: 2rem;
		flex: none;
		border-radius: var(--radius-md);
		color: hsl(var(--primary));
		background: hsl(var(--primary) / 0.1);
	}
	.dd-facts {
		display: grid;
		grid-template-columns: repeat(2, minmax(0, 1fr));
		gap: 0.625rem;
		padding: 1.25rem 1.5rem;
	}
	.dd-facts > div {
		padding: 0.75rem 0.875rem;
		border-radius: var(--radius-md);
		background: hsl(var(--muted) / 0.5);
	}
	.dd-facts dt {
		font-size: 0.75rem;
		color: hsl(var(--muted-foreground));
	}
	.dd-facts dd {
		margin-top: 0.125rem;
		font-size: 1rem;
		font-weight: 600;
	}
	@media (max-width: 640px) {
		.dd-sum {
			grid-template-columns: repeat(2, minmax(0, 1fr));
		}
	}
</style>
