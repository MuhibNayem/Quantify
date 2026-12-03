<script lang="ts">
	import { Button } from '$lib/components/ui/button';
	import { X, Minus, Plus, Tag, Layers, RotateCcw, ShieldAlert } from 'lucide-svelte';
	import { formatCurrency } from '$lib/utils';
	import { t } from '$lib/i18n';
	import type { ProductUnit } from '$lib/types';

	type PosProductLike = {
		ID: number;
		Name: string;
		SellingPrice: number;
		PurchasePrice?: number;
		CategoryID?: number;
		SubCategoryID?: number;
		BaseUnitSymbol?: string;
		AllowFractional?: boolean;
	};

	type PosCartItem = PosProductLike & {
		id: number;
		lineKey: string;
		quantity: number;
		units?: ProductUnit[];
		unitId?: number;
		unitFactor: number;
		unitSymbol?: string;
		explicitUnitPrice?: number;
		unitPrice?: number;
		overrideUnitPrice?: number;
		overrideReason?: string;
		overrideApprovalCode?: string;
		saveAsCustomerPrice?: boolean;
	};

	type PriceOverridePatch = {
		overrideUnitPrice?: number;
		overrideReason?: string;
		overrideApprovalCode?: string;
		saveAsCustomerPrice?: boolean;
	};

	type Props = {
		cart: PosCartItem[];
		getProductPrice: (
			product: PosProductLike,
			factor?: number,
			explicitUnitPrice?: number
		) => { price: number; originalPrice: number; discountName?: string };
		getLinePrice: (item: PosCartItem) => number;
		getLineBasePrice: (item: PosCartItem) => number;
		priceOverrideAvailable?: boolean;
		priceOverrideRequireReason?: boolean;
		priceOverrideMaxDiscountPct?: number;
		priceOverrideMinMarginPct?: number;
		canOverrideBelowCost?: boolean;
		canSaveCustomerPrice?: boolean;
		hasSelectedCustomer?: boolean;
		onRemove: (lineKey: string) => void;
		onUpdateQuantity: (lineKey: string, quantity: number) => void;
		onUpdateUnit: (lineKey: string, unitId: number | undefined) => void;
		onAddAnotherUnit: (lineKey: string) => void;
		onUpdatePriceOverride: (lineKey: string, patch: PriceOverridePatch) => void;
		onClear: () => void;
	};

	let {
		cart,
		getProductPrice,
		getLinePrice,
		getLineBasePrice,
		priceOverrideAvailable = false,
		priceOverrideRequireReason = true,
		priceOverrideMaxDiscountPct = 25,
		priceOverrideMinMarginPct = 0,
		canOverrideBelowCost = false,
		canSaveCustomerPrice = false,
		hasSelectedCustomer = false,
		onRemove,
		onUpdateQuantity,
		onUpdateUnit,
		onAddAnotherUnit,
		onUpdatePriceOverride,
		onClear
	}: Props = $props();

	let editingKey = $state<string | null>(null);
	let draftPrice = $state<string>('');
	let draftReason = $state<string>('');
	let draftApprovalCode = $state<string>('');
	let draftSaveCustomerPrice = $state<boolean>(false);

	function openOverrideEditor(item: PosCartItem) {
		if (editingKey === item.lineKey) {
			editingKey = null;
			return;
		}
		editingKey = item.lineKey;
		const current = item.overrideUnitPrice ?? getLinePrice(item);
		draftPrice = Number.isFinite(current) ? String(current) : '0';
		draftReason = item.overrideReason ?? '';
		draftApprovalCode = item.overrideApprovalCode ?? '';
		draftSaveCustomerPrice = Boolean(item.saveAsCustomerPrice);
	}

	function applyOverride(item: PosCartItem) {
		const parsed = parseFloat(draftPrice);
		if (!Number.isFinite(parsed) || parsed < 0) return;
		onUpdatePriceOverride(item.lineKey, {
			overrideUnitPrice: parsed,
			overrideReason: draftReason.trim(),
			overrideApprovalCode: draftApprovalCode.trim().toUpperCase(),
			saveAsCustomerPrice: hasSelectedCustomer && canSaveCustomerPrice && draftSaveCustomerPrice
		});
		editingKey = null;
	}

	function resetOverride(item: PosCartItem) {
		onUpdatePriceOverride(item.lineKey, {
			overrideUnitPrice: undefined,
			overrideReason: '',
			overrideApprovalCode: '',
			saveAsCustomerPrice: false
		});
		if (editingKey === item.lineKey) editingKey = null;
	}

	function estimatedUnitCost(item: PosCartItem): number {
		const baseCost = Number(item.PurchasePrice ?? 0);
		const factor = Number(item.unitFactor ?? 1);
		return baseCost > 0 ? Math.round(baseCost * factor * 10000) / 10000 : 0;
	}

	function needsManagerApproval(item: PosCartItem, candidatePrice: number): boolean {
		const basePrice = getLineBasePrice(item);
		const cost = estimatedUnitCost(item);
		if (cost > 0 && candidatePrice < cost) return true;
		if (cost > 0 && priceOverrideMinMarginPct > 0 && priceOverrideMinMarginPct < 100) {
			const minFloor = cost / (1 - priceOverrideMinMarginPct / 100);
			if (candidatePrice < minFloor) return true;
		}
		if (basePrice > 0 && candidatePrice < basePrice) {
			const discPct = ((basePrice - candidatePrice) / basePrice) * 100;
			if (discPct > priceOverrideMaxDiscountPct) return true;
		}
		return false;
	}

	function formatQty(v: number): string {
		if (!Number.isFinite(v)) return '0';
		return Number(v.toFixed(4)).toString();
	}
</script>

<div class="panel overflow-hidden" data-animate="fade-up" style="animation-delay:200ms">
	<div class="panel-header">
		<div>
			<h3 class="section-title">{$t('pos.cart.title')}</h3>
			<p class="mt-0.5 text-xs text-muted-foreground">
				{cart.length === 0
					? $t('pos.cart.empty_desc')
					: $t('pos.cart.items_desc', { count: cart.length, s: cart.length > 1 ? 's' : '' })}
			</p>
		</div>

		{#if cart.length > 0}
			<Button
				variant="ghost"
				size="sm"
				class="h-8 rounded-lg px-2.5 text-xs text-muted-foreground hover:bg-danger/10 hover:text-danger"
				onclick={onClear}
			>
				{$t('pos.cart.clear_btn')}
			</Button>
		{/if}
	</div>

	<div class="custom-scrollbar max-h-[28rem] overflow-auto">
		{#if cart.length === 0}
			<div class="px-4 py-10 text-center text-sm text-muted-foreground">
				{$t('pos.cart.empty_state')}
			</div>
		{:else}
			<table class="ledger-table min-w-[30rem]">
				<thead>
					<tr>
						<th class="w-8"></th>
						<th class="w-1/3 min-w-[8rem]">{$t('pos.cart.table.product')}</th>
						<th>{$t('pos.cart.table.price')}</th>
						<th class="min-w-[5rem]">{$t('pos.cart.table.qty')}</th>
						<th class="text-right">{$t('pos.cart.table.total')}</th>
					</tr>
				</thead>

				<tbody>
					{#each cart as item (item.lineKey)}
						{@const factor = item.unitFactor || 1}
						{@const { price, originalPrice, discountName } = getProductPrice(
							item,
							factor,
							item.explicitUnitPrice
						)}
						{@const unitPrice = getLinePrice(item)}
						{@const baseLinePrice = getLineBasePrice(item)}
						{@const hasOverride = item.overrideUnitPrice != null}
						{@const isEditing = editingKey === item.lineKey}
						{@const draftNum = parseFloat(draftPrice)}
						{@const draftRequiresApproval =
							Number.isFinite(draftNum) && draftNum >= 0 && needsManagerApproval(item, draftNum)}
						<tr>
							<td class="text-right align-top">
								<button
									type="button"
									class="inline-flex h-6 w-6 items-center justify-center rounded-md text-muted-foreground transition-colors hover:bg-danger/10 hover:text-danger"
									onclick={() => onRemove(item.lineKey)}
									aria-label="Remove item"
								>
									<X class="h-3 w-3" />
								</button>
							</td>
							<td class="min-w-0 align-top whitespace-normal">
								<div
									class="line-clamp-2 text-[0.8125rem] font-medium break-words hyphens-auto text-foreground"
									style="display: -webkit-box; -webkit-line-clamp: 8; -webkit-box-orient: vertical; overflow: hidden; word-break: break-word;"
								>
									{item.Name}
								</div>

								<div class="mt-0.5 flex flex-wrap items-center gap-1.5 text-[0.7rem] text-muted-foreground">
									<span class="num-mono">#{item.id}</span>
									{#if discountName && !hasOverride}
										<span class="text-[0.65rem] font-medium text-success">({discountName})</span>
									{/if}
									{#if hasOverride}
										<span class="badge-warning px-1.5 py-0 text-[0.625rem]">Bargained</span>
									{/if}
									{#if item.unitId && factor !== 1}
										<span class="num-mono text-[0.65rem] text-muted-foreground">
											= {formatQty(item.quantity * factor)} {item.BaseUnitSymbol || 'base'}
										</span>
									{/if}
								</div>

								{#if item.units && item.units.length > 0}
									<button
										type="button"
										class="mt-1 inline-flex items-center gap-1 text-[0.65rem] font-medium text-primary hover:underline"
										onclick={() => onAddAnotherUnit(item.lineKey)}
										title="Sell this product in an additional unit on the same receipt"
									>
										<Layers class="h-3 w-3" />
										+ Add another unit
									</button>
								{/if}
							</td>

							<td
								class="num-mono min-w-[9rem] align-top text-[0.8125rem] whitespace-nowrap text-foreground"
							>
								<div class="flex items-start justify-between gap-1.5">
									<div>
										{#if hasOverride}
											<div class="flex flex-col">
												<span class="text-[0.65rem] text-muted-foreground line-through"
													>{formatCurrency(baseLinePrice)}</span
												>
												<span class="font-semibold text-warning">{formatCurrency(unitPrice)}</span>
											</div>
										{:else if price < originalPrice && unitPrice === price}
											<div class="flex flex-col">
												<span class="text-[0.65rem] text-muted-foreground line-through"
													>{formatCurrency(originalPrice)}</span
												>
												<span class="font-semibold text-primary">{formatCurrency(price)}</span>
											</div>
										{:else}
											<span class="font-semibold">{formatCurrency(unitPrice)}</span>
										{/if}
										{#if item.unitSymbol || item.BaseUnitSymbol}
											<span class="text-[0.65rem] text-muted-foreground">
												/ {item.unitSymbol || item.BaseUnitSymbol}
											</span>
										{/if}
									</div>

									{#if priceOverrideAvailable}
										<div class="flex items-center gap-0.5">
											<button
												type="button"
												class="inline-flex h-6 w-6 items-center justify-center rounded-md text-muted-foreground transition-colors hover:bg-primary/10 hover:text-primary"
												onclick={() => openOverrideEditor(item)}
												aria-label="Negotiate custom price"
												title="Bargain / override line unit price"
											>
												<Tag class="h-3 w-3" />
											</button>
											{#if hasOverride}
												<button
													type="button"
													class="inline-flex h-6 w-6 items-center justify-center rounded-md text-muted-foreground transition-colors hover:bg-danger/10 hover:text-danger"
													onclick={() => resetOverride(item)}
													aria-label="Reset custom price"
													title="Reset to catalog price"
												>
													<RotateCcw class="h-3 w-3" />
												</button>
											{/if}
										</div>
									{/if}
								</div>

								{#if item.units && item.units.length > 0}
									<select
										class="glass-input mt-1 h-7 w-full min-w-[7.5rem] cursor-pointer rounded-md px-1.5 text-[0.7rem]"
										value={item.unitId ?? ''}
										onchange={(e) => {
											const v = e.currentTarget.value;
											onUpdateUnit(item.lineKey, v ? Number(v) : undefined);
										}}
									>
										<option value="">
											{$t('pos.cart.base_unit')}
											{#if item.BaseUnitSymbol}({item.BaseUnitSymbol}){/if}
										</option>
										{#each item.units as u (u.UnitID)}
											<option value={u.UnitID}>
												{u.Unit?.Name ?? u.Unit?.Symbol ?? u.UnitID}
												{#if u.Price > 0}· {formatCurrency(u.Price)}{/if}
											</option>
										{/each}
									</select>
								{/if}
							</td>

							<!-- Quantity input -->
							<td class="min-w-[6.5rem] align-top">
								<div class="flex items-center gap-1">
									<button
										type="button"
										class="inline-flex h-8 w-7 shrink-0 items-center justify-center rounded-md border border-border text-muted-foreground transition-colors hover:bg-muted hover:text-foreground"
										onclick={() => onUpdateQuantity(item.lineKey, item.quantity - 1)}
										aria-label="Decrease quantity"
									>
										<Minus class="h-3 w-3" />
									</button>
									<input
										type="number"
										class="glass-input num-mono h-8 w-full min-w-[3.75rem] rounded-md px-1 text-center text-[0.8125rem]"
										min={item.AllowFractional ? '0.0001' : '1'}
										step={item.AllowFractional ? 'any' : '1'}
										value={item.quantity}
										onchange={(e) =>
											onUpdateQuantity(item.lineKey, parseFloat(e.currentTarget.value))}
									/>
									<button
										type="button"
										class="inline-flex h-8 w-7 shrink-0 items-center justify-center rounded-md border border-border text-muted-foreground transition-colors hover:bg-muted hover:text-foreground"
										onclick={() => onUpdateQuantity(item.lineKey, item.quantity + 1)}
										aria-label="Increase quantity"
									>
										<Plus class="h-3 w-3" />
									</button>
								</div>
							</td>

							<td
								class="col-num min-w-[8rem] align-top font-semibold whitespace-nowrap text-foreground"
							>
								{formatCurrency(unitPrice * item.quantity)}
							</td>
						</tr>

						{#if isEditing}
							<tr class="bg-muted/35">
								<td colspan="5" class="px-3 py-2.5">
									<div class="space-y-2.5 text-xs">
										<div class="flex flex-wrap items-center justify-between gap-2">
											<span class="font-semibold text-foreground">
												Negotiate Unit Price · {item.Name}
											</span>
											<span class="num-mono text-[0.7rem] text-muted-foreground">
												Catalog: {formatCurrency(baseLinePrice)}
												{#if estimatedUnitCost(item) > 0}
													· Est. Cost: {formatCurrency(estimatedUnitCost(item))}
												{/if}
											</span>
										</div>

										<div class="grid grid-cols-1 gap-2 sm:grid-cols-2">
											<div>
												<label
													class="mb-0.5 block text-[0.7rem] text-muted-foreground"
													for="override-price-{item.lineKey}"
												>
													Custom Unit Price
												</label>
												<input
													id="override-price-{item.lineKey}"
													type="number"
													min="0"
													step="any"
													bind:value={draftPrice}
													class="glass-input num-mono h-8 w-full rounded-md px-2 text-xs"
												/>
											</div>
											<div>
												<label
													class="mb-0.5 block text-[0.7rem] text-muted-foreground"
													for="override-reason-{item.lineKey}"
												>
													Reason {priceOverrideRequireReason ? '(required)' : '(optional)'}
												</label>
												<input
													id="override-reason-{item.lineKey}"
													type="text"
													placeholder="e.g. Bulk bargain, regular customer"
													bind:value={draftReason}
													class="glass-input h-8 w-full rounded-md px-2 text-xs"
												/>
											</div>
										</div>

										{#if !canOverrideBelowCost}
											<div
												class={draftRequiresApproval
													? 'flex flex-col gap-1.5 rounded-md border border-warning/40 bg-warning/10 p-2'
													: 'flex flex-col gap-1'}
											>
												{#if draftRequiresApproval}
													<div class="flex items-center gap-1.5 text-[0.7rem] font-medium text-warning">
														<ShieldAlert class="h-3.5 w-3.5 shrink-0" />
														Price breaches cashier floor/cap — enter a manager approval code
													</div>
												{:else}
													<label
														class="block text-[0.7rem] text-muted-foreground"
														for="override-code-{item.lineKey}"
													>
														Manager Approval Code (if required by batch cost / policy)
													</label>
												{/if}
												<input
													id="override-code-{item.lineKey}"
													type="text"
													placeholder="Manager approval code (e.g. OVR-8F3K2A9C)"
													bind:value={draftApprovalCode}
													class="glass-input num-mono h-8 w-full rounded-md px-2 text-xs uppercase"
												/>
											</div>
										{/if}

										{#if hasSelectedCustomer && canSaveCustomerPrice}
											<label class="flex cursor-pointer items-center gap-2 text-[0.75rem] text-foreground">
												<input
													type="checkbox"
													bind:checked={draftSaveCustomerPrice}
													class="h-3.5 w-3.5 rounded border-border"
												/>
												Save as this customer's default price for future sales
											</label>
										{/if}

										<div class="flex items-center justify-end gap-2">
											<Button
												type="button"
												size="sm"
												variant="ghost"
												class="h-7 px-2.5 text-xs"
												onclick={() => (editingKey = null)}
											>
												Cancel
											</Button>
											<Button
												type="button"
												size="sm"
												class="btn-soothe h-7 px-3 text-xs font-semibold"
												disabled={!(Number.isFinite(draftNum) && draftNum >= 0) ||
													(priceOverrideRequireReason && !draftReason.trim())}
												onclick={() => applyOverride(item)}
											>
												Apply Price
											</Button>
										</div>
									</div>
								</td>
							</tr>
						{/if}
					{/each}
				</tbody>
			</table>
		{/if}
	</div>
</div>
