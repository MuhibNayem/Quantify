<!-- Supplier price list for one product: every vendor's price, pack size,
     MOQ and lead time, compared per base unit, with the preferred supplier
     used to pre-fill purchase orders. -->
<script lang="ts">
	import { toast } from 'svelte-sonner';
	import { Truck, Plus, Star, Trash2, Loader2, Pencil, ShoppingCart } from 'lucide-svelte';
	import { formatCurrency } from '$lib/utils';
	import { settings } from '$lib/stores/settings';
	import { auth } from '$lib/stores/auth';
	import { suppliersApi } from '$lib/api/resources';
	import { supplierPriceApi, type SupplierOffer } from '$lib/api/commerce';
	import type { Supplier } from '$lib/types';

	let { productId }: { productId: number } = $props();

	const canWrite = auth.hasPermission('suppliers.write');
	let offers = $state<SupplierOffer[]>([]);
	let loading = $state(true);
	let suppliers = $state<Supplier[]>([]);
	let editing = $state<Partial<SupplierOffer> | null>(null);
	let saving = $state(false);

	const money = $derived.by(() => {
		void $settings;
		return (n: number) => formatCurrency(n ?? 0);
	});

	async function load() {
		loading = true;
		try {
			offers = await supplierPriceApi.list(productId);
		} catch {
			offers = [];
		} finally {
			loading = false;
		}
	}
	$effect(() => {
		void productId;
		load();
	});

	async function startEdit(o?: SupplierOffer) {
		if (!suppliers.length) suppliers = (await suppliersApi.list()) ?? [];
		editing = o
			? { ...o }
			: { SupplierID: undefined, Price: 0, UnitFactor: 1, MinOrderQty: 0, LeadTimeDays: 0, IsPreferred: offers.length === 0, SupplierSKU: '', Notes: '' };
	}

	async function save(e: SubmitEvent) {
		e.preventDefault();
		if (!editing?.SupplierID) {
			toast.error('Choose a supplier');
			return;
		}
		saving = true;
		const body = {
			supplierId: Number(editing.SupplierID),
			supplierSku: editing.SupplierSKU ?? '',
			unitFactor: Number(editing.UnitFactor) || 1,
			price: Number(editing.Price) || 0,
			minOrderQty: Number(editing.MinOrderQty) || 0,
			leadTimeDays: Number(editing.LeadTimeDays) || 0,
			isPreferred: !!editing.IsPreferred,
			notes: editing.Notes ?? ''
		};
		try {
			if (editing.ID) await supplierPriceApi.update(editing.ID, body);
			else await supplierPriceApi.create(productId, body);
			toast.success('Supplier price saved');
			editing = null;
			load();
		} catch (err: any) {
			toast.error(err?.response?.data?.error || 'Could not save');
		} finally {
			saving = false;
		}
	}

	async function remove(o: SupplierOffer) {
		if (!confirm(`Remove ${o.SupplierName} from this product's price list?`)) return;
		try {
			await supplierPriceApi.remove(o.ID);
			load();
		} catch {
			toast.error('Could not remove');
		}
	}

	async function makePreferred(o: SupplierOffer) {
		try {
			await supplierPriceApi.update(o.ID, {
				supplierId: o.SupplierID,
				supplierSku: o.SupplierSKU,
				unitId: o.UnitID ?? undefined,
				unitFactor: o.UnitFactor,
				price: o.Price,
				minOrderQty: o.MinOrderQty,
				leadTimeDays: o.LeadTimeDays,
				isPreferred: true,
				notes: o.Notes
			});
			toast.success(`${o.SupplierName} is now the preferred supplier`);
			load();
		} catch {
			toast.error('Could not update');
		}
	}

	const poHref = (o: SupplierOffer) =>
		`/purchase-orders?new=1&productId=${productId}&supplierId=${o.SupplierID}${o.MinOrderQty ? `&qty=${o.MinOrderQty}` : ''}`;
</script>

<section class="panel overflow-hidden">
	<header class="flex flex-wrap items-center gap-2 border-b border-border/70 px-4 py-3">
		<Truck class="h-4 w-4 text-primary" />
		<h3 class="text-sm font-semibold">Suppliers & purchase prices</h3>
		<span class="text-xs text-muted-foreground">Compared per base unit. The preferred supplier pre-fills new purchase orders.</span>
		{#if canWrite}
			<button type="button" class="ml-auto inline-flex h-8 items-center gap-1 rounded-lg border border-border px-2.5 text-xs font-medium hover:bg-muted" onclick={() => startEdit()}>
				<Plus class="h-3.5 w-3.5" /> Add supplier
			</button>
		{/if}
	</header>

	{#if loading}
		<div class="flex justify-center p-8"><Loader2 class="h-4 w-4 animate-spin text-muted-foreground" /></div>
	{:else if !offers.length && !editing}
		<p class="p-6 text-center text-sm text-muted-foreground">No supplier prices yet. They are added automatically the first time a purchase order is received.</p>
	{:else}
		<div class="overflow-x-auto">
			<table class="w-full text-sm">
				<thead class="text-left text-xs text-muted-foreground">
					<tr class="border-b border-border/70">
						<th class="px-4 py-2 font-medium">Supplier</th>
						<th class="px-4 py-2 text-right font-medium">List price</th>
						<th class="px-4 py-2 text-right font-medium">Per base unit</th>
						<th class="px-4 py-2 text-right font-medium">Last paid</th>
						<th class="px-4 py-2 text-right font-medium">MOQ</th>
						<th class="px-4 py-2 text-right font-medium">Lead time</th>
						<th></th>
					</tr>
				</thead>
				<tbody>
					{#each offers as o (o.ID)}
						<tr class="border-b border-border/50">
							<td class="px-4 py-2.5">
								<span class="flex items-center gap-1.5 font-medium">
									{#if o.IsPreferred}<Star class="h-3.5 w-3.5 fill-amber-400 text-amber-500" />{/if}
									<a href={`/suppliers/${o.SupplierID}`} class="hover:text-primary hover:underline">{o.SupplierName}</a>
									{#if o.IsCheapest}<span class="rounded bg-emerald-500/12 px-1.5 text-[10px] font-semibold text-emerald-700 dark:text-emerald-300">cheapest</span>{/if}
									{#if o.IsFastest}<span class="rounded bg-sky-500/12 px-1.5 text-[10px] font-semibold text-sky-700 dark:text-sky-300">fastest</span>{/if}
								</span>
								{#if o.SupplierSKU}<span class="font-mono text-[11px] text-muted-foreground">Their code {o.SupplierSKU}</span>{/if}
							</td>
							<td class="num-mono px-4 py-2.5 text-right">
								{money(o.Price)}
								<span class="block text-[11px] text-muted-foreground">{o.UnitFactor !== 1 ? `per pack of ${o.UnitFactor}` : 'per unit'}{o.UnitName ? ` (${o.UnitName})` : ''}</span>
							</td>
							<td class="num-mono px-4 py-2.5 text-right font-semibold">{money(o.BaseUnitPrice)}</td>
							<td class="num-mono px-4 py-2.5 text-right">
								{#if o.LastPurchasePrice != null}
									{money(o.LastPurchasePrice)}
									{#if o.PriceChange != null && Math.abs(o.PriceChange) >= 0.5}
										<span class="block text-[11px] {o.PriceChange > 0 ? 'text-destructive' : 'text-emerald-600'}">{o.PriceChange > 0 ? '▲' : '▼'} {Math.abs(o.PriceChange).toFixed(1)}% vs list</span>
									{/if}
								{:else}—{/if}
							</td>
							<td class="num-mono px-4 py-2.5 text-right">{o.MinOrderQty || '—'}</td>
							<td class="num-mono px-4 py-2.5 text-right">{o.LeadTimeDays ? `${o.LeadTimeDays} d` : '—'}</td>
							<td class="px-4 py-2.5 text-right whitespace-nowrap">
								<a href={poHref(o)} class="inline-flex h-7 w-7 items-center justify-center rounded-md text-muted-foreground hover:bg-muted hover:text-foreground" title="Order from this supplier" aria-label={`Order from ${o.SupplierName}`}><ShoppingCart class="h-3.5 w-3.5" /></a>
								{#if canWrite}
									{#if !o.IsPreferred}
										<button type="button" class="inline-flex h-7 w-7 items-center justify-center rounded-md text-muted-foreground hover:bg-muted hover:text-amber-600" title="Make preferred" aria-label="Make preferred" onclick={() => makePreferred(o)}><Star class="h-3.5 w-3.5" /></button>
									{/if}
									<button type="button" class="inline-flex h-7 w-7 items-center justify-center rounded-md text-muted-foreground hover:bg-muted hover:text-foreground" title="Edit" aria-label="Edit" onclick={() => startEdit(o)}><Pencil class="h-3.5 w-3.5" /></button>
									<button type="button" class="inline-flex h-7 w-7 items-center justify-center rounded-md text-muted-foreground hover:bg-muted hover:text-destructive" title="Remove" aria-label="Remove" onclick={() => remove(o)}><Trash2 class="h-3.5 w-3.5" /></button>
								{/if}
							</td>
						</tr>
					{/each}
				</tbody>
			</table>
		</div>
	{/if}

	{#if editing}
		<form class="grid gap-3 border-t border-border/70 bg-muted/30 p-4 sm:grid-cols-4" onsubmit={save}>
			<label class="text-xs sm:col-span-2">
				<span class="font-medium text-muted-foreground">Supplier</span>
				<select bind:value={editing.SupplierID} class="mt-1 h-9 w-full rounded-lg border border-input bg-background px-2 text-sm" disabled={!!editing.ID}>
					<option value={undefined}>Choose…</option>
					{#each suppliers as sp (sp.ID)}<option value={sp.ID}>{sp.Name}</option>{/each}
				</select>
			</label>
			<label class="text-xs">
				<span class="font-medium text-muted-foreground">Price</span>
				<input type="number" min="0" step="0.01" bind:value={editing.Price} class="mt-1 h-9 w-full rounded-lg border border-input bg-background px-2 num-mono text-sm" />
			</label>
			<label class="text-xs">
				<span class="font-medium text-muted-foreground">Units per pack</span>
				<input type="number" min="0.000001" step="any" bind:value={editing.UnitFactor} class="mt-1 h-9 w-full rounded-lg border border-input bg-background px-2 num-mono text-sm" />
			</label>
			<label class="text-xs">
				<span class="font-medium text-muted-foreground">Min. order qty</span>
				<input type="number" min="0" step="any" bind:value={editing.MinOrderQty} class="mt-1 h-9 w-full rounded-lg border border-input bg-background px-2 num-mono text-sm" />
			</label>
			<label class="text-xs">
				<span class="font-medium text-muted-foreground">Lead time (days)</span>
				<input type="number" min="0" max="365" step="1" bind:value={editing.LeadTimeDays} class="mt-1 h-9 w-full rounded-lg border border-input bg-background px-2 num-mono text-sm" />
			</label>
			<label class="text-xs">
				<span class="font-medium text-muted-foreground">Supplier's code</span>
				<input bind:value={editing.SupplierSKU} class="mt-1 h-9 w-full rounded-lg border border-input bg-background px-2 font-mono text-sm" />
			</label>
			<label class="flex items-end gap-2 pb-2 text-sm">
				<input type="checkbox" bind:checked={editing.IsPreferred} /> Preferred supplier
			</label>
			<div class="flex items-end justify-end gap-2 sm:col-span-4">
				<button type="button" class="h-9 rounded-lg border border-border px-3 text-sm" onclick={() => (editing = null)}>Cancel</button>
				<button type="submit" class="inline-flex h-9 items-center gap-1 rounded-lg bg-primary px-3 text-sm font-medium text-primary-foreground" disabled={saving}>
					{#if saving}<Loader2 class="h-4 w-4 animate-spin" />{/if} Save
				</button>
			</div>
		</form>
	{/if}
</section>
