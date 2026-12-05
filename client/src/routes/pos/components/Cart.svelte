<script lang="ts">
	import { tick } from 'svelte';
	import {
		X,
		Minus,
		Plus,
		Tag,
		RotateCcw,
		ShieldAlert,
		ShoppingBag,
		PauseCircle,
		KeyRound,
		Loader2
	} from 'lucide-svelte';
	import { formatCurrency } from '$lib/utils';
	import { t } from '$lib/i18n';
	import type { ProductUnit } from '$lib/types';
	import UnitPicker from './UnitPicker.svelte';
	import BatchSerialControl from './BatchSerialControl.svelte';
	import type { SellableBatches } from '$lib/api/commerce';

	type PosProductLike = {
		ID: number;
		Name: string;
		SKU?: string;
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
		batchId?: number;
		serialNumbers?: string[];
		SerialTracking?: string;
		WarrantyDays?: number;
	};

	type QuotedLine = {
		unitPrice: number;
		catalogUnitPrice: number;
		source: string;
		label: string;
		promotionName?: string;
		unitFactor?: number;
		baseQuantity?: number;
	};

	type PriceOverridePatch = {
		overrideUnitPrice?: number;
		overrideReason?: string;
		overrideApprovalCode?: string;
		saveAsCustomerPrice?: boolean;
	};

	type Props = {
		cart: PosCartItem[];
		quotedPrices?: Record<string, QuotedLine>;
		isQuoting?: boolean;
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
		priceOverrideAllowBelowCost?: boolean;
		canOverrideBelowCost?: boolean;
		canSaveCustomerPrice?: boolean;
		hasSelectedCustomer?: boolean;
		selectedLineKey?: string | null;
		editingKey?: string | null;
		isFocusedZone?: boolean;
		cartRegionEl?: HTMLDivElement | null;
		onZoneFocus?: () => void;
		onFocusScan?: () => void;
		onFocusPay?: () => void;
		onCycleUnit?: (direction?: 1 | -1) => void;
		onMoveSelection?: (delta: number) => void;
		onSelectLine?: (lineKey: string) => void;
		onRemove: (lineKey: string) => void;
		onUpdateQuantity: (lineKey: string, quantity: number) => void;
		onUpdateUnit: (lineKey: string, unitId: number | undefined) => void;
		onAddAnotherUnit: (lineKey: string) => void;
		onUpdatePriceOverride: (lineKey: string, patch: PriceOverridePatch) => void;
		onGenerateApprovalCode?: (
			item: PosCartItem,
			approvedPrice: number,
			reason: string
		) => Promise<string | null>;
		onHold?: () => void;
		onClear: () => void;
		batchInfo?: Record<number, SellableBatches>;
		onUpdateBatch?: (lineKey: string, batchId: number | undefined) => void;
		onUpdateSerials?: (lineKey: string, serials: string[]) => void;
	};

	let {
		cart,
		quotedPrices = {},
		isQuoting = false,
		getProductPrice,
		getLinePrice,
		getLineBasePrice,
		priceOverrideAvailable = false,
		priceOverrideRequireReason = true,
		priceOverrideMaxDiscountPct = 25,
		priceOverrideMinMarginPct = 0,
		priceOverrideAllowBelowCost = false,
		canOverrideBelowCost = false,
		canSaveCustomerPrice = false,
		hasSelectedCustomer = false,
		selectedLineKey = null,
		editingKey = $bindable<string | null>(null),
		isFocusedZone = false,
		cartRegionEl = $bindable<HTMLDivElement | null>(null),
		onZoneFocus,
		onFocusScan,
		onFocusPay,
		onCycleUnit,
		onMoveSelection,
		onSelectLine,
		onRemove,
		onUpdateQuantity,
		onUpdateUnit,
		onAddAnotherUnit,
		onUpdatePriceOverride,
		onGenerateApprovalCode,
		onHold,
		onClear,
		batchInfo = {},
		onUpdateBatch,
		onUpdateSerials
	}: Props = $props();

	let draftPrice = $state<string | number>('');
	let draftReason = $state<string>('');
	let draftApprovalCode = $state<string>('');
	let draftSaveCustomerPrice = $state<boolean>(false);
	let generatingCode = $state(false);
	let lastLoadedKey = $state<string | null>(null);
	let lineEls: Record<string, HTMLLIElement | undefined> = {};
	let qtyInputEls: Record<string, HTMLInputElement | undefined> = {};
	let priceInputEls: Record<string, HTMLInputElement | undefined> = {};
	let reasonInputEls: Record<string, HTMLInputElement | undefined> = {};

	function hydrateDraft(item: PosCartItem) {
		const current = item.overrideUnitPrice ?? getLinePrice(item);
		draftPrice = Number.isFinite(current) ? String(current) : '0';
		draftReason = item.overrideReason ?? '';
		draftApprovalCode = item.overrideApprovalCode ?? '';
		draftSaveCustomerPrice = Boolean(item.saveAsCustomerPrice);
		lastLoadedKey = item.lineKey;
	}

	function focusCartRegion() {
		void tick().then(() => cartRegionEl?.focus());
	}

	function focusLineQty(lineKey: string, initialDigit?: string) {
		const el = qtyInputEls[lineKey];
		if (!el) return;
		el.focus();
		el.select();
		if (initialDigit != null) {
			el.value = initialDigit;
		}
	}

	$effect(() => {
		if (selectedLineKey) {
			lineEls[selectedLineKey]?.scrollIntoView({ block: 'nearest' });
		}
	});

	$effect(() => {
		if (editingKey && editingKey !== lastLoadedKey) {
			const match = cart.find((i) => i.lineKey === editingKey);
			if (match) {
				hydrateDraft(match);
				const key = match.lineKey;
				void tick().then(() => {
					const input = priceInputEls[key];
					input?.focus();
					input?.select();
				});
			}
		} else if (!editingKey) {
			lastLoadedKey = null;
		}
	});

	function handleCartKeydown(e: KeyboardEvent) {
		const target = e.target as HTMLElement | null;
		const inInput = Boolean(target && ['INPUT', 'TEXTAREA', 'SELECT'].includes(target.tagName));
		if (inInput || cart.length === 0) return;

		const active = cart.find((i) => i.lineKey === selectedLineKey) ?? cart[cart.length - 1];
		if (!active) return;

		if (e.key === 'ArrowDown') {
			e.preventDefault();
			onMoveSelection?.(1);
		} else if (e.key === 'ArrowUp') {
			e.preventDefault();
			onMoveSelection?.(-1);
		} else if (e.key === '+' || e.key === '=') {
			e.preventDefault();
			onUpdateQuantity(active.lineKey, active.quantity + 1);
		} else if (e.key === '-') {
			e.preventDefault();
			if (active.quantity <= 1 && !active.AllowFractional) {
				onRemove(active.lineKey);
			} else {
				onUpdateQuantity(active.lineKey, active.quantity - 1);
			}
		} else if (e.key === 'q' || e.key === 'Q') {
			e.preventDefault();
			focusLineQty(active.lineKey);
		} else if (!e.altKey && !e.ctrlKey && !e.metaKey && /^[0-9]$/.test(e.key)) {
			e.preventDefault();
			focusLineQty(active.lineKey, e.key);
		} else if ((e.key === 'u' || e.key === 'U') && !e.altKey && !e.ctrlKey && !e.metaKey) {
			if (active.units && active.units.length > 0) {
				e.preventDefault();
				onCycleUnit?.(e.shiftKey ? -1 : 1);
			}
		} else if ((e.key === 'p' || e.key === 'P' || e.key === 'b' || e.key === 'B') && !e.altKey && !e.ctrlKey && !e.metaKey && priceOverrideAvailable) {
			e.preventDefault();
			openOverrideEditor(active);
		} else if (e.key === 'Delete' || e.key === 'Backspace') {
			e.preventDefault();
			onRemove(active.lineKey);
		} else if (e.key === 'Enter' || (e.key === 'Tab' && !e.shiftKey)) {
			e.preventDefault();
			onFocusPay?.();
		} else if (e.key === 'Escape') {
			e.preventDefault();
			if (editingKey) {
				editingKey = null;
			} else {
				onFocusScan?.();
			}
		} else if (e.key === 'ArrowLeft' || (e.key === 'Tab' && e.shiftKey)) {
			e.preventDefault();
			onFocusScan?.();
		}
	}

	function openOverrideEditor(item: PosCartItem) {
		if (editingKey === item.lineKey) {
			editingKey = null;
			return;
		}
		editingKey = item.lineKey;
		hydrateDraft(item);
		const key = item.lineKey;
		void tick().then(() => {
			const input = priceInputEls[key];
			input?.focus();
			input?.select();
		});
	}

	function applyOverride(item: PosCartItem) {
		const parsed = parseFloat(String(draftPrice ?? ''));
		if (!Number.isFinite(parsed) || parsed < 0) return;
		onUpdatePriceOverride(item.lineKey, {
			overrideUnitPrice: parsed,
			overrideReason: draftReason.trim(),
			overrideApprovalCode: draftApprovalCode.trim().toUpperCase(),
			saveAsCustomerPrice: hasSelectedCustomer && canSaveCustomerPrice && draftSaveCustomerPrice
		});
		editingKey = null;
		focusCartRegion();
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

	async function handleGenerateCode(item: PosCartItem) {
		if (!onGenerateApprovalCode || generatingCode) return;
		const parsed = parseFloat(String(draftPrice ?? ''));
		if (!Number.isFinite(parsed) || parsed < 0) return;
		generatingCode = true;
		try {
			const code = await onGenerateApprovalCode(item, parsed, draftReason.trim());
			if (code) {
				draftApprovalCode = code;
			}
		} finally {
			generatingCode = false;
		}
	}

	function estimatedUnitCost(item: PosCartItem): number {
		const baseCost = Number(item.PurchasePrice ?? 0);
		const factor = Number(item.unitFactor ?? 1);
		return baseCost > 0 ? Math.round(baseCost * factor * 10000) / 10000 : 0;
	}

	function isBelowCost(item: PosCartItem, candidatePrice: number): boolean {
		const cost = estimatedUnitCost(item);
		return cost > 0 && candidatePrice < cost;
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

	function formatFactor(v: number): string {
		if (!Number.isFinite(v)) return '1';
		return Number(v.toFixed(6)).toString();
	}

	const totalQtyCount = $derived(
		cart.reduce((sum, item) => sum + (Number.isFinite(item.quantity) ? item.quantity : 0), 0)
	);
</script>

<div
	bind:this={cartRegionEl}
	tabindex={cart.length > 0 ? 0 : -1}
	role="region"
	aria-label="Active cart — use arrow keys, plus or minus, Q for quantity, U for unit, P to bargain, Enter to pay"
	onfocus={() => onZoneFocus?.()}
	onkeydown={handleCartKeydown}
	class="flex min-h-[180px] flex-1 flex-col overflow-hidden outline-none transition-shadow {isFocusedZone
		? 'ring-2 ring-inset ring-primary/45'
		: ''}"
>
	<!-- Compact Cart Header -->
	<div class="flex items-center justify-between gap-2 border-b border-border/70 px-3 py-1.5">
		<div class="flex min-w-0 items-center gap-1.5">
			<h2 class="whitespace-nowrap text-[11px] font-semibold tracking-wider text-muted-foreground uppercase">
				Cart
			</h2>
			{#if isFocusedZone && cart.length > 0}
				<span class="hidden rounded bg-primary/12 px-1.5 py-0 font-mono text-[9px] font-semibold text-primary sm:inline">
					↑↓ · +/- · Q · U · P · ↵ Pay
				</span>
			{/if}
			{#if cart.length > 0}
				<span class="whitespace-nowrap rounded-full bg-primary/10 px-1.5 py-0.5 font-mono text-[10px] font-semibold text-primary">
					{cart.length} · {formatQty(totalQtyCount)} qty
				</span>
			{/if}
			{#if isQuoting}
				<span class="inline-flex items-center gap-1 text-[10px] text-primary">
					<Loader2 class="h-2.5 w-2.5 animate-spin" />
					Pricing…
				</span>
			{/if}
		</div>

		{#if cart.length > 0}
			<div class="flex shrink-0 items-center gap-1">
				{#if onHold}
					<button
						type="button"
						onclick={onHold}
						title="Park / Hold current sale (F6)"
						class="inline-flex h-6 items-center gap-1 rounded-md px-1.5 text-[11px] font-medium text-amber-700 transition hover:bg-amber-500/12"
					>
						<PauseCircle class="h-3 w-3 text-amber-600" />
						<span>Hold</span>
						<kbd class="rounded border border-border bg-muted px-1 font-mono text-[9px] text-muted-foreground">F6</kbd>
					</button>
				{/if}
				<button
					type="button"
					onclick={onClear}
					class="inline-flex h-6 items-center gap-1 rounded-md px-1.5 text-[11px] font-medium text-muted-foreground transition hover:bg-destructive/10 hover:text-destructive"
				>
					<span>Clear</span>
					<kbd class="rounded border border-border bg-muted px-1 font-mono text-[9px]">F9</kbd>
				</button>
			</div>
		{/if}
	</div>

	<!-- High-Density Cart Ledger -->
	<div class="custom-scrollbar min-h-0 flex-1 overflow-y-auto">
		{#if cart.length === 0}
			<div class="flex h-full min-h-36 flex-col items-center justify-center px-4 py-6 text-center">
				<ShoppingBag class="h-6 w-6 text-muted-foreground/50" />
				<p class="mt-2 text-xs font-semibold text-foreground">Ready for next customer</p>
				<p class="mt-0.5 text-[11px] text-muted-foreground">
					Scan barcode or type <kbd class="rounded border border-border bg-muted px-1 font-mono text-[10px]">5*SKU</kbd> + <kbd class="rounded border border-border bg-muted px-1 font-mono text-[10px]">Enter</kbd>
				</p>
			</div>
		{:else}
			<ul class="divide-y divide-border/55" role="list">
				{#each cart as item (item.lineKey)}
					{@const factor = item.unitFactor || 1}
					{@const { price, originalPrice, discountName } = getProductPrice(
						item,
						factor,
						item.explicitUnitPrice
					)}
					{@const quoted = quotedPrices[item.lineKey]}
					{@const isContractPrice =
						Boolean(quoted && (quoted.source === 'price_book' || quoted.source === 'customer_price'))}
					{@const contractLabel =
						quoted?.source === 'customer_price'
							? 'Customer Rate'
							: quoted?.label || 'Contract'}
					{@const catalogReferencePrice = quoted?.catalogUnitPrice ?? originalPrice}
					{@const activePromoName =
						!isContractPrice && !item.overrideUnitPrice
							? quoted?.promotionName || discountName
							: undefined}
					{@const unitPrice = getLinePrice(item)}
					{@const baseLinePrice = getLineBasePrice(item)}
					{@const hasOverride = item.overrideUnitPrice != null}
					{@const isEditing = editingKey === item.lineKey}
					{@const isSelected = selectedLineKey === item.lineKey}
					{@const draftNum = parseFloat(String(draftPrice ?? ''))}
					{@const draftCost = estimatedUnitCost(item)}
					{@const draftBelowCostBlocked =
						Number.isFinite(draftNum) &&
						draftNum >= 0 &&
						!priceOverrideAllowBelowCost &&
						isBelowCost(item, draftNum)}
					{@const draftRequiresApproval =
						Number.isFinite(draftNum) &&
						draftNum >= 0 &&
						!draftBelowCostBlocked &&
						needsManagerApproval(item, draftNum)}
					{@const baseEquivalentQty = Math.round(item.quantity * factor * 1000000) / 1000000}

					<li
						bind:this={lineEls[item.lineKey]}
						class="transition-colors {isSelected
							? 'bg-primary/[0.06] shadow-[inset_3px_0_0_0_hsl(var(--primary))]'
							: 'hover:bg-muted/25'}"
					>
						<div
							role="presentation"
							onclick={() => onSelectLine?.(item.lineKey)}
							class="flex cursor-pointer items-center gap-2 px-3 py-1.5"
						>
							<!-- Product Name + Pricing Badges + Inline Unit Controls -->
							<div class="min-w-0 flex-1">
								<div class="flex flex-wrap items-center gap-1">
									<span class="truncate text-xs font-semibold text-foreground">
										{item.Name}
									</span>
									{#if hasOverride}
										<span class="shrink-0 rounded bg-amber-500/15 px-1.5 py-0 text-[9px] font-semibold text-amber-700">
											Bargain
										</span>
									{:else if isContractPrice}
										<span
											class="shrink-0 rounded px-1.5 py-0 text-[9px] font-semibold {quoted?.source === 'customer_price'
												? 'bg-violet-500/15 text-violet-700'
												: 'bg-indigo-500/15 text-indigo-700'}"
										>
											{contractLabel}
										</span>
									{:else if activePromoName}
										<span class="shrink-0 rounded bg-emerald-500/12 px-1.5 py-0 text-[9px] font-semibold text-emerald-700">
											{activePromoName}
										</span>
									{/if}
								</div>

								<div class="mt-1 flex flex-wrap items-center gap-1.5 text-[11px] text-muted-foreground">
									{#if hasOverride}
										<span class="num-mono text-[10px] line-through">{formatCurrency(baseLinePrice)}</span>
										<span class="num-mono font-semibold text-amber-600">{formatCurrency(unitPrice)}</span>
									{:else if isContractPrice && unitPrice !== catalogReferencePrice}
										<span class="num-mono text-[10px] line-through">{formatCurrency(catalogReferencePrice)}</span>
										<span
											class="num-mono font-semibold {quoted?.source === 'customer_price'
												? 'text-violet-700'
												: 'text-indigo-700'}"
										>
											{formatCurrency(unitPrice)}
										</span>
									{:else if price < originalPrice && unitPrice === price}
										<span class="num-mono text-[10px] line-through">{formatCurrency(originalPrice)}</span>
										<span class="num-mono font-semibold text-primary">{formatCurrency(price)}</span>
									{:else}
										<span class="num-mono font-medium text-foreground/85">{formatCurrency(unitPrice)}</span>
									{/if}

									{#if item.units && item.units.length > 0}
										<UnitPicker
											productName={item.Name}
											selectedUnitId={item.unitId}
											baseUnitSymbol={item.BaseUnitSymbol || 'ea'}
											basePrice={getProductPrice(item, 1).price}
											units={item.units}
											computeUnitPrice={(f, explicit) => getProductPrice(item, f, explicit).price}
											onSelect={(uid) => onUpdateUnit(item.lineKey, uid)}
											onAddAnotherUnit={() => onAddAnotherUnit(item.lineKey)}
											onCloseReturnFocus={focusCartRegion}
										/>
									{:else if item.unitSymbol || item.BaseUnitSymbol}
										<span class="text-[10px] text-muted-foreground">
											/{item.unitSymbol || item.BaseUnitSymbol}
										</span>
									{/if}

									{#if item.unitId != null && factor !== 1}
										<span
											class="num-mono rounded-md bg-sky-500/10 px-1.5 py-0.5 text-[10px] font-medium text-sky-700 dark:text-sky-300"
											title="Converted base inventory quantity"
										>
											= {formatQty(baseEquivalentQty)} {item.BaseUnitSymbol || 'base'}
										</span>
									{/if}

									<BatchSerialControl
										productName={item.Name}
										baseQty={baseEquivalentQty}
										baseUnitSymbol={item.BaseUnitSymbol || 'ea'}
										info={batchInfo[item.ID]}
										batchId={item.batchId}
										serialTracking={item.SerialTracking}
										warrantyDays={item.WarrantyDays}
										serials={item.serialNumbers ?? []}
										onSelectBatch={(bid) => onUpdateBatch?.(item.lineKey, bid)}
										onSerialsChange={(list) => onUpdateSerials?.(item.lineKey, list)}
									/>

									{#if priceOverrideAvailable}
										<button
											type="button"
											tabindex="-1"
											onclick={(e) => {
												e.stopPropagation();
												openOverrideEditor(item);
											}}
											aria-label={`Override price for ${item.Name}`}
											title="Bargain / override unit price (P or Alt+P)"
											class="inline-flex h-[22px] items-center gap-1 rounded-md px-1.5 text-[10px] font-medium transition {isEditing || hasOverride
												? 'bg-amber-500/14 text-amber-700 ring-1 ring-inset ring-amber-500/25'
												: 'text-muted-foreground hover:bg-muted hover:text-foreground'}"
										>
											<Tag class="h-2.5 w-2.5" aria-hidden="true" />
											<span class="hidden sm:inline">{hasOverride ? 'Edit' : 'Bargain'}</span>
										</button>
										{#if hasOverride}
											<button
												type="button"
												tabindex="-1"
												onclick={(e) => {
													e.stopPropagation();
													resetOverride(item);
												}}
												aria-label="Reset custom price"
												title="Reset to automatic price"
												class="inline-flex h-[22px] w-[22px] items-center justify-center rounded-md text-muted-foreground hover:bg-destructive/10 hover:text-destructive"
											>
												<RotateCcw class="h-2.5 w-2.5" aria-hidden="true" />
											</button>
										{/if}
									{/if}
								</div>
							</div>

							<!-- Compact Qty Stepper -->
							<div
								role="presentation"
								onclick={(e) => e.stopPropagation()}
								class="inline-flex shrink-0 items-center rounded-md border border-border/80 bg-card"
							>
								<button
									type="button"
									tabindex="-1"
									onclick={() => onUpdateQuantity(item.lineKey, item.quantity - 1)}
									aria-label={`Decrease quantity for ${item.Name}`}
									class="inline-flex h-6 w-5.5 items-center justify-center rounded-l-md text-muted-foreground transition hover:bg-muted hover:text-foreground"
								>
									<Minus class="h-2.5 w-2.5" />
								</button>
								<input
									bind:this={qtyInputEls[item.lineKey]}
									type="number"
									tabindex="-1"
									aria-label={`Quantity for ${item.Name}`}
									class="num-mono h-6 w-11 border-x border-border/70 bg-transparent text-center text-[11px] font-semibold text-foreground outline-none"
									min={item.AllowFractional ? '0.0001' : '1'}
									step={item.AllowFractional ? 'any' : '1'}
									value={item.quantity}
									onchange={(e) =>
										onUpdateQuantity(item.lineKey, parseFloat(e.currentTarget.value))}
									onkeydown={(e) => {
										if (e.key === 'Enter') {
											e.preventDefault();
											onUpdateQuantity(item.lineKey, parseFloat(e.currentTarget.value));
											focusCartRegion();
										} else if (e.key === 'Escape') {
											e.preventDefault();
											e.currentTarget.value = String(item.quantity);
											focusCartRegion();
										}
									}}
								/>
								<button
									type="button"
									tabindex="-1"
									onclick={() => onUpdateQuantity(item.lineKey, item.quantity + 1)}
									aria-label={`Increase quantity for ${item.Name}`}
									class="inline-flex h-6 w-5.5 items-center justify-center rounded-r-md text-muted-foreground transition hover:bg-muted hover:text-foreground"
								>
									<Plus class="h-2.5 w-2.5" />
								</button>
							</div>

							<!-- Line Total -->
							<span class="num-mono w-20 shrink-0 text-right text-xs font-bold text-foreground">
								{formatCurrency(unitPrice * item.quantity)}
							</span>

							<!-- Remove -->
							<button
								type="button"
								onclick={(e) => {
									e.stopPropagation();
									onRemove(item.lineKey);
								}}
								aria-label={`Remove ${item.Name}`}
								class="inline-flex h-5 w-5 shrink-0 items-center justify-center rounded text-muted-foreground/70 transition hover:bg-destructive/10 hover:text-destructive"
							>
								<X class="h-3 w-3" />
							</button>
						</div>

						<!-- Expandable Inline Price Override / Bargain Panel -->
						{#if isEditing}
							<div class="border-t border-border/60 bg-muted/35 px-3 py-2 text-[11px]">
								<div class="space-y-2">
									<div class="flex flex-wrap items-center justify-between gap-2">
										<span class="font-semibold text-foreground">
											Bargain · {item.Name}
											{#if item.unitSymbol || item.BaseUnitSymbol}
												<span class="font-normal text-muted-foreground">
													(per {item.unitSymbol || item.BaseUnitSymbol})
												</span>
											{/if}
										</span>
										<span class="num-mono text-[10px] text-muted-foreground">
											Catalog: {formatCurrency(catalogReferencePrice)}
											{#if isContractPrice}
												· <strong class="text-indigo-700">{contractLabel}: {formatCurrency(baseLinePrice)}</strong>
											{:else if activePromoName}
												· <strong class="text-emerald-700">Promo: {formatCurrency(baseLinePrice)}</strong>
											{/if}
											{#if draftCost > 0}
												· Est. Cost: {formatCurrency(draftCost)}
											{/if}
										</span>
									</div>

									<div class="grid grid-cols-2 gap-1.5">
										<input
											bind:this={priceInputEls[item.lineKey]}
											id="override-price-{item.lineKey}"
											type="number"
											min="0"
											step="any"
											bind:value={draftPrice}
											placeholder="Unit price"
											aria-label="Custom unit price"
											onkeydown={(e) => {
												if (e.key === 'Enter') {
													e.preventDefault();
													if (priceOverrideRequireReason && !draftReason.trim()) {
														reasonInputEls[item.lineKey]?.focus();
													} else if (!draftBelowCostBlocked) {
														applyOverride(item);
													}
												} else if (e.key === 'Escape') {
													e.preventDefault();
													editingKey = null;
													focusCartRegion();
												}
											}}
											class="glass-input num-mono h-7 w-full rounded-md px-2 text-xs"
										/>
										<input
											bind:this={reasonInputEls[item.lineKey]}
											id="override-reason-{item.lineKey}"
											type="text"
											placeholder={priceOverrideRequireReason ? 'Reason (required)' : 'Reason'}
											aria-label="Override reason"
											bind:value={draftReason}
											onkeydown={(e) => {
												if (e.key === 'Enter') {
													e.preventDefault();
													if (!draftBelowCostBlocked && (!priceOverrideRequireReason || draftReason.trim())) {
														applyOverride(item);
													}
												} else if (e.key === 'Escape') {
													e.preventDefault();
													editingKey = null;
													focusCartRegion();
												}
											}}
											class="glass-input h-7 w-full rounded-md px-2 text-xs"
										/>
									</div>

									{#if draftBelowCostBlocked}
										<div class="flex items-start gap-1.5 rounded-md border border-destructive/40 bg-destructive/10 p-1.5 text-[10px] font-medium text-destructive">
											<ShieldAlert class="mt-0.5 h-3 w-3 shrink-0" />
											<span>
												Below estimated landed cost ({formatCurrency(draftCost)}). Below-cost sales are
												disabled by policy — update in Settings → Business Rules to allow manager-approved below-cost overrides.
											</span>
										</div>
									{:else if draftRequiresApproval}
										<div class="space-y-1.5 rounded-md border border-warning/40 bg-warning/10 p-1.5">
											<div class="flex flex-wrap items-center justify-between gap-1.5">
												<div class="flex items-center gap-1 text-[10px] font-medium text-warning">
													<ShieldAlert class="h-3 w-3 shrink-0" />
													{#if canOverrideBelowCost}
														Exceeds cashier limit — authorized by your manager role
													{:else}
														Exceeds cashier limit — manager approval code required
													{/if}
												</div>
												{#if canOverrideBelowCost && onGenerateApprovalCode}
													<button
														type="button"
														disabled={generatingCode}
														onclick={() => void handleGenerateCode(item)}
														class="inline-flex h-5.5 items-center gap-1 rounded bg-warning/20 px-1.5 text-[10px] font-semibold text-foreground transition hover:bg-warning/30 disabled:opacity-50"
													>
														{#if generatingCode}
															<Loader2 class="h-2.5 w-2.5 animate-spin" />
														{:else}
															<KeyRound class="h-2.5 w-2.5" />
														{/if}
														Generate OVR Code
													</button>
												{/if}
											</div>
											{#if !canOverrideBelowCost || draftApprovalCode}
												<input
													type="text"
													placeholder="OVR-..."
													bind:value={draftApprovalCode}
													class="glass-input num-mono h-7 w-full rounded-md px-2 text-xs uppercase"
												/>
											{/if}
										</div>
									{/if}

									<div class="flex items-center justify-between gap-2">
										{#if hasSelectedCustomer && canSaveCustomerPrice}
											<label class="flex cursor-pointer items-center gap-1.5 text-[11px] text-foreground">
												<input
													type="checkbox"
													bind:checked={draftSaveCustomerPrice}
													class="h-3 w-3 rounded border-border"
												/>
												Save as default customer rate
											</label>
										{:else}
											<span></span>
										{/if}
										<div class="flex items-center gap-1.5">
											<button
												type="button"
												onclick={() => (editingKey = null)}
												class="h-6 rounded px-2 text-[11px] font-medium text-muted-foreground hover:bg-muted"
											>
												Cancel
											</button>
											<button
												type="button"
												disabled={!(Number.isFinite(draftNum) && draftNum >= 0) ||
													draftBelowCostBlocked ||
													(priceOverrideRequireReason && !draftReason.trim())}
												onclick={() => applyOverride(item)}
												class="btn-soothe h-6 px-2.5 text-[11px] font-semibold disabled:opacity-45"
											>
												Apply
											</button>
										</div>
									</div>
								</div>
							</div>
						{/if}
					</li>
				{/each}
			</ul>
		{/if}
	</div>
</div>
