<script lang="ts">
	import { goto } from '$app/navigation';
	import { productsApi, purchaseOrdersApi } from '$lib/api/resources';
	import { invalidateCache } from '$lib/cache';
	import { settings } from '$lib/stores/settings';
	import { formatCurrency } from '$lib/utils';
	import { productHref } from '$lib/products/links';
	import { reorderHref } from '$lib/alerts/links';
	import * as Sheet from '$lib/components/ui/sheet';
	import { Button } from '$lib/components/ui/button';
	import { Input } from '$lib/components/ui/input';
	import { Label } from '$lib/components/ui/label';
	import { Select } from '$lib/components/ui/select';
	import { DateInput } from '$lib/components/ui/date-input';
	import { toast } from 'svelte-sonner';
	import type { Location, Product, Supplier } from '$lib/types';
	import {
		PackagePlus,
		SlidersHorizontal,
		ShoppingCart,
		ArrowUpRight,
		Loader2,
		Boxes,
		Plus,
		Minus
	} from 'lucide-svelte';

	let {
		open = $bindable(false),
		product = null,
		locations = [],
		suppliers = [],
		onUpdated
	} = $props<{
		open?: boolean;
		product: Product | null;
		locations: Location[];
		suppliers: Supplier[];
		onUpdated?: () => void;
	}>();

	type TabId = 'receive' | 'adjust' | 'reorder';
	let activeTab = $state<TabId>('receive');
	let submitting = $state(false);

	// Receive Stock state
	let recvQty = $state('10');
	let recvLocationId = $state('');
	let recvUnitCost = $state('');
	let recvBatchNumber = $state('');
	let recvExpiry = $state('');

	// Quick Adjust state
	let adjDirection = $state<'STOCK_IN' | 'STOCK_OUT'>('STOCK_IN');
	let adjQty = $state('1');
	let adjLocationId = $state('');
	let adjReason = $state('STOCK_TAKE_CORRECTION');
	let adjNotes = $state('');

	// 1-Click Reorder state
	let poSupplierId = $state('');
	let poQty = $state('20');
	let poUnitPrice = $state('');

	const reasonOptions = [
		{ value: 'STOCK_TAKE_CORRECTION', label: 'Cycle Count / Correction' },
		{ value: 'DAMAGED_GOODS', label: 'Damaged Goods' },
		{ value: 'EXPIRED_WRITE_OFF', label: 'Expired Write-off' },
		{ value: 'THEFT_SHRINKAGE', label: 'Shrinkage / Loss' },
		{ value: 'SUPPLIER_RETURN', label: 'Returned to Supplier' },
		{ value: 'OPENING_STOCK', label: 'Opening Stock Entry' }
	];

	const locationOptions = $derived(
		locations.map((l: Location) => ({ value: String(l.ID), label: l.Name }))
	);
	const supplierOptions = $derived(
		suppliers.map((s: Supplier) => ({ value: String(s.ID), label: s.Name }))
	);

	const unitLabel = $derived(product?.BaseUnit?.Symbol || 'pcs');
	const onHand = $derived(Number(product?.OnHand ?? 0));

	function money(v: number): string {
		void $settings.currency_code;
		void $settings.locale;
		return formatCurrency(v);
	}

	$effect(() => {
		if (open && product) {
			activeTab = onHand <= 0 ? 'receive' : 'receive';
			const defaultLoc =
				product.LocationID && locations.some((l: Location) => l.ID === product.LocationID)
					? String(product.LocationID)
					: locations[0]
						? String(locations[0].ID)
						: '';
			const defaultSup =
				product.SupplierID && suppliers.some((s: Supplier) => s.ID === product.SupplierID)
					? String(product.SupplierID)
					: suppliers[0]
						? String(suppliers[0].ID)
						: '';
			recvLocationId = defaultLoc;
			adjLocationId = defaultLoc;
			poSupplierId = defaultSup;
			recvUnitCost = product.PurchasePrice ? String(product.PurchasePrice) : '0';
			poUnitPrice = product.PurchasePrice ? String(product.PurchasePrice) : '0';
			recvQty = '10';
			recvBatchNumber = `RCV-${product.SKU.toUpperCase().slice(0, 14)}-${new Date().toISOString().slice(0, 10).replace(/-/g, '')}`;
			recvExpiry = '';
			adjDirection = 'STOCK_IN';
			adjQty = '1';
			adjReason = 'STOCK_TAKE_CORRECTION';
			adjNotes = '';
			poQty = '20';
		}
	});

	async function handleReceive(e: Event) {
		e.preventDefault();
		if (!product) return;
		const qty = parseFloat(String(recvQty ?? '').trim());
		const cost = parseFloat(String(recvUnitCost ?? '0').trim()) || 0;
		if (!Number.isFinite(qty) || qty <= 0) {
			toast.error('Enter a quantity greater than 0');
			return;
		}
		if (!recvLocationId) {
			toast.error('Select a location');
			return;
		}
		submitting = true;
		try {
			await productsApi.createBatch(product.ID, {
				quantity: qty,
				unitCost: cost,
				batchNumber: String(recvBatchNumber ?? '').trim() || `RCV-${Date.now()}`,
				expiryDate: recvExpiry || null,
				fundingSource: 'opening_balance',
				supplierId: product.SupplierID || undefined
			});
			invalidateCache('products:');
			invalidateCache('dashboard:');
			toast.success(`Received +${qty} ${unitLabel} of ${product.Name}`);
			open = false;
			onUpdated?.();
		} catch (err: any) {
			toast.error('Failed to receive stock', {
				description: err?.response?.data?.error || err?.message || 'Unable to post batch'
			});
		} finally {
			submitting = false;
		}
	}

	async function handleAdjust(e: Event) {
		e.preventDefault();
		if (!product) return;
		const qty = parseFloat(String(adjQty ?? '').trim());
		if (!Number.isFinite(qty) || qty <= 0) {
			toast.error('Enter a quantity greater than 0');
			return;
		}
		if (!adjLocationId) {
			toast.error('Select a location');
			return;
		}
		submitting = true;
		try {
			await productsApi.adjustStock(product.ID, {
				locationId: Number(adjLocationId),
				type: adjDirection,
				quantity: qty,
				reasonCode: adjReason,
				notes: String(adjNotes ?? '').trim() || `Quick ${adjDirection === 'STOCK_IN' ? 'add' : 'deduct'} from Products`
			});
			invalidateCache('products:');
			invalidateCache('dashboard:');
			toast.success(
				`Stock ${adjDirection === 'STOCK_IN' ? '+' : '−'}${qty} ${unitLabel} adjusted for ${product.Name}`
			);
			open = false;
			onUpdated?.();
		} catch (err: any) {
			toast.error('Stock adjustment failed', {
				description: err?.response?.data?.error || err?.message || 'Unable to adjust stock'
			});
		} finally {
			submitting = false;
		}
	}

	async function handleQuickPO(e: Event) {
		e.preventDefault();
		if (!product) return;
		const qty = parseFloat(String(poQty ?? '').trim());
		const price = parseFloat(String(poUnitPrice ?? '0').trim()) || 0;
		if (!poSupplierId) {
			toast.error('Select a supplier');
			return;
		}
		if (!Number.isFinite(qty) || qty <= 0) {
			toast.error('Enter an order quantity greater than 0');
			return;
		}
		submitting = true;
		try {
			const created = await purchaseOrdersApi.create({
				supplierId: Number(poSupplierId),
				items: [
					{
						productId: product.ID,
						orderedQuantity: qty,
						unitPrice: price
					}
				]
			});
			toast.success(`Draft PO created for ${qty} ${unitLabel} of ${product.Name}`, {
				action: {
					label: 'Open PO',
					onClick: () => goto(`/purchase-orders?highlight=${created.ID}`)
				}
			});
			open = false;
		} catch (err: any) {
			toast.error('Could not create PO', {
				description: err?.response?.data?.error || err?.message || 'Unable to create purchase order'
			});
		} finally {
			submitting = false;
		}
	}
</script>

<Sheet.Root bind:open>
	<Sheet.Content side="right" class="flex w-full flex-col gap-0 p-0 sm:max-w-md">
		{#if product}
			<!-- Header -->
			<div class="border-b border-border/80 px-6 pt-6 pb-4">
				<div class="flex items-start justify-between gap-3 pr-6">
					<div class="min-w-0">
						<p class="font-mono text-[11px] font-medium tracking-wider text-muted-foreground uppercase">
							{product.SKU}
						</p>
						<h2 class="mt-0.5 truncate text-lg font-semibold text-foreground">
							{product.Name}
						</h2>
					</div>
				</div>

				<!-- Live On-Hand Summary Strip -->
				<div class="mt-4 flex items-center justify-between rounded-xl border border-border/80 bg-muted/40 px-4 py-3">
					<div>
						<p class="text-[11px] font-medium text-muted-foreground">Current On Hand</p>
						<p class="num-mono mt-0.5 text-xl font-bold text-foreground">
							{onHand}
							<span class="text-xs font-medium text-muted-foreground">{unitLabel}</span>
						</p>
					</div>
					<div class="text-right">
						<span
							class="inline-flex items-center rounded-full px-2.5 py-0.5 text-xs font-semibold {onHand <= 0
								? 'bg-destructive/12 text-destructive'
								: onHand <= 10
									? 'bg-amber-500/15 text-amber-700 dark:text-amber-300'
									: 'bg-emerald-500/12 text-emerald-700 dark:text-emerald-300'}"
						>
							{onHand <= 0 ? 'Out of stock' : onHand <= 10 ? 'Low stock' : 'In stock'}
						</span>
						<p class="mt-1 text-[11px] text-muted-foreground">
							{product.BatchCount ?? 0} active {(product.BatchCount ?? 0) === 1 ? 'batch' : 'batches'}
						</p>
					</div>
				</div>

				<!-- 3-Way Mode Switcher -->
				<div class="mt-4 grid grid-cols-3 gap-1 rounded-xl bg-muted/70 p-1">
					<button
						type="button"
						onclick={() => (activeTab = 'receive')}
						class="inline-flex items-center justify-center gap-1.5 rounded-lg px-2 py-2 text-xs font-semibold transition-all {activeTab === 'receive'
							? 'bg-card text-foreground shadow-xs'
							: 'text-muted-foreground hover:text-foreground'}"
					>
						<PackagePlus class="h-3.5 w-3.5" />
						Receive
					</button>
					<button
						type="button"
						onclick={() => (activeTab = 'adjust')}
						class="inline-flex items-center justify-center gap-1.5 rounded-lg px-2 py-2 text-xs font-semibold transition-all {activeTab === 'adjust'
							? 'bg-card text-foreground shadow-xs'
							: 'text-muted-foreground hover:text-foreground'}"
					>
						<SlidersHorizontal class="h-3.5 w-3.5" />
						Adjust
					</button>
					<button
						type="button"
						onclick={() => (activeTab = 'reorder')}
						class="inline-flex items-center justify-center gap-1.5 rounded-lg px-2 py-2 text-xs font-semibold transition-all {activeTab === 'reorder'
							? 'bg-card text-foreground shadow-xs'
							: 'text-muted-foreground hover:text-foreground'}"
					>
						<ShoppingCart class="h-3.5 w-3.5" />
						Reorder
					</button>
				</div>
			</div>

			<!-- Body -->
			<div class="flex-1 overflow-y-auto px-6 py-5">
				{#if activeTab === 'receive'}
					<form onsubmit={handleReceive} class="space-y-4">
						<p class="text-xs text-muted-foreground">
							Post incoming shelf or delivery stock as a FIFO batch right away without leaving Products.
						</p>
						<div class="grid grid-cols-2 gap-3">
							<div class="space-y-1.5">
								<Label for="qs-recv-qty">Quantity ({unitLabel})</Label>
								<Input id="qs-recv-qty" type="number" step="any" min="0.01" bind:value={recvQty} required />
							</div>
							<div class="space-y-1.5">
								<Label for="qs-recv-cost">Unit Cost ({$settings.currency_code})</Label>
								<Input id="qs-recv-cost" type="number" step="any" min="0" bind:value={recvUnitCost} />
							</div>
						</div>
						<div class="space-y-1.5">
							<Label>Location</Label>
							<Select bind:value={recvLocationId} options={locationOptions} placeholder="Select location" />
						</div>
						<div class="grid grid-cols-2 gap-3">
							<div class="space-y-1.5">
								<Label for="qs-recv-batch">Batch Code</Label>
								<Input id="qs-recv-batch" type="text" bind:value={recvBatchNumber} placeholder="Auto-generated" />
							</div>
							<div class="space-y-1.5">
								<Label for="qs-recv-exp">Expiry (optional)</Label>
								<DateInput id="qs-recv-exp" bind:value={recvExpiry} />
							</div>
						</div>
						<Button type="submit" disabled={submitting} class="btn-soothe mt-2 w-full">
							{#if submitting}
								<Loader2 class="mr-2 h-4 w-4 animate-spin" />
								Posting batch…
							{:else}
								<PackagePlus class="mr-2 h-4 w-4" />
								Receive +{recvQty || 0} {unitLabel}
							{/if}
						</Button>
					</form>
				{:else if activeTab === 'adjust'}
					<form onsubmit={handleAdjust} class="space-y-4">
						<p class="text-xs text-muted-foreground">
							Correct on-hand stock for damage, shrinkage, or cycle-count variances with an audit reason.
						</p>
						<div class="grid grid-cols-2 gap-2">
							<button
								type="button"
								onclick={() => (adjDirection = 'STOCK_IN')}
								class="flex items-center justify-center gap-1.5 rounded-xl border px-3 py-2.5 text-xs font-semibold transition-colors {adjDirection === 'STOCK_IN'
									? 'border-emerald-500/40 bg-emerald-500/12 text-emerald-700 dark:text-emerald-300'
									: 'border-border bg-card text-muted-foreground hover:text-foreground'}"
							>
								<Plus class="h-3.5 w-3.5" />
								Add Stock (+)
							</button>
							<button
								type="button"
								onclick={() => (adjDirection = 'STOCK_OUT')}
								class="flex items-center justify-center gap-1.5 rounded-xl border px-3 py-2.5 text-xs font-semibold transition-colors {adjDirection === 'STOCK_OUT'
									? 'border-destructive/40 bg-destructive/12 text-destructive'
									: 'border-border bg-card text-muted-foreground hover:text-foreground'}"
							>
								<Minus class="h-3.5 w-3.5" />
								Deduct Stock (−)
							</button>
						</div>
						<div class="grid grid-cols-2 gap-3">
							<div class="space-y-1.5">
								<Label for="qs-adj-qty">Quantity ({unitLabel})</Label>
								<Input id="qs-adj-qty" type="number" step="any" min="0.01" bind:value={adjQty} required />
							</div>
							<div class="space-y-1.5">
								<Label>Location</Label>
								<Select bind:value={adjLocationId} options={locationOptions} placeholder="Select location" />
							</div>
						</div>
						<div class="space-y-1.5">
							<Label>Audit Reason</Label>
							<Select bind:value={adjReason} options={reasonOptions} />
						</div>
						<div class="space-y-1.5">
							<Label for="qs-adj-notes">Notes (optional)</Label>
							<Input id="qs-adj-notes" type="text" bind:value={adjNotes} placeholder="e.g. 2 bottles damaged in transit" />
						</div>
						<Button type="submit" disabled={submitting} class="btn-soothe mt-2 w-full">
							{#if submitting}
								<Loader2 class="mr-2 h-4 w-4 animate-spin" />
								Saving adjustment…
							{:else}
								Apply {adjDirection === 'STOCK_IN' ? '+' : '−'}{adjQty || 0} {unitLabel} Adjustment
							{/if}
						</Button>
					</form>
				{:else}
					<form onsubmit={handleQuickPO} class="space-y-4">
						<p class="text-xs text-muted-foreground">
							Create a draft Purchase Order pre-filled with this product and its supplier — ready to send with a shareable link.
						</p>
						<div class="space-y-1.5">
							<Label>Supplier</Label>
							<Select bind:value={poSupplierId} options={supplierOptions} placeholder="Select supplier" />
						</div>
						<div class="grid grid-cols-2 gap-3">
							<div class="space-y-1.5">
								<Label for="qs-po-qty">Order Qty ({unitLabel})</Label>
								<Input id="qs-po-qty" type="number" step="any" min="1" bind:value={poQty} required />
							</div>
							<div class="space-y-1.5">
								<Label for="qs-po-price">Unit Cost ({$settings.currency_code})</Label>
								<Input id="qs-po-price" type="number" step="any" min="0" bind:value={poUnitPrice} />
							</div>
						</div>
						<div class="flex items-center justify-between rounded-xl border border-border/70 bg-muted/35 px-3.5 py-2.5 text-xs">
							<span class="text-muted-foreground">Estimated PO Total</span>
							<span class="num-mono font-semibold text-foreground">
								{money((parseFloat(String(poQty)) || 0) * (parseFloat(String(poUnitPrice)) || 0))}
							</span>
						</div>
						<Button type="submit" disabled={submitting} class="btn-soothe w-full">
							{#if submitting}
								<Loader2 class="mr-2 h-4 w-4 animate-spin" />
								Creating Draft PO…
							{:else}
								<ShoppingCart class="mr-2 h-4 w-4" />
								Create Draft Purchase Order
							{/if}
						</Button>
						<Button
							type="button"
							variant="outline"
							class="w-full"
							onclick={() => {
								open = false;
								goto(reorderHref(product.ID, { qty: Number(poQty) || 20, supplierId: Number(poSupplierId) || undefined }));
							}}
						>
							Open Full Multi-Item PO Builder
							<ArrowUpRight class="ml-1.5 h-3.5 w-3.5" />
						</Button>
					</form>
				{/if}
			</div>

			<!-- Footer Link -->
			<div class="border-t border-border/80 bg-muted/30 px-6 py-3.5">
				<a
					href={productHref(product, { tab: 'stock' })}
					onclick={() => (open = false)}
					class="inline-flex w-full items-center justify-between text-xs font-medium text-primary hover:underline"
				>
					<span class="inline-flex items-center gap-1.5">
						<Boxes class="h-3.5 w-3.5" />
						View full batch breakdown &amp; stock ledger
					</span>
					<ArrowUpRight class="h-3.5 w-3.5" />
				</a>
			</div>
		{/if}
	</Sheet.Content>
</Sheet.Root>
