<!-- Analytics workspace. Sections live in the sidebar sub-menu (?view=…);
     one date range drives every view and is kept in the URL so a report can
     be bookmarked or shared. -->
<script lang="ts">
	import { page } from '$app/stores';
	import { goto } from '$app/navigation';
	import { LayoutDashboard, TrendingUp, Boxes, Landmark, PackageSearch, CalendarClock, ListOrdered, RefreshCw, CalendarRange, Download, Loader2, FileSpreadsheet, FileText, FileType } from 'lucide-svelte';
	import { Popover } from 'bits-ui';
	import { toast } from 'svelte-sonner';
	import { productsApi, reportsApi } from '$lib/api/resources';
	import { rangeParams } from '$lib/analytics/range';
	import { Button } from '$lib/components/ui/button';
	import { DateRangeInput } from '$lib/components/ui/date-input';
	import WorkspaceHeader from '$lib/components/layout/WorkspaceHeader.svelte';
	import { auth } from '$lib/stores/auth';
	import { settings } from '$lib/stores/settings';
	import OverviewView from './ui/OverviewView.svelte';
	import SalesView from './ui/SalesView.svelte';
	import InventoryView from './ui/InventoryView.svelte';
	import FinanceView from './ui/FinanceView.svelte';
	import DrillDrawer from './ui/DrillDrawer.svelte';
	import PeriodicReportsView from './ui/PeriodicReportsView.svelte';
	import ItemsSoldView from './ui/ItemsSoldView.svelte';
	import ProductPerformance from '$lib/components/products/ProductPerformance.svelte';
	import ProductSelector from '$lib/components/ui/product-selector.svelte';
	import type { Product } from '$lib/types';
	import { drill } from './ui/drill';
	import { addDays, daysBetween, todayIn } from '$lib/analytics/range';

	$effect(() => {
		if (!auth.hasPermission('reports.view') && !auth.hasPermission('reports.sales')) goto('/');
	});

	const VIEWS = {
		overview: { label: 'Overview', description: 'How the business is doing: sales, profit and what needs attention.', icon: LayoutDashboard },
		sales: { label: 'Sales', description: 'When and what you sell, who sells it, and who buys it.', icon: TrendingUp },
		items: { label: 'Items sold', description: 'Every product sold: quantity, average selling price and buying cost, revenue, cost, profit and margin.', icon: ListOrdered },
		inventory: { label: 'Inventory', description: 'Stock value, age, slow movers, losses and supplier reliability.', icon: Boxes },
		financial: { label: 'Finance', description: 'Margins, tax collected, cash drawer balancing and till audit.', icon: Landmark },
		products: { label: 'Product performance', description: 'Pick a product: its sales by batch, buying vs selling price, quantity and revenue.', icon: PackageSearch },
		periodic: { label: 'Scheduled reports', description: 'Daily, weekly or monthly sales & purchase reports, as they were sent.', icon: CalendarClock }
	} as const;
	type View = keyof typeof VIEWS;
	const view = $derived.by<View>(() => {
		const v = $page.url.searchParams.get('view') as View | null;
		return v && v in VIEWS ? v : 'overview';
	});
	const meta = $derived(VIEWS[view]);
	$effect(() => {
		void view;
		drill.set(null);
	});

	const tz = $derived($settings.timezone || Intl.DateTimeFormat().resolvedOptions().timeZone || 'UTC');
	const today = $derived(todayIn(tz));

	// Range from the URL (?from=&to=), defaulting to the last 30 days.
	const isYmd = (s: string | null): s is string => !!s && /^\d{4}-\d{2}-\d{2}$/.test(s);
	let from = $state('');
	let to = $state('');
	$effect(() => {
		const f = $page.url.searchParams.get('from');
		const t = $page.url.searchParams.get('to');
		const nf = isYmd(f) ? f : addDays(today, -29);
		const nt = isYmd(t) ? t : today;
		if (nf !== from) from = nf;
		if (nt !== to) to = nt;
	});
	let refreshKey = $state(0);

	function setRange(f: string, t: string) {
		// "All time" (empty) is too broad for reports: fall back to a year.
		const nf = f || addDays(t || today, -364);
		const nt = t || today;
		const url = new URL($page.url);
		url.searchParams.set('from', nf);
		url.searchParams.set('to', nt);
		goto(url, { replaceState: true, keepFocus: true, noScroll: true });
	}

	const presets = $derived([
		{ label: 'Today', range: (): [string, string] => [today, today] },
		{ label: 'Yesterday', range: (): [string, string] => [addDays(today, -1), addDays(today, -1)] },
		{ label: 'Last 7 days', range: (): [string, string] => [addDays(today, -6), today] },
		{ label: 'Last 30 days', range: (): [string, string] => [addDays(today, -29), today] },
		{ label: 'This month', range: (): [string, string] => [today.slice(0, 8) + '01', today] },
		{
			label: 'Last month',
			range: (): [string, string] => {
				const first = today.slice(0, 8) + '01';
				const lastPrev = addDays(first, -1);
				return [lastPrev.slice(0, 8) + '01', lastPrev];
			}
		},
		{ label: 'Last 90 days', range: (): [string, string] => [addDays(today, -89), today] },
		{ label: 'This year', range: (): [string, string] => [today.slice(0, 4) + '-01-01', today] }
	]);

	// Sales export runs as a background job; poll until the file is ready.
	let exportOpen = $state(false);
	let exporting = $state<string | null>(null);
	async function runExport(format: 'csv' | 'excel' | 'pdf') {
		exportOpen = false;
		exporting = format;
		try {
			const job = await reportsApi.exportReport({ format, ...rangeParams(from, to, tz) });
			const jobId = job.jobId || job.id || job.ID;
			for (let i = 0; i < 60; i++) {
				await new Promise((r) => setTimeout(r, 1500));
				const st = await reportsApi.getJobStatus(jobId);
				const state = String(st.status || st.state || '').toLowerCase();
				if (['complete', 'completed', 'done'].includes(state)) {
					window.open(reportsApi.getDownloadUrl(jobId), '_blank');
					toast.success('Export ready');
					return;
				}
				if (['failed', 'error'].includes(state)) throw new Error(st.error || 'Export failed');
			}
			throw new Error('The export is taking longer than expected. Try a shorter period.');
		} catch (e: any) {
			toast.error('Export failed', { description: e?.response?.data?.error || e?.message });
		} finally {
			exporting = null;
		}
	}

	// The page scrolls inside <main> (below the top bar), so the toolbar sticks
	// at top: 0 of that container. Track when it is stuck to add a shadow.
	let sentinel = $state<HTMLDivElement | null>(null);
	let stuck = $state(false);
	$effect(() => {
		if (!sentinel) return;
		const io = new IntersectionObserver(([e]) => (stuck = !e.isIntersecting), { threshold: 0 });
		io.observe(sentinel);
		return () => io.disconnect();
	});

	// Product performance: the selected product lives in ?product=<id>.
	const productId = $derived(Number($page.url.searchParams.get('product')) || 0);
	let productPick = $state('');
	let pickedProduct = $state<Product | null>(null);
	function pickProduct(p: Product) {
		pickedProduct = p;
		const url = new URL($page.url);
		url.searchParams.set('product', String(p.ID));
		goto(url, { replaceState: true, noScroll: true, keepFocus: true });
	}
	$effect(() => {
		if (productId && pickedProduct?.ID !== productId) {
			productsApi.get(productId).then((p) => { pickedProduct = p; productPick = String(p.ID); }).catch(() => {});
		}
	});

	const span = $derived(from && to ? daysBetween(from, to) : 0);
	const fmt = (d: string) => new Date(d + 'T00:00:00').toLocaleDateString($settings.locale || undefined, { day: 'numeric', month: 'short', year: 'numeric' });
	const compareLabel = $derived(span ? `Compared with ${fmt(addDays(from, -span))} – ${fmt(addDays(from, -1))}` : '');
</script>

<svelte:head><title>{meta.label} · Analytics</title></svelte:head>

<div class="mx-auto w-full max-w-7xl px-4 pt-8 pb-16 sm:px-6 lg:px-8 lg:pt-10">
	<WorkspaceHeader workspace="Analytics" workspaceHref="/reports" section={meta.label} description={meta.description} icon={meta.icon} />

	{#if view !== 'periodic'}
	<!-- Sentinel: when it scrolls out of view the toolbar is "stuck". -->
	<div bind:this={sentinel} class="h-px" aria-hidden="true"></div>
	<div class="filters-band" class:is-stuck={stuck}>
	<div class="filters" role="toolbar" aria-label="Report filters">
		<div class="flex min-w-0 flex-wrap items-center gap-3">
			<DateRangeInput
				{from}
				{to}
				presets={presets}
				class="w-[19rem] max-w-full"
				ariaLabel="Report period"
				onchange={(f, t) => setRange(f, t)}
			/>
			<span class="hidden items-center gap-1.5 text-xs text-muted-foreground md:inline-flex">
				<CalendarRange class="h-3.5 w-3.5" />
				{span} day{span === 1 ? '' : 's'}{#if view === 'overview'}{' · '}{compareLabel}{/if}
			</span>
		</div>
		<div class="flex items-center gap-2">
			<Button variant="outline" class="h-10 gap-1.5 px-3.5" onclick={() => refreshKey++} title="Reload with the latest data">
				<RefreshCw class="h-4 w-4" /> <span class="hidden sm:inline">Refresh</span>
			</Button>
			{#if auth.hasPermission('reports.sales')}
				<Popover.Root bind:open={exportOpen}>
					<Popover.Trigger class="exp-btn" disabled={!!exporting} aria-label="Export sales report">
						{#if exporting}<Loader2 class="h-4 w-4 animate-spin" />{:else}<Download class="h-4 w-4" />{/if}
						<span class="hidden sm:inline">{exporting ? 'Preparing…' : 'Export'}</span>
					</Popover.Trigger>
					<Popover.Portal>
						<Popover.Content align="end" sideOffset={6} class="exp-menu z-[80]">
							<p class="px-2.5 pt-1 pb-2 text-xs text-muted-foreground">Sales for {fmt(from)} – {fmt(to)}</p>
							<button type="button" onclick={() => runExport('excel')}><FileSpreadsheet class="h-4 w-4 text-success" /> Excel (.xlsx)</button>
							<button type="button" onclick={() => runExport('csv')}><FileType class="h-4 w-4 text-primary" /> CSV</button>
							<button type="button" onclick={() => runExport('pdf')}><FileText class="h-4 w-4 text-destructive" /> PDF</button>
						</Popover.Content>
					</Popover.Portal>
				</Popover.Root>
			{/if}
		</div>
	</div>
	</div>
	{/if}

	{#if view === 'periodic'}
		<div class="mt-6"><PeriodicReportsView /></div>
	{:else if from && to}
		<div class="mt-5">
			{#key view}
				{#if view === 'overview'}
					<OverviewView {from} {to} {tz} {refreshKey} />
				{:else if view === 'sales'}
					<SalesView {from} {to} {tz} {refreshKey} />
				{:else if view === 'items'}
					<ItemsSoldView {from} {to} {tz} {refreshKey} />
				{:else if view === 'inventory'}
					<InventoryView {from} {to} {tz} {refreshKey} />
				{:else if view === 'products'}
					<div class="mb-5 flex flex-wrap items-center gap-3">
						<div class="w-full max-w-md">
							<ProductSelector bind:value={productPick} placeholder="Choose a product to analyse…" onSelect={(p: Product) => pickProduct(p)} />
						</div>
						{#if pickedProduct}
							<a href="/products/{encodeURIComponent(pickedProduct.SKU || String(pickedProduct.ID))}?tab=stock" class="text-sm font-medium text-primary hover:underline">Stock & batches for {pickedProduct.Name} →</a>
						{/if}
					</div>
					{#if productId}
						{#key refreshKey}<ProductPerformance {productId} {from} {to} {tz} />{/key}
					{:else}
						<div class="panel flex flex-col items-center gap-2 py-20 text-center">
							<PackageSearch class="h-8 w-8 text-muted-foreground" />
							<p class="text-sm font-medium">Choose a product above</p>
							<p class="text-xs text-muted-foreground">See which batches it sold from, what you paid, what it sold for, and how much.</p>
						</div>
					{/if}
				{:else}
					<FinanceView {from} {to} {tz} {refreshKey} />
				{/if}
			{/key}
		</div>
		<DrillDrawer {from} {to} {tz} />
	{/if}
</div>

<style>
	.filters-band {
		position: sticky;
		/* <main> has pt-5; sticky offsets are measured inside that padding. */
		top: -1.25rem;
		z-index: 20;
		/* Bleed to the scroll container's gutters so content never shows beside the bar. */
		margin: 1.25rem -1rem 0;
		padding: 0.5rem 1rem;
		background: hsl(var(--background));
		transition: box-shadow 160ms ease-out;
	}
	.filters-band.is-stuck {
		box-shadow: 0 8px 16px -12px hsl(var(--foreground) / 0.25);
		border-bottom: 1px solid hsl(var(--border) / 0.7);
	}
	@media (min-width: 640px) {
		.filters-band {
			margin-inline: -1.5rem;
			padding-inline: 1.5rem;
		}
	}
	@media (min-width: 1024px) {
		.filters-band {
			margin-inline: -2rem;
			padding-inline: 2rem;
		}
	}
	.filters {
		display: flex;
		align-items: center;
		justify-content: space-between;
		gap: 0.75rem;
		padding: 0.625rem 0.75rem;
		border-radius: var(--radius-lg);
		background: hsl(var(--card));
		box-shadow:
			var(--shadow-sm),
			0 0 0 1px hsl(var(--border) / 0.8);
	}
	.is-stuck .filters {
		box-shadow: 0 0 0 1px hsl(var(--border) / 0.8);
	}
	.filters :global(.exp-btn) {
		display: inline-flex;
		align-items: center;
		gap: 0.375rem;
		height: 2.5rem;
		padding: 0 0.875rem;
		border-radius: var(--radius-md);
		font-size: 0.875rem;
		font-weight: 500;
		color: hsl(var(--primary-foreground));
		background: hsl(var(--primary));
		box-shadow: var(--shadow-xs);
	}
	.filters :global(.exp-btn:hover:not(:disabled)) {
		background: hsl(var(--primary) / 0.9);
	}
	:global(.exp-menu) {
		width: 15rem;
		padding: 0.375rem;
		border-radius: var(--radius-lg);
		background: hsl(var(--popover));
		box-shadow:
			var(--shadow-lg),
			0 0 0 1px hsl(var(--border));
	}
	:global(.exp-menu button) {
		display: flex;
		width: 100%;
		align-items: center;
		gap: 0.625rem;
		padding: 0.5rem 0.625rem;
		border-radius: var(--radius-sm);
		font-size: 0.875rem;
		text-align: left;
	}
	:global(.exp-menu button:hover) {
		background: hsl(var(--muted));
	}
</style>
