<script lang="ts">
	import { t } from '$lib/i18n';
	import { onMount } from 'svelte';
	import { Button } from '$lib/components/ui/button';
	import { Input } from '$lib/components/ui/input';
	import Kbd from '$lib/components/ui/kbd.svelte';
	import CameraScanner from '$lib/components/ui/camera-scanner.svelte';
	import ThermalReceiptModal, { type ReceiptOrder } from '$lib/components/pos/ThermalReceiptModal.svelte';
	import { Search, Zap, CreditCard, ScanBarcode, Camera } from 'lucide-svelte';
	import api from '$lib/api';
	import { invalidateCache } from '$lib/cache';
	import {
		barcodeApi,
		crmApi,
		financeApi,
		promotionsApi,
		paymentApi,
		unitsApi
	} from '$lib/api/resources';
	import type { Product, ProductUnit, Promotion, UserSummary } from '$lib/types';
	import { toast } from 'svelte-sonner';
	import { formatCurrency } from '$lib/utils';
	import { auth } from '$lib/stores/auth';
	import { settings } from '$lib/stores/settings';
	import { goto } from '$app/navigation';
	import { resolve } from '$app/paths';
	import ProductGrid from './components/ProductGrid.svelte';
	import Cart from './components/Cart.svelte';
	import CustomerCard from './components/CustomerCard.svelte';
	import PaymentMethods, { type SplitLeg } from './components/PaymentMethods.svelte';
	import DiscountControl from './components/DiscountControl.svelte';
	import CheckoutSummary from './components/CheckoutSummary.svelte';
	import CashDrawerBar from './components/CashDrawerBar.svelte';

	type PosProductLike = {
		ID: number;
		Name: string;
		SKU?: string;
		BarcodeUPC?: string;
		PurchasePrice?: number;
		SellingPrice: number;
		StockQuantity?: number;
		CategoryID?: number;
		SubCategoryID?: number;
		BaseUnitID?: number | null;
		BaseUnitName?: string;
		BaseUnitSymbol?: string;
		AllowFractional?: boolean;
		TaxClassID?: number | null;
		TaxRate?: number;
		TaxInclusive?: boolean;
		stock?: { currentQuantity: number };
	};

	type PosProduct = PosProductLike & {
		stock: { currentQuantity: number };
	};

	type PosCartItem = PosProduct & {
		id: number;
		lineKey: string;
		quantity: number;
		units: ProductUnit[];
		unitId?: number;
		unitFactor: number;
		unitSymbol?: string;
		explicitUnitPrice?: number;
		unitPrice?: number;
		overrideUnitPrice?: number;
		overrideReason: string;
		overrideApprovalCode: string;
		saveAsCustomerPrice: boolean;
	};

	type PosCustomer = UserSummary & {
		loyalty?: { Points?: number };
	};

	$effect(() => {
		if (!auth.hasPermission('pos.view')) {
			toast.error($t('pos.toasts.access_denied'), {
				description: $t('pos.toasts.access_denied_desc')
			});
			goto(resolve('/'));
		}
	});

	let products = $state<PosProduct[]>([]);
	let promotions = $state<Promotion[]>([]);
	let cart = $state<PosCartItem[]>([]);
	let searchTerm = $state('');
	let fetchLimit = $state(100);
	let fetchStatus = $state('IN_STOCK');
	let customerSearchTerm = $state('');
	let selectedCustomer = $state<PosCustomer | null>(null);
	let customerAdvance = $state(0);
	let paymentMethod = $state<string | null>(null);
	let splitPayments = $state<SplitLeg[]>([{ method: 'cash', amount: 0, reference: '' }]);
	let isProcessing = $state(false);
	let pointsToRedeem = $state(0);
	let dueDate = $state('');
	let barcodeInput = $state('');
	let barcodeRef = $state<HTMLInputElement | null>(null);
	let scannerOpen = $state(false);
	let receiptOpen = $state(false);
	let receiptOrder = $state<ReceiptOrder | null>(null);
	let discountType = $state('percent');
	let discountValue = $state(0);
	let discountReason = $state('');
	let quotedPrices = $state<
		Record<
			string,
			{
				unitPrice: number;
				catalogUnitPrice: number;
				source: string;
				label: string;
			}
		>
	>({});
	let quoteSequence = 0;

	const unitCache: Record<number, ProductUnit[]> = {};

	function round6(v: number): number {
		return Math.round(v * 1000000) / 1000000;
	}

	function round2(v: number): number {
		return Math.round(v * 100) / 100;
	}

	function cartLineKey(productId: number, unitId?: number) {
		return `${productId}:${unitId ?? 0}`;
	}

	function getProductCommittedBaseQty(productId: number, excludeLineKey?: string): number {
		return cart.reduce((sum, item) => {
			if (item.id !== productId) return sum;
			if (excludeLineKey && item.lineKey === excludeLineKey) return sum;
			return round6(sum + item.quantity * (item.unitFactor || 1));
		}, 0);
	}

	async function refreshQuote() {
		const request = ++quoteSequence;
		if (!selectedCustomer || cart.length === 0) {
			quotedPrices = {};
			return;
		}
		try {
			const { data } = await api.post('/pricing/quote', {
				customerId: selectedCustomer.ID,
				items: cart.map((item) => ({
					productId: item.id,
					quantity: item.quantity,
					...(item.unitId ? { unitId: item.unitId } : {})
				}))
			});
			if (request !== quoteSequence) return;
			const next: typeof quotedPrices = {};
			for (const [index, quote] of (data.items || []).entries()) {
				const item = cart[index];
				if (item) next[item.lineKey] = quote;
			}
			quotedPrices = next;
		} catch (error) {
			if (request === quoteSequence) console.error('Error fetching price quote:', error);
		}
	}

	const inputClass = 'glass-input h-10 w-full rounded-lg px-3 text-sm font-normal';
	const btnPrimary = 'btn-soothe h-10 px-5 text-sm font-semibold';

	async function findProductByCode(code: string) {
		const product = products.find((p) => p.BarcodeUPC === code || p.SKU === code);
		if (product) return { product, unit: null };
		try {
			// Resolves product barcodes, SKUs, and per-selling-unit barcodes.
			return await barcodeApi.resolve(code);
		} catch {
			return null;
		}
	}

	async function resolveBarcodeCode(code: string) {
		const trimmed = code.trim();
		if (!trimmed) return;
		const resolved = await findProductByCode(trimmed);
		if (resolved) {
			const product = resolved.product as Product & PosProductLike;
			const localMatch = products.find((p) => p.ID === product.ID);
			const mapped: PosProduct = {
				...localMatch,
				...product,
				TaxClassID: product.TaxClassID ?? localMatch?.TaxClassID,
				TaxRate:
					product.TaxRate ??
					(product.TaxClass?.IsActive !== false ? product.TaxClass?.Rate : undefined) ??
					localMatch?.TaxRate,
				TaxInclusive:
					product.TaxInclusive ??
					(product.TaxClass?.IsActive !== false ? product.TaxClass?.IsInclusive : undefined) ??
					localMatch?.TaxInclusive,
				stock: product.stock ?? localMatch?.stock ?? { currentQuantity: product.StockQuantity ?? 0 }
			};
			await addToCart(mapped, resolved.unit);
			toast.success($t('pos.toasts.barcode_added', { name: product.Name }));
		} else {
			toast.error($t('pos.toasts.barcode_not_found', { code: trimmed }));
		}
	}

	async function handleBarcodeKeydown(e: KeyboardEvent) {
		if (e.key !== 'Enter') return;
		e.preventDefault();
		const code = barcodeInput.trim();
		if (!code) return;
		try {
			await resolveBarcodeCode(code);
		} finally {
			barcodeInput = '';
			barcodeRef?.focus();
		}
	}

	const fetchPromotions = async () => {
		try {
			promotions = await promotionsApi.list(true);
		} catch (error) {
			console.error('Error fetching promotions:', error);
		}
	};

	const fetchProducts = async (search = '') => {
		try {
			const response = await api.get('/sales/products', {
				params: {
					q: search,
					limit: fetchLimit,
					status: fetchStatus
				}
			});
			const productsData: PosProductLike[] = response.data.products || [];

			products = productsData.map((p) => ({
				...p,
				stock: { currentQuantity: p.StockQuantity ?? 0 }
			}));
		} catch (error) {
			console.error('Error fetching products:', error);
		}
	};

	onMount(() => {
		Promise.all([fetchProducts(), fetchPromotions()]);
		barcodeRef?.focus();
	});

	const handleSearch = async () => {
		await fetchProducts(searchTerm.trim());
	};

	function getProductPrice(
		product: PosProductLike,
		factor = 1,
		explicitUnitPrice?: number
	): {
		price: number;
		originalPrice: number;
		discountName?: string;
	} {
		const effectiveFactor = factor > 0 ? factor : 1;
		const originalPrice =
			explicitUnitPrice && explicitUnitPrice > 0
				? Math.round(explicitUnitPrice * 10000) / 10000
				: Math.round(product.SellingPrice * effectiveFactor * 10000) / 10000;
		let bestPrice = originalPrice;
		let bestPromo = null;
		let bestScore = -1;

		for (const p of promotions) {
			let score = -1;

			if (p.ProductID === product.ID) {
				score = 2;
			} else if (p.SubCategoryID && p.SubCategoryID === product.SubCategoryID) {
				score = 1;
			} else if (p.CategoryID && p.CategoryID === product.CategoryID) {
				score = 0;
			}

			if (score > -1) {
				if (score > bestScore) {
					bestScore = score;
					bestPromo = p;
				} else if (score === bestScore) {
					if (bestPromo && p.Priority > bestPromo.Priority) {
						bestPromo = p;
					}
				}
			}
		}

		if (bestPromo) {
			if (bestPromo.DiscountType === 'PERCENTAGE') {
				bestPrice = originalPrice * (1 - bestPromo.DiscountValue / 100);
			} else {
				// Scale per-base-unit fixed discount by selling unit factor.
				bestPrice = originalPrice - bestPromo.DiscountValue * effectiveFactor;
			}
			if (bestPrice < 0) bestPrice = 0;
			return {
				price: Math.round(bestPrice * 10000) / 10000,
				originalPrice,
				discountName: bestPromo.Name
			};
		}

		return { price: originalPrice, originalPrice };
	}

	const refreshCustomerAdvance = async (customerId?: number | null) => {
		if (!customerId) {
			customerAdvance = 0;
			return;
		}
		try {
			const res = await financeApi.customerAdvanceBalance(customerId);
			customerAdvance = Math.max(0, round2(parseFloat(res.available) || 0));
		} catch {
			customerAdvance = 0;
		}
	};

	const handleCustomerSearch = async () => {
		if (!customerSearchTerm) {
			selectedCustomer = null;
			customerAdvance = 0;
			quotedPrices = {};
			quoteSequence++;
			return;
		}
		try {
			const response = await api.get('/crm/customers', {
				params: {
					q: customerSearchTerm,
					limit: 1
				}
			});

			if (response.data.users && response.data.users.length > 0) {
				selectedCustomer = response.data.users[0];
			} else {
				try {
					// Natural-key lookup only: email, phone, or username.
					selectedCustomer = await crmApi.lookupCustomer(customerSearchTerm);
				} catch {
					selectedCustomer = null;
					toast.error($t('pos.toasts.customer_not_found'));
				}
			}
			void refreshCustomerAdvance(selectedCustomer?.ID);
			void refreshQuote();
		} catch (error) {
			console.error('Error fetching customer:', error);
			selectedCustomer = null;
			customerAdvance = 0;
			toast.error($t('pos.toasts.search_error'));
		}
	};

	const getAvailableStock = (product: PosProduct) => {
		const committedBase = getProductCommittedBaseQty(product.ID);
		const currentStock = product.stock ? product.stock.currentQuantity : 0;
		return Math.max(0, round6(currentStock - committedBase));
	};

	async function loadProductUnits(productId: number): Promise<ProductUnit[]> {
		if (unitCache[productId]) return unitCache[productId];
		try {
			const fetched = (await unitsApi.productUnits(productId)).filter((u) => u.IsActive !== false);
			unitCache[productId] = fetched;
			return fetched;
		} catch {
			return [];
		}
	}

	const applyUnitToItem = (item: PosCartItem, unit: ProductUnit | undefined) => {
		if (unit) {
			const factor = unit.Factor > 0 ? unit.Factor : 1;
			item.unitId = unit.UnitID;
			item.unitFactor = factor;
			item.unitSymbol = unit.Unit?.Symbol || unit.Unit?.Name;
			item.explicitUnitPrice = unit.Price > 0 ? unit.Price : undefined;
			item.unitPrice = getProductPrice(item, factor, item.explicitUnitPrice).price;
			item.lineKey = cartLineKey(item.id, unit.UnitID);
		} else {
			item.unitId = undefined;
			item.unitFactor = 1;
			item.unitSymbol = undefined;
			item.explicitUnitPrice = undefined;
			item.unitPrice = undefined;
			item.lineKey = cartLineKey(item.id, undefined);
		}
	};

	const addToCart = async (product: PosProduct, scannedUnit: ProductUnit | null = null) => {
		const units = await loadProductUnits(product.ID);
		const matchedUnit = scannedUnit
			? units.find(
					(u) => u.UnitID === scannedUnit.UnitID || (u.Barcode && u.Barcode === scannedUnit.Barcode)
				) ?? scannedUnit
			: undefined;

		const targetUnitId = matchedUnit?.UnitID;
		const targetFactor = matchedUnit?.Factor && matchedUnit.Factor > 0 ? matchedUnit.Factor : 1;
		const targetKey = cartLineKey(product.ID, targetUnitId);

		const stockLimit = product.stock ? product.stock.currentQuantity : 0;
		const committedBase = getProductCommittedBaseQty(product.ID);
		const neededBase = round6(1 * targetFactor);

		if (committedBase + neededBase > stockLimit + 1e-9) {
			toast.error($t('pos.toasts.out_of_stock'));
			return;
		}

		const existingItem = cart.find((item) => item.lineKey === targetKey);
		if (existingItem) {
			existingItem.quantity = round6(existingItem.quantity + 1);
			cart = [...cart];
		} else {
			const item: PosCartItem = {
				...product,
				id: product.ID,
				lineKey: targetKey,
				quantity: 1,
				units,
				unitId: undefined,
				unitFactor: 1,
				unitSymbol: undefined,
				unitPrice: undefined,
				overrideUnitPrice: undefined,
				overrideReason: '',
				overrideApprovalCode: '',
				saveAsCustomerPrice: false
			};
			if (matchedUnit) applyUnitToItem(item, matchedUnit);
			cart = [...cart, item];
		}
		void refreshQuote();
	};

	const addAnotherUnit = (sourceLineKey: string) => {
		const source = cart.find((item) => item.lineKey === sourceLineKey);
		if (!source || !source.units || source.units.length === 0) return;

		const usedUnitIds = new Set(
			cart.filter((i) => i.id === source.id).map((i) => i.unitId ?? 0)
		);
		let nextUnit: ProductUnit | undefined = source.units.find(
			(u: ProductUnit) => !usedUnitIds.has(u.UnitID)
		);
		let useBase = false;
		if (!nextUnit && !usedUnitIds.has(0)) {
			useBase = true;
		}
		if (!nextUnit && !useBase) {
			toast.info('All configured units for this product are already in the cart');
			return;
		}

		const factor = !useBase && nextUnit && nextUnit.Factor > 0 ? nextUnit.Factor : 1;
		const stockLimit = source.stock ? source.stock.currentQuantity : 0;
		const committedBase = getProductCommittedBaseQty(source.id);
		if (committedBase + factor > stockLimit + 1e-9) {
			toast.error($t('pos.toasts.out_of_stock'));
			return;
		}

		const newItem: PosCartItem = {
			...source,
			quantity: 1,
			overrideUnitPrice: undefined,
			overrideReason: '',
			overrideApprovalCode: '',
			saveAsCustomerPrice: false
		};
		applyUnitToItem(newItem, useBase ? undefined : nextUnit);
		cart = [...cart, newItem];
		void refreshQuote();
	};

	const removeFromCart = (lineKey: string) => {
		cart = cart.filter((item) => item.lineKey !== lineKey);
		void refreshQuote();
	};

	const updateQuantity = (lineKey: string, quantity: number) => {
		const item = cart.find((i) => i.lineKey === lineKey);
		if (!item) return;

		const minQty = item.AllowFractional ? 0.0001 : 1;
		if (!(quantity > 0)) quantity = minQty;
		if (!item.AllowFractional) {
			quantity = Math.max(1, Math.round(quantity));
		} else {
			quantity = round6(quantity);
		}

		const factor = item.unitFactor || 1;
		const stockLimit = item.stock ? item.stock.currentQuantity : 0;
		const otherBase = getProductCommittedBaseQty(item.id, lineKey);
		const remainingBase = Math.max(0, round6(stockLimit - otherBase));
		const maxSellingQty = item.AllowFractional
			? Math.floor((remainingBase / factor) * 10000) / 10000
			: Math.floor(remainingBase / factor);

		if (quantity * factor > remainingBase + 1e-9) {
			toast.error(
				$t('pos.toasts.stock_limit_reached', {
					stock: `${maxSellingQty} ${item.unitSymbol || item.BaseUnitSymbol || 'base'}`
				})
			);
			if (maxSellingQty >= minQty) {
				item.quantity = maxSellingQty;
			}
		} else {
			item.quantity = quantity;
		}
		cart = [...cart];
		void refreshQuote();
	};

	const updateUnit = (lineKey: string, unitId: number | undefined) => {
		const item = cart.find((i) => i.lineKey === lineKey);
		if (!item) return;

		const newKey = cartLineKey(item.id, unitId);
		if (newKey === lineKey) return;

		const pu = unitId && item.units ? item.units.find((u: ProductUnit) => u.UnitID === unitId) : undefined;
		const newFactor = pu && pu.Factor > 0 ? pu.Factor : 1;
		const stockLimit = item.stock ? item.stock.currentQuantity : 0;
		const minQty = item.AllowFractional ? 0.0001 : 1;

		// If another cart line already uses (productId, unitId), merge into it.
		const collision = cart.find((i) => i.lineKey === newKey);
		if (collision) {
			const otherBase = getProductCommittedBaseQty(item.id, lineKey) - collision.quantity * newFactor;
			const remainingBase = Math.max(0, round6(stockLimit - Math.max(0, otherBase)));
			const combined = round6(collision.quantity + item.quantity);
			const maxSelling = item.AllowFractional
				? Math.floor((remainingBase / newFactor) * 10000) / 10000
				: Math.floor(remainingBase / newFactor);
			if (maxSelling < minQty) {
				toast.error($t('pos.toasts.out_of_stock'));
				cart = [...cart];
				return;
			}
			collision.quantity = Math.min(combined, maxSelling);
			cart = cart.filter((i) => i.lineKey !== lineKey);
			void refreshQuote();
			return;
		}

		// Check stock BEFORE mutating the item so switching to a larger unit with
		// insufficient stock never leaves an invalid over-stock line in the cart.
		const otherBase = getProductCommittedBaseQty(item.id, lineKey);
		const remainingBase = Math.max(0, round6(stockLimit - otherBase));
		let nextQty = item.quantity;
		let adjusted = false;
		if (nextQty * newFactor > remainingBase + 1e-9) {
			const maxSelling = item.AllowFractional
				? Math.floor((remainingBase / newFactor) * 10000) / 10000
				: Math.floor(remainingBase / newFactor);
			if (maxSelling < minQty) {
				toast.error($t('pos.toasts.out_of_stock'));
				cart = [...cart];
				return;
			}
			nextQty = maxSelling;
			adjusted = true;
		}

		// Reset negotiated price when switching selling units so an old-unit price isn't misapplied.
		item.overrideUnitPrice = undefined;
		item.overrideReason = '';
		item.overrideApprovalCode = '';
		item.saveAsCustomerPrice = false;
		item.quantity = nextQty;
		applyUnitToItem(item, pu);
		if (adjusted) {
			toast.warning(
				`Adjusted quantity to ${nextQty} ${item.unitSymbol || item.BaseUnitSymbol || ''} to fit available stock`
			);
		}

		cart = [...cart];
		void refreshQuote();
	};

	const updatePriceOverride = (
		lineKey: string,
		patch: {
			overrideUnitPrice?: number;
			overrideReason?: string;
			overrideApprovalCode?: string;
			saveAsCustomerPrice?: boolean;
		}
	) => {
		const item = cart.find((i) => i.lineKey === lineKey);
		if (!item) return;
		item.overrideUnitPrice = patch.overrideUnitPrice;
		item.overrideReason = patch.overrideReason ?? '';
		item.overrideApprovalCode = patch.overrideApprovalCode ?? '';
		item.saveAsCustomerPrice = Boolean(patch.saveAsCustomerPrice);
		cart = [...cart];
	};

	const clearCart = () => {
		cart = [];
		quotedPrices = {};
		quoteSequence++;
		discountType = 'percent';
		discountValue = 0;
		discountReason = '';
	};

	const adjustLastItemQty = (delta: number) => {
		const lastItem = cart[cart.length - 1];
		if (!lastItem) return;
		updateQuantity(lastItem.lineKey, lastItem.quantity + delta);
	};

	function focusBarcodeInput() {
		barcodeRef?.focus();
		barcodeRef?.select();
	}

	function handlePosKeydown(e: KeyboardEvent) {
		const el = e.target as HTMLElement;
		const isTyping = el && ['INPUT', 'TEXTAREA', 'SELECT'].includes(el.tagName);
		switch (e.key) {
			case 'F2':
				e.preventDefault();
				focusBarcodeInput();
				break;
			case 'F4':
				e.preventDefault();
				if (!isTyping) setPayment('CASH');
				break;
			case 'F5':
				e.preventDefault();
				if (!isTyping) setPayment('CARD');
				break;
			case 'F6':
				e.preventDefault();
				if (!isTyping) setPayment('BKASH');
				break;
			case 'F8':
				e.preventDefault();
				if (!isTyping && cart.length) completeOrder();
				break;
			case 'F9':
				e.preventDefault();
				if (!isTyping) clearCart();
				break;
			case '+':
			case '=':
				if (!isTyping) adjustLastItemQty(1);
				break;
			case '-':
				if (!isTyping) adjustLastItemQty(-1);
				break;
		}
	}

	function parseFiniteSetting(raw: string | number | undefined, fallback: number): number {
		const n = typeof raw === 'number' ? raw : parseFloat(String(raw ?? ''));
		return Number.isFinite(n) ? n : fallback;
	}

	const getLineBasePrice = (item: Pick<PosCartItem, 'lineKey' | 'unitFactor' | 'explicitUnitPrice' | 'ID' | 'Name' | 'SellingPrice' | 'CategoryID' | 'SubCategoryID'>): number => {
		const quoted = quotedPrices[item.lineKey];
		if (quoted && quoted.source !== 'catalog') return quoted.unitPrice;
		return getProductPrice(item, item.unitFactor || 1, item.explicitUnitPrice).price;
	};

	const getLinePrice = (item: Pick<PosCartItem, 'lineKey' | 'unitFactor' | 'explicitUnitPrice' | 'overrideUnitPrice' | 'ID' | 'Name' | 'SellingPrice' | 'CategoryID' | 'SubCategoryID'>): number => {
		if (item.overrideUnitPrice != null) return item.overrideUnitPrice;
		return getLineBasePrice(item);
	};

	const subtotal = $derived(
		round2(cart.reduce((acc, item) => acc + getLinePrice(item) * item.quantity, 0))
	);

	const discountAvailable = $derived(
		$settings.manual_discount_enabled === 'true' && auth.hasPermission('pos.discount')
	);
	const discountMaxPercent = $derived(parseFiniteSetting($settings.manual_discount_max_percent, 10));
	const discountMaxAmount = $derived(parseFiniteSetting($settings.manual_discount_max_amount, 0));
	const discountRequireReason = $derived($settings.manual_discount_require_reason === 'true');
	const effectiveMaxFixedAmount = $derived(
		discountMaxAmount > 0 ? discountMaxAmount : round2((subtotal * discountMaxPercent) / 100)
	);

	const priceOverrideAvailable = $derived(
		$settings.price_override_enabled !== 'false' && auth.hasPermission('pos.price_override')
	);
	const priceOverrideRequireReason = $derived(
		$settings.price_override_require_reason !== 'false'
	);
	const priceOverrideMaxDiscountPct = $derived(
		parseFiniteSetting($settings.price_override_max_discount_percent, 25)
	);
	const priceOverrideMinMarginPct = $derived(
		parseFiniteSetting($settings.price_override_min_margin_percent, 0)
	);
	const canOverrideBelowCost = $derived(auth.hasPermission('pos.price_override_below_cost'));
	const canSaveCustomerPrice = $derived(auth.hasPermission('pricing.write'));

	const manualDiscountAmount = $derived.by(() => {
		if (!discountAvailable || !(discountValue > 0)) return 0;
		if (discountType === 'percent') return round2((subtotal * discountValue) / 100);
		if (discountType === 'fixed') return round2(Math.min(discountValue, subtotal));
		return 0;
	});

	const discountValueInvalid = $derived(
		discountAvailable &&
			discountValue > 0 &&
			((discountType === 'percent' && discountValue > discountMaxPercent) ||
				(discountType === 'fixed' && discountValue > effectiveMaxFixedAmount))
	);
	const discountReasonMissing = $derived(
		discountAvailable && discountValue > 0 && discountRequireReason && !discountReason.trim()
	);
	const discountInvalid = $derived(discountValueInvalid || discountReasonMissing);

	const overrideInvalid = $derived(
		cart.some(
			(item) =>
				item.overrideUnitPrice != null &&
				priceOverrideRequireReason &&
				!String(item.overrideReason ?? '').trim()
		)
	);

	const taxRate = $derived(($settings.tax_rate_percentage || 0) / 100);
	const taxSummary = $derived.by(() => {
		const globalRatePct = ($settings.tax_rate_percentage || 0);
		if (cart.length === 0) {
			return { netSubtotal: 0, tax: 0, total: 0 };
		}
		const hasCustomTax = cart.some((item) => item.TaxClassID != null);
		if (!hasCustomTax) {
			const net = round2(subtotal - manualDiscountAmount);
			const tAmt = round2(net * (globalRatePct / 100));
			return { netSubtotal: net, tax: tAmt, total: round2(net + tAmt) };
		}
		let remDisc = manualDiscountAmount;
		let netSum = 0;
		let taxSum = 0;
		for (let i = 0; i < cart.length; i++) {
			const item = cart[i];
			const lineAmt = round2(getLinePrice(item) * item.quantity);
			let lineDisc = 0;
			if (manualDiscountAmount > 0 && subtotal > 0) {
				lineDisc =
					i === cart.length - 1
						? remDisc
						: Math.min(remDisc, round2((manualDiscountAmount * lineAmt) / subtotal));
				remDisc = round2(remDisc - lineDisc);
			}
			const afterDisc = Math.max(0, round2(lineAmt - lineDisc));
			const ratePct = item.TaxClassID != null ? Number(item.TaxRate ?? 0) : globalRatePct;
			const incl = item.TaxClassID != null ? Boolean(item.TaxInclusive) : false;
			if (ratePct <= 0) {
				netSum += afterDisc;
			} else if (incl) {
				const lineNet = round2(afterDisc / (1 + ratePct / 100));
				const lineTax = round2(afterDisc - lineNet);
				netSum += lineNet;
				taxSum += lineTax;
			} else {
				const lineTax = round2((afterDisc * ratePct) / 100);
				netSum += afterDisc;
				taxSum += lineTax;
			}
		}
		const finalNet = round2(netSum);
		const finalTax = round2(taxSum);
		return { netSubtotal: finalNet, tax: finalTax, total: round2(finalNet + finalTax) };
	});
	const taxableSubtotal = $derived(taxSummary.netSubtotal);
	const tax = $derived(taxSummary.tax);
	// Redeemed points come off the post-tax total, mirroring the backend checkout,
	// so split legs and single tenders are validated against what is actually due.
	const redeemablePoints = $derived(
		selectedCustomer
			? Math.max(
					0,
					Math.min(Math.floor(Number(pointsToRedeem) || 0), selectedCustomer.loyalty?.Points || 0)
				)
			: 0
	);
	const loyaltyDiscount = $derived(
		round2(redeemablePoints * (Number($settings.loyalty_points_redemption_rate) || 0.01))
	);
	const loyaltyDiscountInvalid = $derived(loyaltyDiscount > taxSummary.total + 0.005);
	const total = $derived(Math.max(0, round2(taxSummary.total - loyaltyDiscount)));

	// Points are earned on the amount actually paid (after redemption), as in the backend.
	const potentialPoints = $derived(
		Math.floor(total * ($settings.loyalty_points_earning_rate || 0))
	);

	const splitValidation = $derived.by(() => {
		if (paymentMethod !== 'SPLIT') return { ok: true, reason: '' };
		if (splitPayments.length === 0) return { ok: false, reason: 'Add at least one payment leg' };
		let sum = 0;
		let needsCustomer = false;
		let advSum = 0;
		for (const leg of splitPayments) {
			const amt = round2(Number(leg.amount) || 0);
			if (amt <= 0) return { ok: false, reason: 'Every payment leg must be positive' };
			sum = round2(sum + amt);
			if (leg.method === 'credit' || leg.method === 'advance') needsCustomer = true;
			if (leg.method === 'advance') advSum = round2(advSum + amt);
		}
		if (Math.abs(sum - total) > 0.005) {
			return { ok: false, reason: 'Split payment total must equal order total' };
		}
		if (needsCustomer && !selectedCustomer) {
			return { ok: false, reason: 'Customer required for credit or advance legs' };
		}
		if (advSum > customerAdvance + 0.001) {
			return { ok: false, reason: 'Advance leg exceeds customer available balance' };
		}
		return { ok: true, reason: '' };
	});

	const canCompleteOrder = $derived(
		cart.length > 0 &&
			!!paymentMethod &&
			(paymentMethod !== 'CREDIT' || !!selectedCustomer) &&
			(paymentMethod !== 'ADVANCE' || (!!selectedCustomer && total <= customerAdvance + 0.001)) &&
			splitValidation.ok &&
			!loyaltyDiscountInvalid &&
			!discountInvalid &&
			!overrideInvalid
	);

	const setPayment = (method: string) => {
		paymentMethod = method;
		if (method === 'SPLIT') {
			const curSum = round2(splitPayments.reduce((s, l) => s + (Number(l.amount) || 0), 0));
			if (splitPayments.length === 0 || curSum === 0) {
				splitPayments = [{ method: 'cash', amount: total, reference: '' }];
			}
		}
	};

	const completeOrder = async () => {
		if (!canCompleteOrder || isProcessing) return;
		if (paymentMethod === 'CREDIT' && !selectedCustomer) {
			toast.error($t('pos.toasts.customer_required_credit'));
			return;
		}
		if (paymentMethod === 'SPLIT' && !splitValidation.ok) {
			toast.error(splitValidation.reason || 'Invalid split payment');
			return;
		}
		if (loyaltyDiscountInvalid) {
			toast.error('Redeemed points exceed the order total');
			return;
		}
		if (discountInvalid) {
			toast.error(
				discountValueInvalid
					? discountType === 'percent'
						? $t('pos.discount.error_exceed_percent', { max: discountMaxPercent })
						: $t('pos.discount.error_exceed_amount', {
								max: formatCurrency(effectiveMaxFixedAmount)
							})
					: $t('pos.discount.error_reason_required')
			);
			return;
		}
		if (overrideInvalid) {
			toast.error('Please enter a reason for each bargained line item price');
			return;
		}
		isProcessing = true;

		const toastId = toast.loading($t('pos.toasts.processing'));

		try {
			if (paymentMethod === 'CARD' || paymentMethod === 'BKASH') {
				const paymentResp = await paymentApi.create({
					payment_method: paymentMethod === 'CARD' ? 'card' : 'bkash',
					amount: total,
					currency: 'BDT',
					description: `POS sale - ${cart.length} item(s)`,
					customer_id: selectedCustomer ? selectedCustomer.ID : undefined
				});

				if (paymentResp.payment_url) {
					toast.success('Redirecting to payment gateway...', { id: toastId });
					window.location.href = paymentResp.payment_url;
					return;
				}
			}

			const payload: Record<string, unknown> = {
				items: cart.map((item) => ({
					productId: item.id,
					quantity: item.quantity,
					...(item.unitId ? { unitId: item.unitId } : {}),
					...(item.overrideUnitPrice != null
						? {
								overrideUnitPrice: String(item.overrideUnitPrice),
								overrideReason: String(item.overrideReason ?? '').trim(),
								...(item.overrideApprovalCode
									? { overrideApprovalCode: String(item.overrideApprovalCode).trim() }
									: {}),
								...(item.saveAsCustomerPrice ? { saveAsCustomerPrice: true } : {})
							}
						: {})
				})),
				customerId: selectedCustomer ? selectedCustomer.ID : null,
				paymentMethod: paymentMethod ? paymentMethod.toLowerCase() : paymentMethod,
				pointsToRedeem: redeemablePoints,
				manualDiscountType: manualDiscountAmount > 0 ? discountType : '',
				manualDiscountValue: manualDiscountAmount > 0 ? discountValue : 0,
				manualDiscountReason: manualDiscountAmount > 0 ? discountReason.trim() : ''
			};

			if (paymentMethod === 'SPLIT') {
				payload.payments = splitPayments.map((leg) => ({
					method: leg.method,
					amount: round2(Number(leg.amount) || 0).toFixed(2),
					reference: leg.reference.trim()
				}));
			}

			const hasCreditDue =
				paymentMethod === 'CREDIT' ||
				(paymentMethod === 'SPLIT' && splitPayments.some((l) => l.method === 'credit' && l.amount > 0));
			if (hasCreditDue && dueDate) {
				payload.dueDate = new Date(dueDate).toISOString();
			}

			const { data: checkoutRes } = await api.post<{ order?: ReceiptOrder }>('/sales/checkout', payload);
			invalidateCache('products:');
			invalidateCache('dashboard:');

			toast.success($t('pos.toasts.order_success'), { id: toastId });
			if (selectedCustomer && potentialPoints > 0) {
				toast.info($t('pos.toasts.loyalty_earned', { points: potentialPoints }));
			}
			if (checkoutRes?.order) {
				receiptOrder = checkoutRes.order;
				receiptOpen = true;
			}
			cart = [];
			quotedPrices = {};
			quoteSequence++;
			paymentMethod = null;
			splitPayments = [{ method: 'cash', amount: 0, reference: '' }];
			selectedCustomer = null;
			customerAdvance = 0;
			customerSearchTerm = '';
			pointsToRedeem = 0;
			dueDate = '';
			discountType = 'percent';
			discountValue = 0;
			discountReason = '';

			await fetchProducts();
		} catch (error: unknown) {
			console.error('Error completing order:', error);
			const respErr = error as { response?: { data?: { error?: string } } };
			const msg = respErr.response?.data?.error || 'Failed to complete order';
			toast.error(`${$t('pos.toasts.transaction_fail')}: ${msg}`, { id: toastId });
		} finally {
			isProcessing = false;
		}
	};

	const saveNewCustomer = async (form: {
		name: string;
		email: string;
		phone: string;
	}): Promise<boolean> => {
		const nameParts = form.name.trim().split(' ');
		const firstName = nameParts[0] || '';
		const lastName = nameParts.slice(1).join(' ') || '';

		if (!firstName) {
			toast.error($t('pos.toasts.name_required'));
			return false;
		}

		try {
			const newUser = await crmApi.createCustomer({
				username: form.email || `user${Date.now()}`,
				email: form.email,
				firstName: firstName,
				lastName: lastName,
				phoneNumber: form.phone,
				role: 'Customer'
			});

			selectedCustomer = newUser;
			toast.success($t('pos.toasts.customer_created'));
			return true;
		} catch (error) {
			console.error('Error creating customer:', error);
			toast.error($t('pos.toasts.create_fail'));
			return false;
		}
	};
</script>

<svelte:window onkeydown={handlePosKeydown} />

<div class="mx-auto w-full max-w-7xl px-4 py-8 sm:px-6 lg:px-8">
	<!-- ── Terminal header ── -->
	<header class="page-header" data-animate="fade-up">
		<div class="flex items-center gap-3">
			<span
				class="inline-flex h-11 w-11 shrink-0 items-center justify-center rounded-xl bg-primary text-primary-foreground"
			>
				<CreditCard class="h-5 w-5" />
			</span>
			<div class="min-w-0">
				<p class="overline">{$t('pos.hero.label')} · {$t('pos.hero.sub_label')}</p>
				<h1 class="page-title mt-0.5">{$t('pos.hero.title')}</h1>
				<p class="page-sub">{$t('pos.hero.subtitle')}</p>
			</div>
		</div>

		<div class="flex flex-wrap items-center gap-2">
			<Button
				variant="outline"
				onclick={() => fetchProducts(searchTerm.trim())}
				class="h-10 px-4 text-sm font-medium"
			>
				<Search class="mr-2 h-4 w-4" />
				{$t('pos.hero.refresh_catalog_btn')}
			</Button>
			<Button onclick={clearCart} class={btnPrimary}>
				<Zap class="mr-2 h-4 w-4" />
				{$t('pos.hero.new_sale_btn')}
				<Kbd
					class="ml-2 border-primary-foreground/30 bg-primary-foreground/15 text-primary-foreground"
					>F9</Kbd
				>
			</Button>
		</div>
	</header>

	<div class="mt-4" data-animate="fade-up" style="animation-delay:40ms">
		<CashDrawerBar />
	</div>

	<!-- ── Barcode capture bar ── -->
	<div
		class="panel mt-5 flex items-center gap-3 px-4 py-3 focus-within:border-primary/40"
		data-animate="fade-up"
		style="animation-delay:60ms"
	>
		<ScanBarcode class="h-5 w-5 shrink-0 text-primary" />
		<input
			bind:this={barcodeRef}
			bind:value={barcodeInput}
			onkeydown={handleBarcodeKeydown}
			placeholder={$t('pos.barcode.placeholder')}
			aria-label={$t('pos.barcode.aria_label')}
			class="flex-1 bg-transparent text-sm text-foreground outline-none placeholder:text-muted-foreground"
		/>
		<Kbd class="hidden border-border bg-muted text-muted-foreground sm:inline-block">F2</Kbd>
		<Button
			variant="outline"
			size="sm"
			onclick={() => (scannerOpen = true)}
			class="h-8 gap-1.5 text-xs"
		>
			<Camera class="h-3.5 w-3.5" />
			Camera Scan
		</Button>
		<span class="badge-success hidden sm:inline-flex">
			<span class="live-dot" aria-hidden="true"></span>
			{$t('pos.barcode.scanner_ready')}
		</span>
	</div>

	<!-- ── Catalog search ── -->
	<div class="panel mt-4 p-4" data-animate="fade-up" style="animation-delay:100ms">
		<div class="flex flex-row items-center justify-between gap-3">
			<div>
				<h2 class="section-title">{$t('pos.header.title')}</h2>
				<p class="mt-0.5 text-xs text-muted-foreground">{$t('pos.header.description')}</p>
			</div>
			<div class="hidden items-center gap-2 text-[0.7rem] text-muted-foreground sm:flex">
				<span class="badge-neutral">{$t('pos.header.super_shop_mode')}</span>
			</div>
		</div>

		<div class="mt-3 flex flex-col items-stretch gap-3 sm:flex-row">
			<div class="relative flex-1">
				<Search class="absolute top-1/2 left-3 h-4 w-4 -translate-y-1/2 text-muted-foreground" />
				<Input
					bind:value={searchTerm}
					placeholder={$t('pos.header.search_placeholder')}
					class="{inputClass} pl-9"
					onkeydown={(e) => e.key === 'Enter' && handleSearch()}
				/>
			</div>

			<Button class={btnPrimary} onclick={handleSearch}>
				<Search class="mr-2 h-4 w-4" />
				{$t('pos.header.search_btn')}
			</Button>
		</div>
	</div>

	<!-- ── Register grid ── -->
	<div class="mt-5 grid w-full grid-cols-1 gap-5 lg:grid-cols-2">
		<!-- LEFT STACK: Products + Cart -->
		<div class="space-y-5" data-animate="fade-up" style="animation-delay:120ms">
			<ProductGrid
				{products}
				bind:fetchStatus
				bind:fetchLimit
				{getProductPrice}
				{getAvailableStock}
				onAddToCart={addToCart}
				onFilterChange={() => fetchProducts(searchTerm.trim())}
			/>

			<Cart
				{cart}
				{getProductPrice}
				{getLinePrice}
				{getLineBasePrice}
				{priceOverrideAvailable}
				{priceOverrideRequireReason}
				{priceOverrideMaxDiscountPct}
				{priceOverrideMinMarginPct}
				{canOverrideBelowCost}
				{canSaveCustomerPrice}
				hasSelectedCustomer={!!selectedCustomer}
				onRemove={removeFromCart}
				onUpdateQuantity={updateQuantity}
				onUpdateUnit={updateUnit}
				onAddAnotherUnit={addAnotherUnit}
				onUpdatePriceOverride={updatePriceOverride}
				onClear={clearCart}
			/>
		</div>

		<!-- RIGHT STACK: Customer + Payment + Summary -->
		<div class="space-y-5">
			<CustomerCard
				{selectedCustomer}
				bind:customerSearchTerm
				onSearchCustomer={handleCustomerSearch}
				onCreateCustomer={saveNewCustomer}
			/>

			<PaymentMethods
				{paymentMethod}
				{selectedCustomer}
				bind:pointsToRedeem
				bind:dueDate
				totalAmount={total}
				{customerAdvance}
				bind:splitPayments
				onSelectPayment={setPayment}
			/>

			{#if discountAvailable}
				<DiscountControl
					{subtotal}
					maxPercent={discountMaxPercent}
					maxAmount={discountMaxAmount}
					requireReason={discountRequireReason}
					amount={manualDiscountAmount}
					valueInvalid={discountValueInvalid}
					reasonMissing={discountReasonMissing}
					bind:discountType
					bind:discountValue
					bind:discountReason
				/>
			{/if}

			<CheckoutSummary
				subtotal={taxableSubtotal + manualDiscountAmount}
				manualDiscount={manualDiscountAmount}
				{tax}
				{loyaltyDiscount}
				{total}
				{taxRate}
				cartLength={cart.length}
				{paymentMethod}
				{selectedCustomer}
				{potentialPoints}
				{canCompleteOrder}
				{isProcessing}
				onCompleteOrder={completeOrder}
			/>
		</div>
	</div>
</div>

<CameraScanner
	bind:open={scannerOpen}
	continuous={true}
	title="POS QR / Barcode Camera Scanner"
	onscan={(code) => void resolveBarcodeCode(code)}
/>

<ThermalReceiptModal bind:open={receiptOpen} order={receiptOrder} />
