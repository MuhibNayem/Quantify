<!-- Stock & batches for one product: totals, per-location stock, every batch
     (lot) with cost, value and expiry, and one-click stock actions. -->
<script lang="ts">
	import { inventoryApi } from '$lib/api/resources';
	import { batchPricingApi } from '$lib/api/commerce';
	import { toast } from 'svelte-sonner';
	import SupplierPriceList from './SupplierPriceList.svelte';
	import ProductSerials from './ProductSerials.svelte';
	import { formatCurrency } from '$lib/utils';
	import { locationHref } from '$lib/products/links';
	import { settings } from '$lib/stores/settings';
	import { auth } from '$lib/stores/auth';
	import {
		Boxes,
		MapPin,
		CalendarClock,
		Wallet,
		PackagePlus,
		SlidersHorizontal,
		ArrowLeftRight,
		Scissors,
		Tag,
		ExternalLink,
		Loader2
	} from 'lucide-svelte';

	let {
		productId,
		onviewsales,
		serialTracking = 'none'
	}: { productId: number; onviewsales?: () => void; serialTracking?: string } = $props();

	const canPrice = $derived(auth.hasPermission('pricing.write'));
	let repriceRow = $state<Row | null>(null);
	let rpPrice = $state<string | number | null>('');
	let rpMrp = $state<string | number | null>('');
	let rpCatalog = $state(false);
	let rpSaving = $state(false);
	function openReprice(r: Row) {
		repriceRow = r;
		rpPrice = r.HasOwnPrice && r.SellingPrice ? String(r.SellingPrice) : '';
		rpMrp = r.MRP ? String(r.MRP) : '';
		rpCatalog = false;
	}
	async function saveReprice(e: SubmitEvent) {
		e.preventDefault();
		if (!repriceRow) return;
		const priceRaw = String(rpPrice ?? '').trim();
		const mrpRaw = String(rpMrp ?? '').trim();
		const price = priceRaw === '' ? null : Number(priceRaw);
		const mrp = mrpRaw === '' ? null : Number(mrpRaw);
		if (price != null && mrp != null && mrp > 0 && price > mrp) {
			toast.error('Selling price cannot be above MRP');
			return;
		}
		rpSaving = true;
		try {
			await batchPricingApi.reprice(repriceRow.ID, { sellingPrice: price, mrp, applyToCatalog: rpCatalog });
			toast.success(`Batch ${repriceRow.BatchNumber} repriced`, {
				description: 'New price applies to sales from now on. Cost and stock value are unchanged.'
			});
			repriceRow = null;
			load();
		} catch (err: any) {
			toast.error(err?.response?.data?.error || 'Could not reprice batch');
		} finally {
			rpSaving = false;
		}
	}

	type Row = {
		ID: number;
		LocationID: number;
		LocationName: string;
		BatchNumber: string;
		Quantity: number;
		UnitCost: number;
		Value: number;
		ExpiryDate?: string | null;
		CreatedAt: string;
		BaseUnitSymbol: string;
		SupplierID?: number;
		SupplierName?: string;
		PurchaseOrderID?: number;
		ReceivedUnitCost?: number;
		SellingPrice?: number;
		HasOwnPrice?: boolean;
		MRP?: number | null;
	};

	let loading = $state(true);
	let rows = $state<Row[]>([]);
	let showEmpty = $state(false);
	const canWrite = $derived(auth.hasPermission('inventory.write') || auth.hasPermission('products.write'));

	const money = $derived.by(() => {
		void $settings;
		return (n: number) => formatCurrency(n ?? 0);
	});
	const num = (n: number) => new Intl.NumberFormat($settings.locale || undefined, { maximumFractionDigits: 3 }).format(n ?? 0);
	const date = (d?: string | null) => (d ? new Date(d).toLocaleDateString($settings.locale || undefined, { day: 'numeric', month: 'short', year: 'numeric' }) : '—');

	let seq = 0;
	async function load() {
		const s = ++seq;
		loading = true;
		try {
			const res = await inventoryApi.batches({ productId, includeEmpty: showEmpty, limit: 200, sortBy: 'expiry', sortDir: 'asc' });
			if (s === seq) rows = (res.batches ?? []) as Row[];
		} catch {
			if (s === seq) rows = [];
		} finally {
			if (s === seq) loading = false;
		}
	}
	$effect(() => {
		void productId;
		void showEmpty;
		load();
	});

	const active = $derived(rows.filter((r) => r.Quantity > 0));
	const onHand = $derived(active.reduce((s, r) => s + r.Quantity, 0));
	const value = $derived(active.reduce((s, r) => s + (r.Value || r.Quantity * r.UnitCost), 0));
	const avgCost = $derived(onHand ? value / onHand : 0);
	const unit = $derived(rows[0]?.BaseUnitSymbol || 'units');
	const expiryOf = (d?: string | null) => {
		if (!d) return { label: 'No expiry', tone: 'none', days: Infinity };
		const days = Math.round((new Date(d).getTime() - Date.now()) / 86400000);
		if (days < 0) return { label: 'Expired', tone: 'bad', days };
		if (days <= 30) return { label: `${days} days left`, tone: 'warn', days };
		return { label: date(d), tone: 'ok', days };
	};
	const expiring = $derived(active.filter((r) => expiryOf(r.ExpiryDate).days <= 30).length);
	const byLocation = $derived.by(() => {
		const m = new Map<string, { id: number; qty: number; value: number; batches: number }>();
		for (const r of active) {
			const k = r.LocationName || 'Unassigned';
			const v = m.get(k) ?? { id: r.LocationID, qty: 0, value: 0, batches: 0 };
			v.qty += r.Quantity;
			v.value += r.Value || r.Quantity * r.UnitCost;
			v.batches += 1;
			m.set(k, v);
		}
		return [...m.entries()].sort((a, b) => b[1].qty - a[1].qty);
	});
	const op = (task: string, batchId?: number) => `/operations?task=${task}&productId=${productId}${batchId ? `&batchId=${batchId}` : ''}`;
</script>

<div class="space-y-5">
	<div class="sp-kpis">
		<div class="sp-kpi"><span class="sp-i"><Boxes class="h-4 w-4" /></span><p>On hand</p><strong class="num-mono">{num(onHand)} <small>{unit}</small></strong><small>{active.length} active batch{active.length === 1 ? '' : 'es'}</small></div>
		<div class="sp-kpi"><span class="sp-i"><Wallet class="h-4 w-4" /></span><p>Stock value</p><strong class="num-mono">{money(value)}</strong><small>avg cost {money(avgCost)} / {unit}</small></div>
		<div class="sp-kpi"><span class="sp-i"><MapPin class="h-4 w-4" /></span><p>Locations</p><strong class="num-mono">{byLocation.length}</strong><small>{byLocation.map(([n]) => n).join(', ') || '—'}</small></div>
		<div class="sp-kpi" data-tone={expiring ? 'warn' : ''}><span class="sp-i"><CalendarClock class="h-4 w-4" /></span><p>Expiring ≤ 30 days</p><strong class="num-mono">{expiring}</strong><small>{expiring ? 'Sell these first' : 'Nothing close to expiry'}</small></div>
	</div>

	{#if canWrite}
		<div class="flex flex-wrap gap-2">
			<a class="sp-btn sp-primary" href={op('receive')}><PackagePlus class="h-4 w-4" /> Receive stock</a>
			<a class="sp-btn" href={op('adjust')}><SlidersHorizontal class="h-4 w-4" /> Adjust stock</a>
			<a class="sp-btn" href={op('transfer')}><ArrowLeftRight class="h-4 w-4" /> Transfer</a>
			<a class="sp-btn" href={op('labels')}><Tag class="h-4 w-4" /> Print labels</a>
			<a class="sp-btn" href={op('batches')}><ExternalLink class="h-4 w-4" /> Batch explorer</a>
		</div>
	{/if}

	{#if byLocation.length > 1}
		<section class="panel overflow-hidden">
			<header class="sp-head"><MapPin class="h-4 w-4 text-primary" /><h3>Stock by location</h3></header>
			<ul class="divide-y divide-border/60">
				{#each byLocation as [name, v] (name)}
					<li class="flex items-center gap-4 px-5 py-3 text-sm">
						{#if v.id}
							<a href={locationHref(v.id)} class="min-w-0 flex-1 font-medium text-foreground hover:text-primary hover:underline">{name}</a>
						{:else}
							<span class="min-w-0 flex-1 font-medium">{name}</span>
						{/if}
						<span class="w-40"><span class="block h-1.5 overflow-hidden rounded-full bg-muted"><span class="block h-full rounded-full bg-primary" style="width:{onHand ? (v.qty / onHand) * 100 : 0}%"></span></span></span>
						<span class="num-mono w-24 text-right">{num(v.qty)} {unit}</span>
						<span class="num-mono w-28 text-right text-muted-foreground">{money(v.value)}</span>
					</li>
				{/each}
			</ul>
		</section>
	{/if}

	<section class="panel overflow-hidden">
		<header class="sp-head">
			<Boxes class="h-4 w-4 text-primary" /><h3>Batches</h3>
			<span class="text-xs text-muted-foreground">Sold first-expiry-first (FEFO).</span>
			<label class="ml-auto flex items-center gap-2 text-xs text-muted-foreground">
				<input type="checkbox" bind:checked={showEmpty} class="rounded border-border" /> Show used-up batches
			</label>
			{#if onviewsales}<button type="button" class="text-xs font-medium text-primary hover:underline" onclick={onviewsales}>See sales by batch →</button>{/if}
		</header>
		{#if loading}
			<div class="flex items-center justify-center gap-2 py-12 text-sm text-muted-foreground"><Loader2 class="h-4 w-4 animate-spin" /> Loading batches…</div>
		{:else if !rows.length}
			<div class="flex flex-col items-center gap-2 px-6 py-12 text-center">
				<p class="text-sm font-medium">No stock for this product yet</p>
				{#if canWrite}<a class="sp-btn sp-primary" href={op('receive')}><PackagePlus class="h-4 w-4" /> Receive the first batch</a>{/if}
			</div>
		{:else}
			<div class="overflow-x-auto">
				<table class="sp-t">
					<thead><tr><th>Batch</th><th>Location</th><th class="r">On hand</th><th class="r" title="What was paid per unit for this batch (landed)">Buy cost</th><th class="r" title="Selling price for this batch, and printed MRP">Sell price</th><th class="r">Value</th><th>Expiry</th><th>Received from</th>{#if canWrite}<th class="r">Actions</th>{/if}</tr></thead>
					<tbody>
						{#each rows as r (r.ID)}
							{@const ex = expiryOf(r.ExpiryDate)}
							<tr class:sp-empty={r.Quantity <= 0}>
								<td class="num-mono font-semibold whitespace-nowrap">{r.BatchNumber}</td>
								<td>
									{#if r.LocationID && r.LocationName}
										<a href={locationHref(r.LocationID)} class="hover:text-primary hover:underline">{r.LocationName}</a>
									{:else}
										{r.LocationName || '—'}
									{/if}
								</td>
								<td class="r num-mono font-semibold">{num(r.Quantity)}</td>
								<td class="r num-mono">
									{money(r.ReceivedUnitCost || r.UnitCost)}
									{#if r.ReceivedUnitCost && Math.abs(r.ReceivedUnitCost - r.UnitCost) > 0.0001}
										<span class="block text-[0.6875rem] text-muted-foreground" title="Weighted-average cost now carried by this batch">avg {money(r.UnitCost)}</span>
									{/if}
								</td>
								<td class="r num-mono">
									{#if canPrice && r.Quantity > 0}
										<button type="button" class="sp-price" onclick={() => openReprice(r)} title="Change this batch's selling price / MRP">
											{money(r.SellingPrice ?? 0)}
										</button>
									{:else}
										{money(r.SellingPrice ?? 0)}
									{/if}
									<span class="block text-[0.6875rem] text-muted-foreground">
										{#if r.HasOwnPrice}batch price{:else}catalog{/if}{#if r.MRP} · MRP {money(r.MRP)}{/if}
									</span>
								</td>
								<td class="r num-mono">{money(r.Value || r.Quantity * r.UnitCost)}</td>
								<td><span class="sp-exp" data-tone={ex.tone}>{ex.label}</span>{#if r.ExpiryDate && ex.tone !== 'ok'}<span class="block text-[0.6875rem] text-muted-foreground">{date(r.ExpiryDate)}</span>{/if}</td>
								<td class="text-xs">
									{#if r.SupplierID}
										<a href={`/suppliers/${r.SupplierID}`} class="hover:text-primary hover:underline">{r.SupplierName || `Supplier #${r.SupplierID}`}</a>
									{/if}
									{#if r.PurchaseOrderID}
										<a href={`/purchase-orders/${r.PurchaseOrderID}`} class="block text-primary hover:underline">PO #{r.PurchaseOrderID}</a>
									{/if}
									<span class="block text-muted-foreground">{date(r.CreatedAt)}</span>
								</td>
								{#if canWrite}
									<td class="r">
										{#if r.Quantity > 0}
											<span class="inline-flex gap-1">
												<a class="sp-ico" href={op('adjust', r.ID)} title="Adjust this batch" aria-label="Adjust batch {r.BatchNumber}"><SlidersHorizontal class="h-3.5 w-3.5" /></a>
												<a class="sp-ico" href={op('transfer', r.ID)} title="Transfer from this batch" aria-label="Transfer batch {r.BatchNumber}"><ArrowLeftRight class="h-3.5 w-3.5" /></a>
												<a class="sp-ico" href={op('split', r.ID)} title="Split this batch" aria-label="Split batch {r.BatchNumber}"><Scissors class="h-3.5 w-3.5" /></a>
											</span>
										{/if}
									</td>
								{/if}
							</tr>
						{/each}
					</tbody>
				</table>
			</div>
		{/if}
	</section>

	<SupplierPriceList {productId} />

	{#if serialTracking !== 'none'}
		<ProductSerials {productId} />
	{/if}
</div>

{#if repriceRow}
	<div class="fixed inset-0 z-[80] flex items-center justify-center bg-black/40 p-4" role="presentation" onclick={(e) => { if (e.target === e.currentTarget) repriceRow = null; }}>
		<form class="w-full max-w-sm space-y-3 rounded-2xl border border-border bg-card p-5 shadow-2xl" onsubmit={saveReprice}>
			<div>
				<h3 class="text-base font-semibold">Reprice batch {repriceRow.BatchNumber}</h3>
				<p class="text-xs text-muted-foreground">
					Per {repriceRow.BaseUnitSymbol || 'unit'} · bought at {money(repriceRow.ReceivedUnitCost || repriceRow.UnitCost)} · {num(repriceRow.Quantity)} left
				</p>
			</div>
			<label class="block text-sm">
				<span class="text-xs font-medium text-muted-foreground">Selling price (empty = catalog price)</span>
				<input type="number" min="0" step="0.01" bind:value={rpPrice} class="mt-1 h-10 w-full rounded-lg border border-input bg-background px-3 num-mono" />
			</label>
			{#if String(rpPrice ?? '').trim() !== '' && Number(rpPrice) > 0}
				{@const cost = repriceRow.ReceivedUnitCost || repriceRow.UnitCost}
				<p class="text-xs {Number(rpPrice) < cost ? 'text-destructive' : 'text-muted-foreground'}">
					Margin {cost > 0 ? (((Number(rpPrice) - cost) / Number(rpPrice)) * 100).toFixed(1) : '—'}% · profit {money(Number(rpPrice) - cost)} per unit
				</p>
			{/if}
			<label class="block text-sm">
				<span class="text-xs font-medium text-muted-foreground">Printed MRP (optional ceiling)</span>
				<input type="number" min="0" step="0.01" bind:value={rpMrp} class="mt-1 h-10 w-full rounded-lg border border-input bg-background px-3 num-mono" />
			</label>
			<label class="flex items-center gap-2 text-sm">
				<input type="checkbox" bind:checked={rpCatalog} /> Also make this the catalog price
			</label>
			<p class="text-[0.6875rem] text-muted-foreground">Only future sales change. Inventory value and past profit stay exactly as booked.</p>
			<div class="flex justify-end gap-2">
				<button type="button" class="sp-btn" onclick={() => (repriceRow = null)}>Cancel</button>
				<button type="submit" class="sp-btn sp-primary" disabled={rpSaving}>{#if rpSaving}<Loader2 class="h-4 w-4 animate-spin" />{/if} Save price</button>
			</div>
		</form>
	</div>
{/if}

<style>
	.sp-price {
		border-bottom: 1px dashed hsl(var(--primary) / 0.5);
		color: hsl(var(--foreground));
	}
	.sp-price:hover {
		color: hsl(var(--primary));
	}
	.sp-kpis {
		display: grid;
		grid-template-columns: repeat(4, minmax(0, 1fr));
		gap: 0.75rem;
	}
	.sp-kpi {
		container-type: inline-size;
		position: relative;
		min-width: 0;
		padding: 1rem 1.125rem;
		border-radius: var(--radius-lg);
		background: hsl(var(--card));
		box-shadow:
			var(--shadow-xs),
			0 0 0 1px hsl(var(--border));
	}
	.sp-kpi[data-tone='warn'] {
		box-shadow:
			var(--shadow-xs),
			0 0 0 1px hsl(var(--warning) / 0.5);
	}
	.sp-kpi p {
		padding-right: 2.25rem;
		font-size: 0.75rem;
		color: hsl(var(--muted-foreground));
	}
	.sp-kpi strong {
		display: block;
		margin-top: 0.3rem;
		font-family: var(--font-sans);
		font-variant-numeric: tabular-nums;
		font-size: clamp(0.95rem, 9.5cqi, 1.325rem);
		font-weight: 700;
		line-height: 1.2;
		letter-spacing: -0.025em;
		white-space: nowrap;
		overflow: hidden;
		text-overflow: ellipsis;
	}
	.sp-kpi strong small {
		font-size: 0.8125rem;
		font-weight: 500;
		color: hsl(var(--muted-foreground));
	}
	.sp-kpi > small {
		display: block;
		margin-top: 0.125rem;
		font-size: 0.75rem;
		color: hsl(var(--muted-foreground));
		overflow: hidden;
		text-overflow: ellipsis;
		white-space: nowrap;
	}
	.sp-i {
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
	.sp-btn {
		display: inline-flex;
		align-items: center;
		gap: 0.375rem;
		height: 2.25rem;
		padding: 0 0.875rem;
		border-radius: var(--radius-md);
		font-size: 0.8125rem;
		font-weight: 600;
		background: hsl(var(--card));
		box-shadow: inset 0 0 0 1px hsl(var(--border));
	}
	.sp-btn:hover {
		background: hsl(var(--muted));
	}
	.sp-primary {
		color: hsl(var(--primary-foreground));
		background: hsl(var(--primary));
		box-shadow: none;
	}
	.sp-primary:hover {
		background: hsl(var(--primary) / 0.9);
	}
	.sp-head {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: 0.5rem 0.75rem;
		padding: 0.875rem 1.25rem;
		border-bottom: 1px solid hsl(var(--border) / 0.6);
	}
	.sp-head h3 {
		font-size: 0.9375rem;
		font-weight: 600;
	}
	.sp-t {
		width: 100%;
		border-collapse: collapse;
		font-size: 0.8125rem;
	}
	.sp-t th {
		padding: 0.625rem 0.75rem;
		font-size: 0.6875rem;
		font-weight: 600;
		letter-spacing: 0.04em;
		text-align: left;
		text-transform: uppercase;
		color: hsl(var(--muted-foreground));
		background: hsl(var(--muted) / 0.5);
		white-space: nowrap;
	}
	.sp-t td {
		padding: 0.625rem 0.75rem;
		border-top: 1px solid hsl(var(--border) / 0.6);
	}
	.sp-t .r {
		text-align: right;
		white-space: nowrap;
	}
	.sp-empty td {
		color: hsl(var(--muted-foreground));
		background: hsl(var(--muted) / 0.25);
	}
	.sp-exp {
		display: inline-block;
		white-space: nowrap;
		padding: 0.0625rem 0.5rem;
		border-radius: 999px;
		font-size: 0.6875rem;
		font-weight: 600;
		color: hsl(var(--muted-foreground));
		background: hsl(var(--muted));
	}
	.sp-exp[data-tone='ok'] {
		color: hsl(var(--success));
		background: hsl(var(--success) / 0.12);
	}
	.sp-exp[data-tone='warn'] {
		color: hsl(var(--warning));
		background: hsl(var(--warning) / 0.14);
	}
	.sp-exp[data-tone='bad'] {
		color: hsl(var(--destructive));
		background: hsl(var(--destructive) / 0.1);
	}
	.sp-ico {
		display: grid;
		place-items: center;
		width: 1.875rem;
		height: 1.875rem;
		border-radius: var(--radius-sm);
		color: hsl(var(--muted-foreground));
	}
	.sp-ico:hover {
		color: hsl(var(--primary));
		background: hsl(var(--primary) / 0.1);
	}
	@media (max-width: 900px) {
		.sp-kpis {
			grid-template-columns: repeat(2, minmax(0, 1fr));
		}
	}
</style>
