<script lang="ts">
	import { DateInput } from '$lib/components/ui/date-input';
	import { replenishmentApi, suppliersApi, productsApi, unitsApi } from '$lib/api/resources';
	import type { Supplier, Product, PurchaseOrder, ProductUnit } from '$lib/types';
	import { formatCurrency } from '$lib/utils';
	import FormDrawer from '$lib/components/ui/form-drawer.svelte';
	import { Button } from '$lib/components/ui/button';
	import { Input } from '$lib/components/ui/input';
	import Select from '$lib/components/ui/select/select.svelte';
	import { settings } from '$lib/stores/settings';
	import { toast } from 'svelte-sonner';
	import { Plus, Trash2, ShoppingBag, Loader2, Star } from 'lucide-svelte';
	import { supplierPriceApi, type SupplierOffer } from '$lib/api/commerce';

	// Supplier price list per product: pre-fills cost, pack unit and MOQ for
	// the chosen supplier and lets the buyer compare vendors per base unit.
	let offersByProduct = $state<Record<number, SupplierOffer[]>>({});
	async function ensureOffers(productIdNum: number) {
		if (!productIdNum || offersByProduct[productIdNum]) return offersByProduct[productIdNum] ?? [];
		try {
			const list = await supplierPriceApi.list(productIdNum);
			offersByProduct = { ...offersByProduct, [productIdNum]: list };
			return list;
		} catch {
			offersByProduct = { ...offersByProduct, [productIdNum]: [] };
			return [];
		}
	}
	async function applySupplierPrice(index: number) {
		const line = items[index];
		const pid = Number(line?.productId);
		if (!pid || !supplierId) return;
		const offers = await ensureOffers(pid);
		const offer = offers.find((o) => String(o.SupplierID) === supplierId);
		if (!offer) return;
		const cur = items[index];
		if (!cur || cur.productId !== String(pid)) return;
		items[index] = {
			...cur,
			unitPrice: offer.Price,
			unitId: offer.UnitID ? String(offer.UnitID) : cur.unitId,
			orderedQuantity: offer.MinOrderQty > 0 ? Math.max(Number(cur.orderedQuantity) || 0, offer.MinOrderQty) : cur.orderedQuantity
		};
		items = [...items];
	}
	let lastSupplier = '';
	$effect(() => {
		const sid = supplierId;
		if (!sid || sid === lastSupplier) return;
		lastSupplier = sid;
		items.forEach((_, i) => void applySupplierPrice(i));
	});

	type POItemDraft = {
		productId: string;
		orderedQuantity: number;
		unitPrice: number;
		unitId: string;
	};

	let {
		open = $bindable(false),
		oncreated,
		prefill = null
	}: {
		open: boolean;
		oncreated: (po: PurchaseOrder) => void | Promise<void>;
		/** Start the order for one product, e.g. from a low-stock alert. */
		prefill?: { productId: number; qty?: number; supplierId?: number } | null;
	} = $props();

	let suppliers = $state<Supplier[]>([]);
	let products = $state<Product[]>([]);
	let productUnitsByProduct = $state<Record<number, ProductUnit[]>>({});
	let loadingCatalog = $state(false);
	let submitting = $state(false);

	let supplierId = $state('');
	let orderDate = $state('');
	let expectedDeliveryDate = $state('');
	let items = $state<POItemDraft[]>([]);

	const formId = 'create-po-drawer-form';
	const todayDateInput = () => new Date().toISOString().slice(0, 10);

	async function ensureUnitsForProduct(productIdNum: number) {
		if (!productIdNum || productUnitsByProduct[productIdNum]) return;
		try {
			const list = await unitsApi.productUnits(productIdNum, { includeCompatible: true });
			productUnitsByProduct = {
				...productUnitsByProduct,
				[productIdNum]: Array.isArray(list) ? list.filter((u) => u.IsActive !== false) : []
			};
		} catch {
			productUnitsByProduct = { ...productUnitsByProduct, [productIdNum]: [] };
		}
	}

	function resetForm() {
		supplierId = suppliers[0] ? String(suppliers[0].ID) : '';
		orderDate = todayDateInput();
		expectedDeliveryDate = '';
		const pre = prefill ? products.find((p) => p.ID === prefill.productId) : undefined;
		if (pre) {
			const sup = prefill?.supplierId ?? pre.SupplierID;
			if (sup && suppliers.some((s) => s.ID === sup)) supplierId = String(sup);
			items = [
				{
					productId: String(pre.ID),
					orderedQuantity: Math.max(1, Math.ceil(prefill?.qty ?? 1)),
					unitPrice: pre.PurchasePrice ?? 0,
					unitId: ''
				}
			];
			void ensureUnitsForProduct(pre.ID);
			void applySupplierPrice(0);
			return;
		}
		const defaultProduct = products[0];
		items = [
			{
				productId: defaultProduct ? String(defaultProduct.ID) : '',
				orderedQuantity: 1,
				unitPrice: defaultProduct?.PurchasePrice ?? 0,
				unitId: ''
			}
		];
		if (defaultProduct) void ensureUnitsForProduct(defaultProduct.ID);
	}

	async function ensurePrefillProduct() {
		if (!prefill || products.some((p) => p.ID === prefill.productId)) return;
		try {
			const p = await productsApi.get(prefill.productId);
			if (p?.ID) products = [p, ...products];
		} catch {
			/* product not readable: fall back to the normal empty form */
		}
	}

	async function loadCatalogRefs() {
		if (suppliers.length > 0 && products.length > 0) {
			await ensurePrefillProduct();
			if (!orderDate || prefill) resetForm();
			return;
		}
		loadingCatalog = true;
		try {
			const [supRes, prodRes] = await Promise.all([
				suppliersApi.list().catch(() => []),
				productsApi.list(1, 200).catch(() => ({ products: [] }))
			]);
			suppliers = Array.isArray(supRes) ? supRes : [];
			products = Array.isArray(prodRes?.products) ? prodRes.products : [];
			await ensurePrefillProduct();
			resetForm();
		} finally {
			loadingCatalog = false;
		}
	}

	$effect(() => {
		if (open) {
			void loadCatalogRefs();
		}
	});

	const supplierOptions = $derived(
		suppliers.map((s) => ({ value: String(s.ID), label: s.Name }))
	);

	const productOptions = $derived(
		products.map((p) => ({
			value: String(p.ID),
			label: `${p.Name} (${p.SKU})`
		}))
	);

	function formatFactor(v: number): string {
		if (!Number.isFinite(v)) return '1';
		return Number(v.toFixed(6)).toString();
	}

	function getBaseSymbol(product: Product | undefined): string {
		if (!product) return 'base';
		const withUnit = product as Product & { BaseUnit?: { Symbol?: string }; BaseUnitSymbol?: string };
		return withUnit.BaseUnit?.Symbol || withUnit.BaseUnitSymbol || 'base';
	}

	function getUnitOptionsForProduct(productIdStr: string) {
		const prod = products.find((p) => String(p.ID) === productIdStr);
		const baseSym = getBaseSymbol(prod);
		const list = productUnitsByProduct[Number(productIdStr)] || [];
		return [
			{ value: '', label: `Base (${baseSym})` },
			...list.map((pu) => ({
				value: String(pu.UnitID),
				label: `${pu.Unit?.Name ?? pu.Unit?.Symbol ?? `Unit #${pu.UnitID}`} · ${formatFactor(pu.Factor)} ${baseSym}${pu.Derived ? ' (auto)' : ''}`
			}))
		];
	}

	function getLineFactor(item: POItemDraft): { factor: number; symbol: string; baseSym: string } {
		const prod = products.find((p) => String(p.ID) === item.productId);
		const baseSym = getBaseSymbol(prod);
		if (!item.unitId) return { factor: 1, symbol: baseSym, baseSym };
		const list = productUnitsByProduct[Number(item.productId)] || [];
		const match = list.find((pu) => String(pu.UnitID) === item.unitId);
		if (!match) return { factor: 1, symbol: baseSym, baseSym };
		return {
			factor: match.Factor > 0 ? match.Factor : 1,
			symbol: match.Unit?.Symbol || match.Unit?.Name || baseSym,
			baseSym
		};
	}

	function handleProductChange(index: number, nextProductId: string) {
		const matched = products.find((p) => String(p.ID) === nextProductId);
		items[index] = {
			...items[index],
			productId: nextProductId,
			unitId: '',
			unitPrice: matched ? Number(matched.PurchasePrice || 0) : items[index].unitPrice
		};
		items = [...items];
		if (matched) {
			void ensureUnitsForProduct(matched.ID);
			void applySupplierPrice(index);
		}
	}

	function handleUnitChange(index: number, nextUnitId: string) {
		const line = items[index];
		const prod = products.find((p) => String(p.ID) === line.productId);
		const baseCost = Number(prod?.PurchasePrice || 0);
		let nextCost = baseCost;
		if (nextUnitId) {
			const list = productUnitsByProduct[Number(line.productId)] || [];
			const pu = list.find((u) => String(u.UnitID) === nextUnitId);
			if (pu) {
				nextCost =
					pu.PurchasePrice > 0
						? pu.PurchasePrice
						: Math.round(baseCost * (pu.Factor > 0 ? pu.Factor : 1) * 100) / 100;
			}
		}
		items[index] = {
			...line,
			unitId: nextUnitId,
			unitPrice: nextCost
		};
		items = [...items];
	}

	function addLine() {
		const fallback = products[0];
		items = [
			...items,
			{
				productId: fallback ? String(fallback.ID) : '',
				orderedQuantity: 1,
				unitPrice: fallback?.PurchasePrice ?? 0,
				unitId: ''
			}
		];
		if (fallback) void ensureUnitsForProduct(fallback.ID);
	}

	function removeLine(index: number) {
		if (items.length <= 1) return;
		items = items.filter((_, i) => i !== index);
	}

	const grandTotal = $derived(
		items.reduce(
			(sum, line) => sum + (Number(line.orderedQuantity) || 0) * (Number(line.unitPrice) || 0),
			0
		)
	);

	async function handleSubmit(e: SubmitEvent) {
		e.preventDefault();
		if (!supplierId) {
			toast.error('Please select a supplier');
			return;
		}
		if (!orderDate) {
			toast.error('Order date is required');
			return;
		}
		const validItems = items.filter((l) => l.productId && Number(l.orderedQuantity) > 0);
		if (validItems.length === 0) {
			toast.error('Add at least one line item with a valid product and positive quantity');
			return;
		}

		submitting = true;
		try {
			const created = await replenishmentApi.createPO({
				supplierId: Number(supplierId),
				orderDate: new Date(`${orderDate}T00:00:00Z`).toISOString(),
				...(expectedDeliveryDate
					? { expectedDeliveryDate: new Date(`${expectedDeliveryDate}T00:00:00Z`).toISOString() }
					: {}),
				items: validItems.map((l) => ({
					productId: Number(l.productId),
					orderedQuantity: Number(l.orderedQuantity),
					unitPrice: Number(l.unitPrice || 0),
					...(l.unitId ? { unitId: Number(l.unitId) } : {})
				}))
			});
			toast.success('Purchase Order created');
			open = false;
			resetForm();
			await oncreated(created);
		} catch (err: unknown) {
			const msg =
				(err as { response?: { data?: { error?: string } }; message?: string })?.response?.data
					?.error || 'Failed to create purchase order';
			toast.error('Create PO failed', { description: msg });
		} finally {
			submitting = false;
		}
	}
</script>

<FormDrawer
	bind:open
	size="xl"
	overline="Procurement · Purchase Order"
	title="New Purchase Order"
	subtitle="Order in coils, cartons, meters, cm, or base stock units — costs & stock convert automatically on receipt."
	icon={ShoppingBag}
>
	{#if loadingCatalog}
		<div class="flex items-center justify-center gap-2 py-12 text-sm text-muted-foreground">
			<Loader2 class="h-4 w-4 animate-spin text-primary" />
			Loading suppliers & products…
		</div>
	{:else}
		<form id={formId} method="POST" onsubmit={handleSubmit} class="space-y-5">
			<fieldset class="form-section space-y-4">
				<legend class="form-legend">Order Header</legend>
				<div class="grid grid-cols-1 gap-4 sm:grid-cols-3">
					<div>
						<label class="field-label">
							Supplier <span class="text-danger" aria-hidden="true">*</span>
						</label>
						<Select
							bind:value={supplierId}
							options={supplierOptions}
							placeholder="Choose supplier"
							style="h-10"
						/>
					</div>
					<div>
						<label for="po-order-date" class="field-label">
							Order Date <span class="text-danger" aria-hidden="true">*</span>
						</label>
						<DateInput id="po-order-date" bind:value={orderDate} clearable={false} />
					</div>
					<div>
						<label for="po-expected-date" class="field-label">Expected Delivery</label>
						<DateInput
							id="po-expected-date"
							bind:value={expectedDeliveryDate}
							min={orderDate}
							placeholder="Not set"
							presets={[{ label: '+3 days', days: 3 }, { label: '+1 week', days: 7 }, { label: '+2 weeks', days: 14 }]}
						/>
					</div>
				</div>
			</fieldset>

			<fieldset class="form-section space-y-3">
				<div class="flex items-center justify-between gap-2">
					<legend class="form-legend mb-0">Order Line Items ({items.length})</legend>
					<Button type="button" size="sm" variant="outline" class="h-8 gap-1.5" onclick={addLine}>
						<Plus class="h-3.5 w-3.5" />
						Add Item
					</Button>
				</div>

				<div class="space-y-3">
					{#each items as item, idx (idx)}
						{@const lineSubtotal =
							(Number(item.orderedQuantity) || 0) * (Number(item.unitPrice) || 0)}
						{@const unitInfo = getLineFactor(item)}
						{@const baseQty =
							Math.round((Number(item.orderedQuantity) || 0) * unitInfo.factor * 1000000) / 1000000}
						{@const unitBaseCost =
							unitInfo.factor > 0 ? (Number(item.unitPrice) || 0) / unitInfo.factor : 0}
						<div class="space-y-3 rounded-xl border border-border/70 bg-background/45 p-3.5">
							<div class="flex items-start justify-between gap-2">
								<div class="min-w-0 flex-1">
									<label class="field-label">Product #{idx + 1}</label>
									<Select
										value={item.productId}
										options={productOptions}
										placeholder="Select product"
										style="h-10"
										onchange={(val) => handleProductChange(idx, val)}
									/>
								</div>
								<Button
									type="button"
									size="icon"
									variant="ghost"
									class="mt-6 h-9 w-9 shrink-0 text-danger hover:bg-danger/10"
									disabled={items.length <= 1}
									onclick={() => removeLine(idx)}
									aria-label="Remove line"
								>
									<Trash2 class="h-4 w-4" />
								</Button>
							</div>

							<div class="grid grid-cols-2 gap-3 sm:grid-cols-3">
								<div>
									<label class="field-label" for={`po-qty-${idx}`}>Qty</label>
									<Input
										id={`po-qty-${idx}`}
										type="number"
										inputmode="decimal"
										min="0.0001"
										step="any"
										bind:value={item.orderedQuantity}
										class="glass-input num-mono h-10 px-2.5 text-sm"
										required
									/>
								</div>
								<div>
									<label class="field-label" for={`po-cost-${idx}`}>
										Cost / {unitInfo.symbol} ({$settings.currency_symbol})
									</label>
									<Input
										id={`po-cost-${idx}`}
										type="number"
										inputmode="decimal"
										min="0"
										step="any"
										bind:value={item.unitPrice}
										class="glass-input num-mono h-10 px-2.5 text-sm"
										required
									/>
								</div>
								<div class="col-span-2 sm:col-span-1">
									<label class="field-label">Purchase Unit</label>
									<Select
										value={item.unitId}
										options={getUnitOptionsForProduct(item.productId)}
										placeholder="Base unit"
										style="h-10"
										onchange={(val) => handleUnitChange(idx, val)}
									/>
								</div>
							</div>

							<div class="flex flex-wrap items-center justify-between gap-2 border-t border-border/50 pt-2 text-xs">
								<span class="text-muted-foreground">
									{#if item.unitId && unitInfo.factor !== 1}
										<span class="rounded bg-sky-500/10 px-1.5 py-0.5 font-mono text-[11px] font-medium text-sky-700">
											{item.orderedQuantity || 0} {unitInfo.symbol} = {baseQty} {unitInfo.baseSym}
										</span>
										<span class="ml-1.5 num-mono text-[11px]">
											({formatCurrency(unitBaseCost)}/{unitInfo.baseSym})
										</span>
									{:else}
										Line subtotal
									{/if}
								</span>
								<span class="num-mono font-semibold text-foreground">
									{formatCurrency(lineSubtotal)}
								</span>
							</div>
							{#if (offersByProduct[Number(item.productId)] ?? []).length > 1}
								<div class="rounded-lg bg-muted/40 p-2 text-[11px]">
									<p class="mb-1 font-medium text-muted-foreground">Compare suppliers (per base unit)</p>
									<ul class="space-y-0.5">
										{#each offersByProduct[Number(item.productId)] as o (o.ID)}
											<li class="flex items-center justify-between gap-2 {String(o.SupplierID) === supplierId ? 'font-semibold text-foreground' : 'text-muted-foreground'}">
												<span class="flex items-center gap-1">
													{#if o.IsPreferred}<Star class="h-3 w-3 fill-amber-400 text-amber-500" />{/if}
													{o.SupplierName}
													{#if o.IsCheapest}<span class="rounded bg-emerald-500/12 px-1 text-[10px] text-emerald-700">cheapest</span>{/if}
													{#if o.LeadTimeDays}<span class="opacity-70">· {o.LeadTimeDays}d</span>{/if}
													{#if o.MinOrderQty}<span class="opacity-70">· MOQ {o.MinOrderQty}</span>{/if}
												</span>
												<span class="flex items-center gap-2">
													<span class="num-mono">{formatCurrency(o.BaseUnitPrice)}</span>
													{#if String(o.SupplierID) !== supplierId}
														<button type="button" class="text-primary hover:underline" onclick={() => (supplierId = String(o.SupplierID))}>Use</button>
													{/if}
												</span>
											</li>
										{/each}
									</ul>
								</div>
							{/if}
						</div>
					{/each}
				</div>
			</fieldset>
		</form>
	{/if}

	{#snippet footer()}
		<div class="flex flex-wrap items-center justify-between gap-3">
			<div>
				<p class="text-[11px] font-medium text-muted-foreground uppercase">Estimated Total</p>
				<p class="font-display text-lg font-bold text-foreground num-mono">
					{formatCurrency(grandTotal)}
				</p>
			</div>
			<div class="flex items-center gap-2">
				<Button
					type="button"
					variant="outline"
					onclick={() => (open = false)}
					disabled={submitting}
				>
					Cancel
				</Button>
				<Button
					type="submit"
					form={formId}
					class="btn-soothe h-10 px-5"
					disabled={submitting || loadingCatalog}
				>
					{#if submitting}
						<Loader2 class="mr-2 h-4 w-4 animate-spin" />
						Creating…
					{:else}
						Create Purchase Order
					{/if}
				</Button>
			</div>
		</div>
	{/snippet}
</FormDrawer>
