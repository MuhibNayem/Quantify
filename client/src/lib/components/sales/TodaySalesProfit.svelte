<!-- Today's sales & profit at a glance, with the top sellers and a link to
     the full "Items sold" report. `compact` renders a POS toolbar chip that
     opens the same summary in a popover. -->
<script lang="ts">
	import { Popover } from 'bits-ui';
	import { TrendingUp, ArrowRight, Loader2, RefreshCw } from 'lucide-svelte';
	import { formatCurrency } from '$lib/utils';
	import { settings } from '$lib/stores/settings';
	import { auth } from '$lib/stores/auth';
	import { itemsSoldApi, type ItemsSoldRow, type ItemsSoldTotals } from '$lib/api/commerce';
	import { rangeParams, todayIn } from '$lib/analytics/range';

	let { compact = false }: { compact?: boolean } = $props();

	const tz = $derived($settings.timezone || Intl.DateTimeFormat().resolvedOptions().timeZone || 'UTC');
	const today = $derived(todayIn(tz));
	const allowed = $derived(auth.hasPermission('reports.sales'));
	const href = $derived(`/reports?view=items&from=${today}&to=${today}`);

	let totals = $state<ItemsSoldTotals | null>(null);
	let top = $state<ItemsSoldRow[]>([]);
	let loading = $state(false);
	let open = $state(false);

	async function load() {
		if (!allowed) return;
		loading = true;
		try {
			const r = await itemsSoldApi.get({ ...rangeParams(today, today, tz), sort: 'revenue' });
			totals = r.totals;
			top = (r.items ?? []).slice(0, 5);
		} catch {
			totals = null;
		} finally {
			loading = false;
		}
	}
	$effect(() => {
		if (!compact && allowed) void load();
	});
	$effect(() => {
		if (compact && open) void load();
	});

	const money = $derived.by(() => {
		void $settings;
		return (n: number) => formatCurrency(n ?? 0);
	});
</script>

{#snippet body()}
	<div class="grid {compact ? 'grid-cols-2 gap-2.5' : 'grid-cols-3 gap-3'}">
		<div class="min-w-0">
			<p class="text-[11px] text-muted-foreground">Sales</p>
			<p class="truncate font-sans tabular-nums tracking-tight {compact ? 'text-sm' : 'text-lg'} font-bold" title={money(totals?.revenue ?? 0)}>{money(totals?.revenue ?? 0)}</p>
		</div>
		<div class="min-w-0">
			<p class="text-[11px] text-muted-foreground">Profit</p>
			<p class="truncate font-sans tabular-nums tracking-tight {compact ? 'text-sm' : 'text-lg'} font-bold {(totals?.profit ?? 0) < 0 ? 'text-destructive' : 'text-emerald-600'}" title={money(totals?.profit ?? 0)}>{money(totals?.profit ?? 0)}</p>
		</div>
		<div class="min-w-0 {compact ? 'col-span-2 flex items-baseline justify-between border-t border-border/50 pt-1.5' : ''}">
			<p class="text-[11px] text-muted-foreground">Margin</p>
			<p class="font-sans tabular-nums tracking-tight {compact ? 'text-sm' : 'text-lg'} font-bold">{(totals?.marginPercent ?? 0).toFixed(1)}%</p>
		</div>
	</div>
	<p class="mt-1 text-[11px] text-muted-foreground">
		{totals?.orders ?? 0} orders · {totals?.products ?? 0} products · cost {money(totals?.cogs ?? 0)}
	</p>
	{#if top.length}
		<ul class="mt-3 space-y-1.5">
			{#each top as r (r.productId)}
				<li class="flex items-center justify-between gap-3 text-xs">
					<span class="min-w-0 truncate">{r.name}<span class="text-muted-foreground"> · {Number(r.qtySold.toFixed(2))} {r.unit || ''}</span></span>
					<span class="num-mono shrink-0">{money(r.revenue)} <span class="{r.profit < 0 ? 'text-destructive' : 'text-emerald-600'}">({money(r.profit)})</span></span>
				</li>
			{/each}
		</ul>
	{:else if !loading}
		<p class="mt-3 text-xs text-muted-foreground">No sales yet today.</p>
	{/if}
	<a {href} class="mt-3 inline-flex items-center gap-1 text-xs font-medium text-primary hover:underline">
		All items sold today <ArrowRight class="h-3 w-3" />
	</a>
{/snippet}

{#if allowed}
	{#if compact}
		<Popover.Root bind:open>
			<Popover.Trigger
				class="inline-flex h-7 items-center gap-1.5 rounded-lg px-2 text-xs font-medium text-muted-foreground transition hover:bg-muted hover:text-foreground"
				title="Today's sales & profit"
			>
				<TrendingUp class="h-3.5 w-3.5 text-emerald-600" />
				<span>Today</span>
			</Popover.Trigger>
			<Popover.Portal>
				<Popover.Content align="end" sideOffset={6} class="z-[90] w-80 rounded-xl border border-border bg-popover p-4 text-popover-foreground shadow-xl">
					<div class="mb-2 flex items-center justify-between">
						<p class="text-sm font-semibold">Today's sales & profit</p>
						{#if loading}<Loader2 class="h-3.5 w-3.5 animate-spin text-muted-foreground" />{/if}
					</div>
					{@render body()}
				</Popover.Content>
			</Popover.Portal>
		</Popover.Root>
	{:else}
		<section class="panel p-5">
			<div class="mb-3 flex items-center justify-between">
				<h2 class="flex items-center gap-2 text-sm font-semibold"><TrendingUp class="h-4 w-4 text-emerald-600" /> Today's sales & profit</h2>
				<button type="button" class="text-muted-foreground hover:text-foreground" onclick={load} aria-label="Refresh today's figures">
					{#if loading}<Loader2 class="h-4 w-4 animate-spin" />{:else}<RefreshCw class="h-4 w-4" />{/if}
				</button>
			</div>
			{@render body()}
		</section>
	{/if}
{/if}
