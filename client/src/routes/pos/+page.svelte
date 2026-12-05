<script lang="ts">
	import { codeVariants, parseScan } from '$lib/scanner/codes';
	import { t } from '$lib/i18n';
	import { onMount, tick } from 'svelte';
	import { browser } from '$app/environment';
	import CameraScanner from '$lib/components/ui/camera-scanner.svelte';
	import ThermalReceiptModal, {
		type ReceiptOrder
	} from '$lib/components/pos/ThermalReceiptModal.svelte';
	import {
		Banknote,
		Camera,
		Clock,
		CreditCard,
		Database,
		Keyboard,
		Landmark,
		Loader2,
		Percent,
		QrCode,
		Receipt,
		RefreshCw,
		ScanBarcode,
		Split,
		User,
		UserPlus,
		Volume2,
		VolumeX,
		Wallet,
		WifiOff,
		X,
		Zap
	} from 'lucide-svelte';
	import api from '$lib/api';
	import { invalidateCache } from '$lib/cache';
	import { network } from '$lib/stores/network';
	import {
		applyLocalStockDelta,
		cacheCatalogProducts,
		cacheCatalogPromotions,
		cacheCustomers,
		cacheProductUnits,
		catalogCacheMeta,
		findCachedProductByCode,
		getCachedProductUnits,
		getCachedPromotions,
		nextOfflineOrderRef,
		searchCachedCustomers,
		searchCachedProducts,
		type CatalogCacheMeta
	} from '$lib/offline-catalog';
	import {
		conflictCount,
		openOfflineDrawer,
		pendingCount,
		type SyncQueueResult
	} from '$lib/offline-queue';
	import {
		isSoundMuted,
		playErrorTone,
		playScanBeep,
		playSuccessChime,
		setSoundMuted
	} from '$lib/pos-audio';
	import {
		barcodeApi,
		cashDrawerApi,
		crmApi,
		financeApi,
		paymentApi,
		pricingApi,
		promotionsApi,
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
	import SplitPaymentPanel, { type SplitLeg } from './components/SplitPaymentPanel.svelte';
	import CashDrawerBar from './components/CashDrawerBar.svelte';
	import TodaySalesProfit from '$lib/components/sales/TodaySalesProfit.svelte';
	import HeldCartsDialog, { type HeldCartSnapshot } from './components/HeldCartsDialog.svelte';
	import ShortcutsDialog from './components/ShortcutsDialog.svelte';
	import { DateInput, todayIso } from '$lib/components/ui/date-input';
	import { batchPricingApi, previewBatchPrice, type SellableBatches } from '$lib/api/commerce';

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
		SerialTracking?: string;
		WarrantyDays?: number;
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
		/** Cashier-pinned batch (batch picker); undefined = automatic FEFO/FIFO. */
		batchId?: number;
		/** Serial / IMEI numbers scanned for this line. */
		serialNumbers?: string[];
	};

	type PosCustomer = UserSummary & {
		loyalty?: { Points?: number; Tier?: string };
	};

	interface ParkedState {
		cart: PosCartItem[];
		selectedCustomer: PosCustomer | null;
		discountType: string;
		discountValue: number;
		discountReason: string;
		paymentMethod: string | null;
	}

	const HELD_STORAGE_KEY = 'quantify_pos_held_carts_v1';

	$effect(() => {
		if (!auth.hasPermission('pos.view')) {
			toast.error($t('pos.toasts.access_denied'), {
				description: $t('pos.toasts.access_denied_desc')
			});
			goto(resolve('/'));
		}
	});

	let isOnline = $state(true);
	let servingFromCache = $state(false);
	let cacheMeta = $state<CatalogCacheMeta>({
		lastSyncedAt: null,
		productCount: 0,
		terminalId: 'POS-LOCAL'
	});
	let soundMuted = $state(isSoundMuted());
	let offlinePending = $state(0);
	let offlineConflicts = $state(0);

	$effect(() => {
		const u1 = network.isOnline.subscribe((v) => (isOnline = v));
		const u2 = catalogCacheMeta.subscribe((m) => (cacheMeta = m));
		const u3 = pendingCount.subscribe((v) => (offlinePending = v));
		const u4 = conflictCount.subscribe((v) => (offlineConflicts = v));
		return () => {
			u1();
			u2();
			u3();
			u4();
		};
	});

	// Core POS state
	let products = $state<PosProduct[]>([]);
	let promotions = $state<Promotion[]>([]);
	let cart = $state<PosCartItem[]>([]);
	let omniboxInput = $state('');
	let omniboxError = $state<string | null>(null);
	let omniboxRef = $state<HTMLInputElement | null>(null);
	let highlightedProductIdx = $state(0);
	let selectedLineKey = $state<string | null>(null);
	let fetchLimit = $state(100);
	let fetchStatus = $state('IN_STOCK');
	let isCatalogLoading = $state(false);

	// Customer, discount & inline tender state (ZERO popups!)
	let customerSearchTerm = $state('');
	let customerResults = $state<PosCustomer[]>([]);
	let customerSearching = $state(false);
	let customerDropdownOpen = $state(false);
	let customerHighlightIdx = $state(0);
	let customerDebounceTimer: ReturnType<typeof setTimeout> | null = null;
	let selectedCustomer = $state<PosCustomer | null>(null);
	let customerAdvance = $state(0);
	let paymentMethod = $state<string | null>('CASH');
	let cashTendered = $state<string | number>('');
	let cashInputRef = $state<HTMLInputElement | null>(null);
	let splitFirstAmountRef = $state<HTMLInputElement | null>(null);
	let splitPayments = $state<SplitLeg[]>([]);
	let lastSyncedSplitTotal = $state<number | null>(null);
	let isProcessing = $state(false);
	let pointsToRedeem = $state(0);
	let dueDate = $state('');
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
				promotionName?: string;
				unitFactor?: number;
				baseQuantity?: number;
			}
		>
	>({});
	// Sellable batches per product: drives batch-specific prices, the MRP cap
	// and the batch picker. Server checkout re-computes the same numbers.
	let batchInfo = $state<Record<number, SellableBatches>>({});
	async function loadBatchInfo(productId: number, force = false) {
		if (!isOnline || (!force && batchInfo[productId])) return;
		try {
			const info = await batchPricingApi.sellable(productId);
			batchInfo = { ...batchInfo, [productId]: info };
		} catch {
			/* offline or no permission: catalog pricing applies */
		}
	}

	let quoteSequence = 0;
	let isQuoting = $state(false);
	let quoteDebounceTimer: ReturnType<typeof setTimeout> | null = null;
	let activeQuotePromise: Promise<void> | null = null;
	let bargainLineKey = $state<string | null>(null);

	// Drawer summary badge
	let drawerOpenState = $state<boolean | null>(null);
	let drawerExpectedCash = $state<number>(0);

	// Modals & inline controls (Customer, Discount, and ALL Payment controls are inline — zero popups!)
	let scannerOpen = $state(false);
	let receiptOpen = $state(false);
	let receiptOrder = $state<ReceiptOrder | null>(null);
	let heldOpen = $state(false);
	let shortcutsOpen = $state(false);
	// Reactive currency formatter tied to $settings so POS header/empty cart never flash "$0.00"
	const money = $derived.by(() => {
		void $settings.currency_code;
		void $settings.locale;
		return (n: number) => formatCurrency(Number.isFinite(n) ? n : 0);
	});

	// Walk-in warranty holder details (used when selling warranty items without a CRM customer)
	let warrantyCustomerName = $state('');
	let warrantyCustomerPhone = $state('');
	const cartHasWarranty = $derived(
		$settings.warranty_enabled !== 'false' &&
			cart.some((i) => Number((i as any).WarrantyDays ?? 0) > 0)
	);

	let drawerModalOpen = $state(false);

	// Inline quick-create customer & inline discount expand state
	let inlineNewCustomerOpen = $state(false);
	let newCustomerForm = $state({ name: '', email: '', phone: '' });
	let inlineDiscountOpen = $state(false);
	let customerInputRef = $state<HTMLInputElement | null>(null);
	let newCustomerNameRef = $state<HTMLInputElement | null>(null);
	let redeemPointsRef = $state<HTMLInputElement | null>(null);
	let discountInputRef = $state<HTMLInputElement | null>(null);
	let discountReasonRef = $state<HTMLInputElement | null>(null);
	let cartRegionRef = $state<HTMLDivElement | null>(null);
	let completeBtnRef = $state<HTMLButtonElement | null>(null);
	let activeZone = $state<'scan' | 'cart' | 'pay'>('scan');
	let omniboxListTouched = $state(false);

	let drawerDialogEl = $state<HTMLDialogElement | null>(null);

	// Held / parked carts
	let heldCarts = $state<HeldCartSnapshot[]>([]);

	const unitCache: Record<number, ProductUnit[]> = {};
	let searchDebounceTimer: ReturnType<typeof setTimeout> | null = null;

	function round6(v: number): number {
		return Math.round(v * 1000000) / 1000000;
	}

	function round2(v: number): number {
		return Math.round(v * 100) / 100;
	}

	function cartLineKey(productId: number, unitId?: number) {
		return `${productId}:${unitId ?? 0}`;
	}

	function loadHeldCarts() {
		if (!browser) return;
		try {
			const raw = window.localStorage.getItem(HELD_STORAGE_KEY);
			heldCarts = raw ? (JSON.parse(raw) as HeldCartSnapshot[]) : [];
		} catch {
			heldCarts = [];
		}
	}

	function persistHeldCarts(next: HeldCartSnapshot[]) {
		heldCarts = next;
		if (!browser) return;
		try {
			window.localStorage.setItem(HELD_STORAGE_KEY, JSON.stringify(next));
		} catch {
			// Ignore quota errors
		}
	}

	function focusOmnibox(selectAll = false) {
		activeZone = 'scan';
		void tick().then(() => {
			omniboxRef?.focus();
			if (selectAll) omniboxRef?.select();
		});
	}

	function focusCartZone() {
		if (cart.length === 0) {
			toast.info('Add an item first to edit the cart');
			focusOmnibox();
			return;
		}
		if (!selectedLineKey || !cart.some((i) => i.lineKey === selectedLineKey)) {
			selectedLineKey = cart[cart.length - 1].lineKey;
		}
		activeZone = 'cart';
		void tick().then(() => cartRegionRef?.focus());
	}

	function focusPayZone() {
		if (cart.length === 0) {
			toast.info('Scan or add an item first');
			focusOmnibox();
			return;
		}
		if (!paymentMethod) paymentMethod = 'CASH';
		activeZone = 'pay';
		void tick().then(() => {
			if (paymentMethod === 'CASH' && cashInputRef) {
				cashInputRef.focus();
				cashInputRef.select();
			} else if (paymentMethod === 'SPLIT' && splitFirstAmountRef) {
				splitFirstAmountRef.focus();
				splitFirstAmountRef.select();
			} else {
				completeBtnRef?.focus();
			}
		});
	}

	function openInlineNewCustomer(prefillName = '') {
		customerDropdownOpen = false;
		if (prefillName) {
			newCustomerForm = { name: prefillName, email: '', phone: '' };
		}
		inlineNewCustomerOpen = true;
		void tick().then(() => {
			newCustomerNameRef?.focus();
			newCustomerNameRef?.select();
		});
	}

	function detachCustomer() {
		selectedCustomer = null;
		customerAdvance = 0;
		pointsToRedeem = 0;
		customerSearchTerm = '';
		quotedPrices = {};
		quoteSequence++;
	}

	function focusCustomerInline() {
		inlineNewCustomerOpen = false;
		if (selectedCustomer) {
			if (isOnline && selectedCustomer.loyalty?.Points && selectedCustomer.loyalty.Points > 0 && redeemPointsRef) {
				void tick().then(() => {
					redeemPointsRef?.focus();
					redeemPointsRef?.select();
				});
			} else {
				// Quick-switch customer on F3 when already attached
				detachCustomer();
				void tick().then(() => {
					customerInputRef?.focus();
					customerInputRef?.select();
				});
			}
			return;
		}
		void tick().then(() => {
			customerInputRef?.focus();
			customerInputRef?.select();
		});
	}

	function toggleInlineDiscount() {
		if (!discountAvailable) {
			setPayment('CASH');
			return;
		}
		inlineDiscountOpen = true;
		void tick().then(() => {
			discountInputRef?.focus();
			discountInputRef?.select();
		});
	}

	// Sync native Cash Drawer <dialog> cleanly
	$effect(() => {
		if (!drawerDialogEl) return;
		if (drawerModalOpen && !drawerDialogEl.open) {
			drawerDialogEl.showModal();
		} else if (!drawerModalOpen && drawerDialogEl.open) {
			drawerDialogEl.close();
			void refreshDrawerSummary();
		}
	});

	const anyModalOpen = $derived(
		heldOpen ||
			shortcutsOpen ||
			drawerModalOpen ||
			scannerOpen ||
			receiptOpen
	);

	// Parse Omnibox quantity multiplier syntax: "5*SKU" or "2.5*rice"
	function parseOmniboxExpression(raw: string): { qty: number; query: string } {
		const trimmed = raw.trim();
		const match = /^(\d+(?:\.\d+)?)\s*\*\s*(.*)$/.exec(trimmed);
		if (match) {
			const qty = parseFloat(match[1]);
			if (Number.isFinite(qty) && qty > 0) {
				return { qty, query: match[2].trim() };
			}
		}
		return { qty: 1, query: trimmed };
	}

	const parsedOmnibox = $derived(parseOmniboxExpression(omniboxInput));

	// Instant client-side filter over loaded/cached catalog for zero-latency keyboard selection
	const visibleProducts = $derived.by(() => {
		const q = parsedOmnibox.query.toLowerCase();
		if (!q) return products;
		return products.filter(
			(p) =>
				p.Name.toLowerCase().includes(q) ||
				(p.SKU ?? '').toLowerCase().includes(q) ||
				(p.BarcodeUPC ?? '').toLowerCase().includes(q)
		);
	});

	$effect(() => {
		if (highlightedProductIdx >= visibleProducts.length) {
			highlightedProductIdx = Math.max(0, visibleProducts.length - 1);
		}
	});

	function getProductCommittedBaseQty(productId: number, excludeLineKey?: string): number {
		return cart.reduce((sum, item) => {
			if (item.id !== productId) return sum;
			if (excludeLineKey && item.lineKey === excludeLineKey) return sum;
			return round6(sum + item.quantity * (item.unitFactor || 1));
		}, 0);
	}

	async function refreshDrawerSummary() {
		if (!isOnline) return;
		try {
			const data = await cashDrawerApi.current();
			drawerOpenState = Boolean(data?.session);
			drawerExpectedCash = Number(data?.session?.SystemCash ?? 0);
		} catch {
			drawerOpenState = null;
		}
	}

	async function executeRefreshQuote() {
		if (quoteDebounceTimer) {
			clearTimeout(quoteDebounceTimer);
			quoteDebounceTimer = null;
		}
		const request = ++quoteSequence;
		if (!selectedCustomer || cart.length === 0 || !isOnline) {
			quotedPrices = {};
			isQuoting = false;
			return;
		}
		isQuoting = true;
		const snapshotLineKeys = cart.map((item) => item.lineKey);
		const reqPayload = {
			customerId: selectedCustomer.ID,
			items: cart.map((item) => ({
				productId: item.id,
				quantity: item.quantity,
				...(item.unitId ? { unitId: item.unitId } : {})
			}))
		};
		try {
			const data = await pricingApi.quote(reqPayload);
			if (request !== quoteSequence) return;
			const next: typeof quotedPrices = {};
			for (const [index, quote] of (data.items || []).entries()) {
				const key = snapshotLineKeys[index];
				if (key) next[key] = quote;
			}
			quotedPrices = next;
		} catch (error) {
			if (request === quoteSequence) {
				console.error('Error fetching price quote:', error);
				quotedPrices = {};
			}
		} finally {
			if (request === quoteSequence) {
				isQuoting = false;
			}
		}
	}

	function refreshQuote(immediate = false) {
		if (quoteDebounceTimer) {
			clearTimeout(quoteDebounceTimer);
			quoteDebounceTimer = null;
		}
		if (!selectedCustomer || cart.length === 0 || !isOnline) {
			quoteSequence++;
			quotedPrices = {};
			isQuoting = false;
			activeQuotePromise = null;
			return;
		}
		if (immediate) {
			activeQuotePromise = executeRefreshQuote();
			return;
		}
		isQuoting = true;
		quoteDebounceTimer = setTimeout(() => {
			activeQuotePromise = executeRefreshQuote();
		}, 120);
	}

	async function findProductByCode(rawCode: string) {
		const code = parseScan(rawCode).code;
		const lower = code.toLowerCase();
		const variants = new Set(codeVariants(code));
		const exactLocal = products.find(
			(p) =>
				(p.BarcodeUPC && variants.has(p.BarcodeUPC.toLowerCase())) ||
				(p.SKU && p.SKU.toLowerCase() === lower)
		);
		if (exactLocal) return { product: exactLocal, unit: null };
		if (!isOnline) {
			return await findCachedProductByCode(code);
		}
		try {
			return await barcodeApi.resolve(code);
		} catch {
			return await findCachedProductByCode(code);
		}
	}

	async function resolveBarcodeCode(code: string, qty = 1): Promise<boolean> {
		const trimmed = code.trim();
		if (!trimmed) return false;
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
			const added = await addToCart(mapped, resolved.unit, qty);
			if (added) {
				omniboxError = null;
				playScanBeep();
			}
			return added;
		}
		return false;
	}

	async function handleOmniboxSubmit() {
		const { qty, query } = parseOmniboxExpression(omniboxInput);
		omniboxError = null;

		// Empty omnibox + Enter:
		//  - If user arrowed through the catalog list (omniboxListTouched), add highlighted item!
		//  - Otherwise, if cart has items, jump straight to Payment / Tender!
		if (!query) {
			if (omniboxListTouched && visibleProducts[highlightedProductIdx]) {
				const added = await addToCart(visibleProducts[highlightedProductIdx], null, qty);
				if (added) {
					playScanBeep();
					omniboxListTouched = false;
					focusOmnibox();
				}
				return;
			}
			if (cart.length > 0 && !anyModalOpen) {
				focusTenderOrComplete();
			}
			return;
		}
		omniboxListTouched = false;

		// 1. Check exact local SKU/barcode match first (instant 0ms scanner path)
		const lower = query.toLowerCase();
		const exactLocal = products.find(
			(p) =>
				(p.BarcodeUPC && p.BarcodeUPC.toLowerCase() === lower) ||
				(p.SKU && p.SKU.toLowerCase() === lower)
		);
		if (exactLocal) {
			const added = await addToCart(exactLocal, null, qty);
			if (added) {
				omniboxError = null;
				playScanBeep();
				omniboxInput = '';
				highlightedProductIdx = 0;
				focusOmnibox();
			}
			return;
		}

		// 2. If the user's query matches visible catalog products (e.g. "3*sugar" or "rice"),
		//    add the highlighted tile immediately without firing a redundant /barcode/resolve 404.
		const highlighted = visibleProducts[highlightedProductIdx];
		if (highlighted) {
			const added = await addToCart(highlighted, null, qty);
			if (added) {
				omniboxError = null;
				playScanBeep();
				omniboxInput = '';
				highlightedProductIdx = 0;
				focusOmnibox();
			}
			return;
		}

		// 3. Fallback: resolve uncached product or selling-unit barcode via backend/IndexedDB.
		const matchedExact = await resolveBarcodeCode(query, qty);
		if (matchedExact) {
			omniboxInput = '';
			highlightedProductIdx = 0;
			focusOmnibox();
			return;
		}

		// 3. Inline non-blocking error + audio tone
		playErrorTone();
		omniboxError = `No product matched "${query}" — check barcode/SKU or press Esc to clear.`;
		focusOmnibox(true);
	}

	function handleOmniboxInput() {
		omniboxError = null;
		highlightedProductIdx = 0;
		const { query } = parseOmniboxExpression(omniboxInput);
		if (searchDebounceTimer) clearTimeout(searchDebounceTimer);
		// Refresh server search when query doesn't match loaded products locally
		if (isOnline && query.length >= 2) {
			searchDebounceTimer = setTimeout(() => {
				if (visibleProducts.length === 0) {
					void fetchProducts(query);
				}
			}, 260);
		} else if (!query && products.length === 0) {
			void fetchProducts('');
		}
	}

	function handleOmniboxKeydown(e: KeyboardEvent) {
		if (e.altKey || e.ctrlKey || e.metaKey) return;
		if (e.key === 'ArrowDown') {
			e.preventDefault();
			omniboxListTouched = true;
			if (visibleProducts.length > 0) {
				highlightedProductIdx = (highlightedProductIdx + 1) % visibleProducts.length;
			}
		} else if (e.key === 'ArrowUp') {
			e.preventDefault();
			omniboxListTouched = true;
			if (visibleProducts.length > 0) {
				highlightedProductIdx =
					(highlightedProductIdx - 1 + visibleProducts.length) % visibleProducts.length;
			}
		} else if (e.key === 'Enter') {
			e.preventDefault();
			void handleOmniboxSubmit();
		} else if (e.key === 'Escape') {
			e.preventDefault();
			omniboxInput = '';
			omniboxError = null;
			omniboxListTouched = false;
			highlightedProductIdx = 0;
			void fetchProducts('');
		} else if (e.key === 'Tab' && !e.shiftKey && cart.length > 0) {
			e.preventDefault();
			focusCartZone();
		} else if (omniboxInput === '' && cart.length > 0) {
			if (e.key === 'ArrowRight') {
				e.preventDefault();
				focusCartZone();
			} else if (e.key === '+' || e.key === '=') {
				e.preventDefault();
				adjustSelectedLineQty(1);
			} else if (e.key === '-') {
				e.preventDefault();
				adjustSelectedLineQty(-1);
			}
		}
	}

	const fetchPromotions = async () => {
		if (!isOnline) {
			promotions = await getCachedPromotions();
			return;
		}
		try {
			promotions = await promotionsApi.list(true);
			await cacheCatalogPromotions(promotions);
		} catch (error) {
			console.error('Error fetching promotions:', error);
			promotions = await getCachedPromotions();
		}
	};

	const fetchProducts = async (search = '') => {
		isCatalogLoading = true;
		try {
			if (!isOnline) {
				products = await searchCachedProducts(search, fetchStatus, fetchLimit);
				servingFromCache = true;
				return;
			}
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
			servingFromCache = false;
			await cacheCatalogProducts(products);
		} catch (error) {
			console.error('Error fetching products:', error);
			const cached = await searchCachedProducts(search, fetchStatus, fetchLimit);
			if (cached.length > 0) {
				products = cached;
				servingFromCache = true;
			}
		} finally {
			isCatalogLoading = false;
		}
	};

	onMount(() => {
		loadHeldCarts();
		void Promise.all([fetchProducts(), fetchPromotions(), refreshDrawerSummary()]);
		focusOmnibox();

		const handleOfflineSync = (e: Event) => {
			const detail = (e as CustomEvent<SyncQueueResult>).detail;
			if (!detail) return;
			if (detail.synced > 0) {
				void fetchProducts('');
				if (detail.reconciled > 0) {
					toast.warning(
						`${detail.reconciled} offline sale${detail.reconciled === 1 ? '' : 's'} reconciled under Allow & Flag — negative stock alert created for manager review.`
					);
				} else {
					toast.success(
						`Synced ${detail.synced} queued offline sale${detail.synced === 1 ? '' : 's'}.`
					);
				}
			}
			if (detail.conflicts > 0) {
				toast.error(
					`${detail.conflicts} offline sale${detail.conflicts === 1 ? '' : 's'} moved to the Conflict Queue — review in the top banner.`
				);
			}
		};
		window.addEventListener('offline-sync', handleOfflineSync);
		return () => window.removeEventListener('offline-sync', handleOfflineSync);
	});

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
			if (p.ProductID === product.ID) score = 2;
			else if (p.SubCategoryID && p.SubCategoryID === product.SubCategoryID) score = 1;
			else if (p.CategoryID && p.CategoryID === product.CategoryID) score = 0;

			if (score > -1) {
				if (
					score > bestScore ||
					(score === bestScore &&
						bestPromo &&
						(p.Priority > bestPromo.Priority ||
							(p.Priority === bestPromo.Priority && p.DiscountValue > bestPromo.DiscountValue)))
				) {
					bestScore = score;
					bestPromo = p;
				}
			}
		}

		if (bestPromo) {
			if (bestPromo.DiscountType === 'PERCENTAGE') {
				bestPrice = originalPrice * (1 - bestPromo.DiscountValue / 100);
			} else {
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
		if (!customerId || !isOnline) {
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

	function attachCustomer(cust: PosCustomer) {
		selectedCustomer = cust;
		customerSearchTerm = '';
		customerResults = [];
		customerDropdownOpen = false;
		customerHighlightIdx = 0;
		void cacheCustomers([cust]);
		void refreshCustomerAdvance(cust.ID);
		void refreshQuote();
		focusOmnibox();
	}

	async function fetchCustomerMatches(rawQuery: string): Promise<PosCustomer[]> {
		const q = rawQuery.trim();
		customerSearching = true;
		try {
			if (!isOnline) {
				const cached = (await searchCachedCustomers(q)) as PosCustomer[];
				customerResults = cached;
				customerHighlightIdx = 0;
				return cached;
			}
			const response = await api.get('/crm/customers', {
				params: { q, limit: 8 }
			});
			const list: PosCustomer[] = response.data.users || response.data.customers || [];
			if (list.length > 0) {
				await cacheCustomers(list);
			}
			customerResults = list;
			customerHighlightIdx = 0;
			return list;
		} catch (error) {
			console.error('Error searching customers:', error);
			const cached = (await searchCachedCustomers(q)) as PosCustomer[];
			customerResults = cached;
			customerHighlightIdx = 0;
			return cached;
		} finally {
			customerSearching = false;
		}
	}

	function handleCustomerInput() {
		customerDropdownOpen = true;
		if (customerDebounceTimer) clearTimeout(customerDebounceTimer);
		const q = customerSearchTerm;
		customerDebounceTimer = setTimeout(() => {
			void fetchCustomerMatches(q);
		}, 180);
	}

	function handleCustomerFocus() {
		customerDropdownOpen = true;
		if (customerResults.length === 0) {
			void fetchCustomerMatches(customerSearchTerm);
		}
	}

	const handleCustomerSearch = async () => {
		const q = customerSearchTerm.trim();
		if (!q) {
			if (customerResults[customerHighlightIdx]) {
				attachCustomer(customerResults[customerHighlightIdx]);
			}
			return;
		}
		if (customerResults.length > 0 && customerResults[customerHighlightIdx]) {
			attachCustomer(customerResults[customerHighlightIdx]);
			return;
		}
		const list = await fetchCustomerMatches(q);
		if (list.length === 1) {
			attachCustomer(list[0]);
		} else if (list.length > 1) {
			customerDropdownOpen = true;
		} else if (isOnline) {
			try {
				const exact = await crmApi.lookupCustomer(q);
				if (exact) {
					attachCustomer(exact);
					return;
				}
			} catch {
				// fall through to not found toast
			}
			toast.error($t('pos.toasts.customer_not_found'));
		} else {
			toast.error('Customer not found in offline cache');
		}
	};

	const getAvailableStock = (product: PosProduct) => {
		const committedBase = getProductCommittedBaseQty(product.ID);
		const currentStock = product.stock ? product.stock.currentQuantity : 0;
		return Math.max(0, round6(currentStock - committedBase));
	};

	async function loadProductUnits(productId: number): Promise<ProductUnit[]> {
		if (unitCache[productId]) return unitCache[productId];
		if (!isOnline) {
			const cached = await getCachedProductUnits(productId);
			if (cached.length > 0) unitCache[productId] = cached;
			return cached;
		}
		try {
			const fetched = (await unitsApi.productUnits(productId, { includeCompatible: true })).filter(
				(u) => u.IsActive !== false
			);
			unitCache[productId] = fetched;
			await cacheProductUnits(productId, fetched);
			return fetched;
		} catch {
			return await getCachedProductUnits(productId);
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

	const addToCart = async (
		product: PosProduct,
		scannedUnit: ProductUnit | null = null,
		qtyToAdd = 1
	): Promise<boolean> => {
		const units = await loadProductUnits(product.ID);
		const matchedUnit = scannedUnit
			? units.find(
					(u) => u.UnitID === scannedUnit.UnitID || (u.Barcode && u.Barcode === scannedUnit.Barcode)
				) ?? scannedUnit
			: undefined;

		const safeQty = product.AllowFractional
			? Math.max(0.0001, round6(qtyToAdd))
			: Math.max(1, Math.round(qtyToAdd));
		const targetUnitId = matchedUnit?.UnitID;
		const targetFactor = matchedUnit?.Factor && matchedUnit.Factor > 0 ? matchedUnit.Factor : 1;
		const targetKey = cartLineKey(product.ID, targetUnitId);

		const stockLimit = product.stock ? product.stock.currentQuantity : 0;
		const committedBase = getProductCommittedBaseQty(product.ID);
		const neededBase = round6(safeQty * targetFactor);

		if (committedBase + neededBase > stockLimit + 1e-9) {
			if (isOnline) {
				playErrorTone();
				omniboxError = `Insufficient stock for ${product.Name} (${Math.max(0, round6(stockLimit - committedBase))} available).`;
				toast.error($t('pos.toasts.out_of_stock'));
				return false;
			}
			toast.warning(
				`Offline low/zero cached stock for ${product.Name} — verify physical item; will reconcile via Allow & Flag on sync.`
			);
		}

		const existingItem = cart.find((item) => item.lineKey === targetKey);
		if (existingItem) {
			existingItem.quantity = round6(existingItem.quantity + safeQty);
			cart = [...cart];
		} else {
			const item: PosCartItem = {
				...product,
				id: product.ID,
				lineKey: targetKey,
				quantity: safeQty,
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
		selectedLineKey = targetKey;
		void loadBatchInfo(product.ID);
		void refreshQuote();
		return true;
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
		if (!nextUnit && !usedUnitIds.has(0)) useBase = true;
		if (!nextUnit && !useBase) {
			toast.info('All configured units for this product are already in the cart');
			return;
		}

		const factor = !useBase && nextUnit && nextUnit.Factor > 0 ? nextUnit.Factor : 1;
		const stockLimit = source.stock ? source.stock.currentQuantity : 0;
		const committedBase = getProductCommittedBaseQty(source.id);
		if (committedBase + factor > stockLimit + 1e-9 && isOnline) {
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
		selectedLineKey = newItem.lineKey;
		void refreshQuote();
	};

	const removeFromCart = (lineKey: string) => {
		const idx = cart.findIndex((i) => i.lineKey === lineKey);
		cart = cart.filter((item) => item.lineKey !== lineKey);
		if (selectedLineKey === lineKey) {
			selectedLineKey = cart[Math.min(idx, cart.length - 1)]?.lineKey ?? null;
		}
		if (cart.length === 0) {
			focusOmnibox();
		}
		refreshQuote();
	};

	const updateQuantity = (lineKey: string, quantity: number) => {
		const item = cart.find((i) => i.lineKey === lineKey);
		if (!item) return;

		const minQty = item.AllowFractional ? 0.0001 : 1;
		if (!(quantity > 0)) quantity = minQty;
		quantity = item.AllowFractional ? round6(quantity) : Math.max(1, Math.round(quantity));

		const factor = item.unitFactor || 1;
		const stockLimit = item.stock ? item.stock.currentQuantity : 0;
		const otherBase = getProductCommittedBaseQty(item.id, lineKey);
		const remainingBase = Math.max(0, round6(stockLimit - otherBase));
		const maxSellingQty = item.AllowFractional
			? Math.floor((remainingBase / factor) * 10000) / 10000
			: Math.floor(remainingBase / factor);

		if (quantity * factor > remainingBase + 1e-9) {
			if (!isOnline) {
				toast.warning(
					`Offline quantity exceeds cached stock for ${item.Name} — verify physical shelf; will reconcile on sync.`
				);
				item.quantity = quantity;
			} else {
				playErrorTone();
				toast.error(
					$t('pos.toasts.stock_limit_reached', {
						stock: `${maxSellingQty} ${item.unitSymbol || item.BaseUnitSymbol || 'base'}`
					})
				);
				if (maxSellingQty >= minQty) item.quantity = maxSellingQty;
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

		const pu =
			unitId && item.units ? item.units.find((u: ProductUnit) => u.UnitID === unitId) : undefined;
		const newFactor = pu && pu.Factor > 0 ? pu.Factor : 1;
		const stockLimit = item.stock ? item.stock.currentQuantity : 0;
		const minQty = item.AllowFractional ? 0.0001 : 1;

		const collision = cart.find((i) => i.lineKey === newKey);
		if (collision) {
			const otherBase = getProductCommittedBaseQty(item.id, lineKey) - collision.quantity * newFactor;
			const remainingBase = Math.max(0, round6(stockLimit - Math.max(0, otherBase)));
			const combined = round6(collision.quantity + item.quantity);
			const maxSelling = item.AllowFractional
				? Math.floor((remainingBase / newFactor) * 10000) / 10000
				: Math.floor(remainingBase / newFactor);
			if (maxSelling < minQty && isOnline) {
				toast.error($t('pos.toasts.out_of_stock'));
				cart = [...cart];
				return;
			}
			collision.quantity = isOnline ? Math.min(combined, maxSelling) : combined;
			cart = cart.filter((i) => i.lineKey !== lineKey);
			selectedLineKey = collision.lineKey;
			void refreshQuote();
			return;
		}

		const otherBase = getProductCommittedBaseQty(item.id, lineKey);
		const remainingBase = Math.max(0, round6(stockLimit - otherBase));
		let nextQty = item.quantity;
		let adjusted = false;
		if (nextQty * newFactor > remainingBase + 1e-9 && isOnline) {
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

		item.overrideUnitPrice = undefined;
		item.overrideReason = '';
		item.overrideApprovalCode = '';
		item.saveAsCustomerPrice = false;
		item.quantity = nextQty;
		applyUnitToItem(item, pu);
		selectedLineKey = item.lineKey;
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
		selectedLineKey = null;
		quotedPrices = {};
		quoteSequence++;
		discountType = 'percent';
		discountValue = 0;
		discountReason = '';
		pointsToRedeem = 0;
		dueDate = '';
		warrantyCustomerName = '';
		warrantyCustomerPhone = '';
		omniboxError = null;
		focusOmnibox();
	};

	function getActiveCartLine(): PosCartItem | undefined {
		if (cart.length === 0) return undefined;
		return cart.find((i) => i.lineKey === selectedLineKey) ?? cart[cart.length - 1];
	}

	function moveCartSelection(delta: number) {
		if (cart.length === 0) return;
		const idx = cart.findIndex((i) => i.lineKey === selectedLineKey);
		const nextIdx =
			idx === -1
				? delta > 0
					? 0
					: cart.length - 1
				: (idx + delta + cart.length) % cart.length;
		selectedLineKey = cart[nextIdx].lineKey;
	}

	function adjustSelectedLineQty(delta: number) {
		const active = getActiveCartLine();
		if (!active) return;
		const next = active.quantity + delta;
		if (next <= 0) {
			removeFromCart(active.lineKey);
		} else {
			updateQuantity(active.lineKey, next);
		}
	}

	function holdCurrentCart() {
		if (cart.length === 0) {
			toast.info('Add items before parking a sale');
			return;
		}
		const id = crypto.randomUUID();
		const customerName = selectedCustomer
			? [selectedCustomer.FirstName, selectedCustomer.LastName].filter(Boolean).join(' ') ||
				selectedCustomer.Username
			: undefined;
		const snapshot: HeldCartSnapshot = {
			id,
			label: customerName || `Walk-in #${heldCarts.length + 1}`,
			heldAt: new Date().toISOString(),
			itemCount: cart.length,
			total,
			customerName,
			payload: {
				cart: $state.snapshot(cart),
				selectedCustomer: $state.snapshot(selectedCustomer),
				discountType,
				discountValue,
				discountReason,
				paymentMethod
			} satisfies ParkedState
		};
		persistHeldCarts([snapshot, ...heldCarts]);
		clearCart();
		selectedCustomer = null;
		customerAdvance = 0;
		customerSearchTerm = '';
		toast.success(`Sale parked (${snapshot.label}) — press F7 to recall`);
	}

	function recallHeldCart(id: string) {
		const target = heldCarts.find((h) => h.id === id);
		if (!target) return;
		const state = target.payload as ParkedState;
		cart = state.cart ?? [];
		selectedLineKey = cart[cart.length - 1]?.lineKey ?? null;
		selectedCustomer = state.selectedCustomer ?? null;
		discountType = state.discountType || 'percent';
		discountValue = state.discountValue || 0;
		discountReason = state.discountReason || '';
		paymentMethod = state.paymentMethod || 'CASH';
		persistHeldCarts(heldCarts.filter((h) => h.id !== id));
		void refreshCustomerAdvance(selectedCustomer?.ID);
		void refreshQuote();
		toast.success(`Recalled parked sale (${target.label})`);
		focusOmnibox();
	}

	function deleteHeldCart(id: string) {
		persistHeldCarts(heldCarts.filter((h) => h.id !== id));
	}

	function toggleMute() {
		soundMuted = !soundMuted;
		setSoundMuted(soundMuted);
	}

	function parseFiniteSetting(raw: string | number | undefined, fallback: number): number {
		const n = typeof raw === 'number' ? raw : parseFloat(String(raw ?? ''));
		return Number.isFinite(n) ? n : fallback;
	}

	/**
	 * Batch pricing: the batches this line will actually be drawn from set the
	 * shelf price (quantity-weighted when the line spans batches), and the
	 * printed MRP caps it. Mirrors the server's checkout calculation.
	 */
	const batchAdjusted = <
		T extends Pick<PosCartItem, 'ID' | 'Name' | 'SellingPrice' | 'unitFactor' | 'explicitUnitPrice'>
	>(
		item: T & {
			quantity?: number;
			batchId?: number;
		}
	): { product: T; explicit?: number; mrpCap: number | null } | null => {
		const info = batchInfo[item.ID];
		if (!info || info.batches.length === 0) return null;
		const factor = item.unitFactor || 1;
		const baseQty = Math.max(0, (item.quantity ?? 1) * factor);
		const pv = previewBatchPrice(info.batches, baseQty || factor, info.catalogPrice, item.batchId ?? null);
		const mrpCap = info.enforceMRP && pv.mrpCap ? Math.round(pv.mrpCap * factor * 10000) / 10000 : null;
		if (info.pricingMode !== 'batch' || !pv.usesBatchPrice) return { product: item, explicit: item.explicitUnitPrice, mrpCap };
		const explicit =
			item.explicitUnitPrice && item.SellingPrice > 0
				? Math.round(((item.explicitUnitPrice * pv.unitPrice) / item.SellingPrice) * 10000) / 10000
				: undefined;
		return { product: { ...item, SellingPrice: pv.unitPrice }, explicit, mrpCap };
	};

	const getLineBasePrice = (
		item: Pick<
			PosCartItem,
			'lineKey' | 'unitFactor' | 'explicitUnitPrice' | 'ID' | 'Name' | 'SellingPrice' | 'CategoryID' | 'SubCategoryID'
		> & { quantity?: number; batchId?: number }
	): number => {
		const quoted = quotedPrices[item.lineKey];
		if (quoted && quoted.source !== 'catalog' && quoted.source !== 'batch') return quoted.unitPrice;
		const adj = batchAdjusted(item);
		const price = adj
			? getProductPrice(adj.product, item.unitFactor || 1, adj.explicit).price
			: getProductPrice(item, item.unitFactor || 1, item.explicitUnitPrice).price;
		return adj?.mrpCap != null ? Math.min(price, adj.mrpCap) : price;
	};

	const updateLineBatch = (lineKey: string, batchId: number | undefined) => {
		const item = cart.find((i) => i.lineKey === lineKey);
		if (!item) return;
		item.batchId = batchId;
		cart = [...cart];
	};
	const updateLineSerials = (lineKey: string, serials: string[]) => {
		const item = cart.find((i) => i.lineKey === lineKey);
		if (!item) return;
		item.serialNumbers = serials;
		cart = [...cart];
	};
	const missingSerialLine = $derived(
		cart.find(
			(i) =>
				i.SerialTracking === 'required' &&
				(i.serialNumbers?.length ?? 0) < Math.round(i.quantity * (i.unitFactor || 1))
		)
	);

	const getLinePrice = (
		item: Pick<
			PosCartItem,
			| 'lineKey'
			| 'unitFactor'
			| 'explicitUnitPrice'
			| 'overrideUnitPrice'
			| 'ID'
			| 'Name'
			| 'SellingPrice'
			| 'CategoryID'
			| 'SubCategoryID'
		>
	): number => {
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
	const priceOverrideRequireReason = $derived($settings.price_override_require_reason !== 'false');
	const priceOverrideMaxDiscountPct = $derived(
		parseFiniteSetting($settings.price_override_max_discount_percent, 25)
	);
	const priceOverrideMinMarginPct = $derived(
		parseFiniteSetting($settings.price_override_min_margin_percent, 0)
	);
	const priceOverrideAllowBelowCost = $derived(
		$settings.price_override_allow_below_cost === 'true'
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

	const taxSummary = $derived.by(() => {
		const globalRatePct = $settings.tax_rate_percentage || 0;
		if (cart.length === 0) return { netSubtotal: 0, tax: 0, total: 0 };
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
			return { ok: false, reason: 'Split total must equal order total' };
		}
		if (needsCustomer && !selectedCustomer) {
			return { ok: false, reason: 'Customer required for credit or advance legs' };
		}
		if (advSum > customerAdvance + 0.001) {
			return { ok: false, reason: 'Advance leg exceeds customer balance' };
		}
		return { ok: true, reason: '' };
	});

	const parsedCashTendered = $derived.by(() => {
		const raw = String(cashTendered ?? '').trim();
		if (raw === '') return total;
		const n = parseFloat(raw);
		return Number.isFinite(n) && n >= 0 ? round2(n) : 0;
	});
	const cashChangeDue = $derived(round2(parsedCashTendered - total));
	const cashShortfall = $derived(
		paymentMethod === 'CASH' &&
			String(cashTendered ?? '').trim() !== '' &&
			parsedCashTendered + 0.005 < total
	);
	const cashQuickChips = $derived.by(() => {
		if (total <= 0) return [];
		const base = Math.ceil(total);
		const set = new Set<number>([round2(total)]);
		for (const step of [100, 500, 1000, 2000, 5000]) {
			const up = Math.ceil(base / step) * step;
			if (up > total) set.add(up);
		}
		return Array.from(set)
			.sort((a, b) => a - b)
			.slice(0, 4);
	});
	function buildDefaultSplitLegs(orderTotal: number): SplitLeg[] {
		const safeTotal = Math.max(0, round2(orderTotal));
		if (safeTotal <= 0) {
			return [
				{ method: 'cash', amount: 0, reference: '' },
				{ method: 'bkash', amount: 0, reference: '' }
			];
		}
		const secondHalf = Math.floor((safeTotal * 100) / 2) / 100;
		const firstHalf = round2(safeTotal - secondHalf);
		return [
			{ method: 'cash', amount: firstHalf, reference: '' },
			{ method: 'bkash', amount: secondHalf, reference: '' }
		];
	}

	function syncSplitLegsToTotal(nextTotal: number) {
		const safeTotal = Math.max(0, round2(nextTotal));
		if (safeTotal <= 0) {
			splitPayments = buildDefaultSplitLegs(0);
			return;
		}
		if (splitPayments.length < 2) {
			splitPayments = buildDefaultSplitLegs(safeTotal);
			return;
		}
		const prefixSum = round2(
			splitPayments.slice(0, -1).reduce((s, l) => s + (Number(l.amount) || 0), 0)
		);
		if (prefixSum > 0 && prefixSum < safeTotal) {
			const updated = splitPayments.map((l) => ({ ...l }));
			updated[updated.length - 1].amount = round2(safeTotal - prefixSum);
			splitPayments = updated;
			return;
		}
		// Re-split evenly across existing leg methods when total shrinks below prefix or starts at 0
		const count = splitPayments.length;
		const share = Math.floor((safeTotal * 100) / count) / 100;
		const updated = splitPayments.map((l) => ({ ...l, amount: share }));
		const tailSum = round2(share * (count - 1));
		updated[0].amount = round2(safeTotal - tailSum);
		splitPayments = updated;
	}

	$effect(() => {
		if (paymentMethod !== 'SPLIT') {
			lastSyncedSplitTotal = null;
			return;
		}
		const currentTotal = total;
		if (lastSyncedSplitTotal === null || Math.abs(lastSyncedSplitTotal - currentTotal) > 0.005) {
			lastSyncedSplitTotal = currentTotal;
			syncSplitLegsToTotal(currentTotal);
		}
	});

	const canCompleteOrder = $derived(
		cart.length > 0 &&
			!isQuoting &&
			!!paymentMethod &&
			!cashShortfall &&
			(paymentMethod !== 'CREDIT' || !!selectedCustomer) &&
			(paymentMethod !== 'ADVANCE' || (!!selectedCustomer && total <= customerAdvance + 0.001)) &&
			splitValidation.ok &&
			!loyaltyDiscountInvalid &&
			!discountInvalid &&
			!overrideInvalid
	);

	const setPayment = (method: string) => {
		if (!isOnline && method !== 'CASH') {
			toast.error('Offline mode supports Cash checkout only.');
			return;
		}
		paymentMethod = method;
		if (method === 'SPLIT') {
			const curSum = round2(splitPayments.reduce((s, l) => s + (Number(l.amount) || 0), 0));
			if (splitPayments.length < 2 || Math.abs(curSum - total) > 0.005) {
				splitPayments = buildDefaultSplitLegs(total);
				lastSyncedSplitTotal = total;
			}
		}
	};

	function focusTenderOrComplete() {
		if (cart.length === 0) {
			toast.info('Scan or add an item first');
			focusOmnibox();
			return;
		}
		if (!paymentMethod) paymentMethod = 'CASH';
		if (paymentMethod === 'CASH' && document.activeElement !== cashInputRef) {
			focusPayZone();
			return;
		}
		if (paymentMethod !== 'CASH' && activeZone !== 'pay') {
			focusPayZone();
			return;
		}
		void completeOrder();
	}

	async function quickExactCashCheckout() {
		if (cart.length === 0 || isProcessing) return;
		paymentMethod = 'CASH';
		cashTendered = '';
		await completeOrder();
	}

	const completeOrder = async () => {
		if (quoteDebounceTimer || isQuoting) {
			await executeRefreshQuote();
		} else if (activeQuotePromise) {
			await activeQuotePromise;
		}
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
		if (missingSerialLine) {
			toast.error(`Scan the serial/IMEI for ${missingSerialLine.Name}`, {
				description: `${missingSerialLine.serialNumbers?.length ?? 0} of ${Math.round(
					missingSerialLine.quantity * (missingSerialLine.unitFactor || 1)
				)} scanned — open the # chip on the line.`
			});
			selectedLineKey = missingSerialLine.lineKey;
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
		if (!isOnline) {
			if (redeemablePoints > 0) {
				toast.error('Loyalty point redemption requires an online connection to prevent double-spend.');
				return;
			}
			const nonCashSplit =
				paymentMethod === 'SPLIT' && splitPayments.some((leg) => leg.method !== 'cash');
			if (paymentMethod !== 'CASH' && !(paymentMethod === 'SPLIT' && !nonCashSplit)) {
				toast.error(
					'Offline mode supports Cash checkout only. Card, bKash, Credit, and Advance require live verification.'
				);
				return;
			}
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

			const { terminalId, orderRef } = nextOfflineOrderRef();
			const occurredAtIso = new Date().toISOString();
			const itemsSnapshot = [...cart];
			const totalSnapshot = total;
			const subtotalSnapshot = taxableSubtotal;
			const taxSnapshot = tax;
			const discountSnapshot = round2(manualDiscountAmount + loyaltyDiscount);
			const paymentSnapshot = paymentMethod || 'CASH';
			const customerSnapshot = selectedCustomer;

			const payload: Record<string, unknown> = {
				items: cart.map((item) => ({
					productId: item.id,
					quantity: item.quantity,
					...(item.unitId ? { unitId: item.unitId } : {}),
					...(item.batchId ? { batchId: item.batchId } : {}),
					...(item.serialNumbers && item.serialNumbers.length > 0
						? { serialNumbers: item.serialNumbers }
						: {}),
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
				...(!selectedCustomer && warrantyCustomerName.trim()
					? { warrantyCustomerName: warrantyCustomerName.trim() }
					: {}),
				...(!selectedCustomer && warrantyCustomerPhone.trim()
					? { warrantyCustomerPhone: warrantyCustomerPhone.trim() }
					: {}),
				paymentMethod: paymentMethod ? paymentMethod.toLowerCase() : paymentMethod,
				pointsToRedeem: redeemablePoints,
				manualDiscountType: manualDiscountAmount > 0 ? discountType : '',
				manualDiscountValue: manualDiscountAmount > 0 ? discountValue : 0,
				manualDiscountReason: manualDiscountAmount > 0 ? discountReason.trim() : '',
				offlineTerminalId: terminalId,
				offlineOrderRef: orderRef,
				offlineOccurredAt: occurredAtIso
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
				(paymentMethod === 'SPLIT' &&
					splitPayments.some((l) => l.method === 'credit' && l.amount > 0));
			if (hasCreditDue && dueDate) {
				payload.dueDate = new Date(dueDate).toISOString();
			}

			const offlineSummary = {
				offlineOrderRef: orderRef,
				terminalId,
				total: totalSnapshot,
				itemCount: itemsSnapshot.length,
				itemsPreview:
					itemsSnapshot
						.slice(0, 3)
						.map((i) => `${i.Name} ×${i.quantity}`)
						.join(', ') +
					(itemsSnapshot.length > 3 ? ` +${itemsSnapshot.length - 3} more` : ''),
				paymentMethod: paymentSnapshot.toLowerCase(),
				customerName: customerSnapshot
					? [customerSnapshot.FirstName, customerSnapshot.LastName].filter(Boolean).join(' ') ||
						customerSnapshot.Username
					: undefined,
				occurredAt: occurredAtIso
			};

			const { data: checkoutRes } = await api.post<{
				order?: ReceiptOrder;
				queued?: boolean;
				offline?: boolean;
				oversold?: boolean;
			}>('/sales/checkout', payload, {
				headers: { 'X-Offline-Summary': JSON.stringify(offlineSummary) }
			});
			invalidateCache('products:');
			invalidateCache('dashboard:');

			playSuccessChime();

			if (checkoutRes?.queued) {
				await applyLocalStockDelta(
					itemsSnapshot.map((i) => ({
						productId: i.id,
						baseQty: round6(i.quantity * (i.unitFactor || 1))
					}))
				);
				toast.warning(`Saved offline (${orderRef}) — will auto-sync when connection returns.`, {
					id: toastId
				});
				receiptOrder = {
					OrderNumber: orderRef,
					OrderDate: occurredAtIso,
					Subtotal: subtotalSnapshot,
					TaxAmount: taxSnapshot,
					DiscountAmount: discountSnapshot,
					TotalAmount: totalSnapshot,
					PaymentMethod: paymentSnapshot,
					Status: 'QUEUED_OFFLINE',
					Customer: customerSnapshot
						? {
								FirstName: customerSnapshot.FirstName,
								LastName: customerSnapshot.LastName,
								Username: customerSnapshot.Username
							}
						: null,
					OrderItems: itemsSnapshot.map((i) => ({
						Product: { Name: i.Name, SKU: i.SKU },
						Unit: i.unitSymbol ? { Symbol: i.unitSymbol } : null,
						Quantity: i.quantity,
						UnitPrice: getLinePrice(i),
						TotalPrice: round2(getLinePrice(i) * i.quantity)
					}))
				};
				if ($settings.print_auto_open_pos !== 'false') {
					receiptOpen = true;
				}
			} else {
				const shouldAutoPrint = $settings.print_auto_open_pos !== 'false';
				if (checkoutRes?.order) {
					receiptOrder = checkoutRes.order;
					if (shouldAutoPrint) {
						receiptOpen = true;
					}
				}
				toast.success($t('pos.toasts.order_success'), {
					id: toastId,
					...(!shouldAutoPrint && checkoutRes?.order
						? {
								action: {
									label: 'Print / PDF',
									onClick: () => (receiptOpen = true)
								}
							}
						: {})
				});
				if (selectedCustomer && potentialPoints > 0) {
					toast.info($t('pos.toasts.loyalty_earned', { points: potentialPoints }));
				}
			}

			cart = [];
			selectedLineKey = null;
			quotedPrices = {};
			batchInfo = {}; // stock moved: refetch batches on next add
			quoteSequence++;
			paymentMethod = 'CASH';
			cashTendered = '';
			splitPayments = [];
			lastSyncedSplitTotal = null;
			selectedCustomer = null;
			customerAdvance = 0;
			customerSearchTerm = '';
			warrantyCustomerName = '';
			warrantyCustomerPhone = '';
			pointsToRedeem = 0;
			dueDate = '';
			discountType = 'percent';
			discountValue = 0;
			discountReason = '';

			await Promise.all([fetchProducts(''), refreshDrawerSummary()]);
			focusOmnibox();
		} catch (error: unknown) {
			console.error('Error completing order:', error);
			playErrorTone();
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
				firstName,
				lastName,
				phoneNumber: form.phone,
				role: 'Customer'
			});
			selectedCustomer = newUser;
			await cacheCustomers([newUser]);
			toast.success($t('pos.toasts.customer_created'));
			inlineNewCustomerOpen = false;
			newCustomerForm = { name: '', email: '', phone: '' };
			focusOmnibox();
			return true;
		} catch (error) {
			console.error('Error creating customer:', error);
			toast.error($t('pos.toasts.create_fail'));
			return false;
		}
	};

	async function handleGenerateApprovalCode(
		item: Pick<PosCartItem, 'id' | 'Name' | 'unitId'>,
		approvedPrice: number,
		reason: string
	): Promise<string | null> {
		try {
			const approval = await pricingApi.approvePriceOverride({
				productId: item.id,
				...(item.unitId ? { unitId: item.unitId } : {}),
				...(selectedCustomer ? { customerId: selectedCustomer.ID } : {}),
				approvedUnitPrice: String(approvedPrice),
				reason: reason || 'Manager POS approval',
				ttlMinutes: 15
			});
			if (navigator.clipboard?.writeText) {
				void navigator.clipboard.writeText(approval.Code).catch(() => {});
			}
			toast.success(`Manager code issued: ${approval.Code}`, {
				description: `Valid 15m for ${item.Name} at ≥ ${formatCurrency(approval.ApprovedUnitPrice)} (copied)`
			});
			return approval.Code;
		} catch (error) {
			const msg =
				(error as { response?: { data?: { error?: string } }; message?: string })?.response?.data
					?.error || 'Could not generate approval code';
			toast.error('Approval failed', { description: msg });
			return null;
		}
	}

	function cycleSelectedLineUnit(direction: 1 | -1 = 1) {
		const active = getActiveCartLine();
		if (!active || !active.units || active.units.length === 0) return;
		const options: Array<number | undefined> = [undefined, ...active.units.map((u) => u.UnitID)];
		const currentIdx = options.indexOf(active.unitId);
		const nextIdx = (currentIdx + direction + options.length) % options.length;
		updateUnit(active.lineKey, options[nextIdx]);
	}

	function cyclePaymentMethod(direction: 1 | -1) {
		const available = quickMethods.filter((m) => isOnline || m.offlineSafe);
		if (available.length === 0) return;
		const idx = available.findIndex((m) => m.id === paymentMethod);
		const next = available[(idx + direction + available.length) % available.length];
		if (next) {
			setPayment(next.id);
			if (activeZone === 'pay') focusPayZone();
		}
	}

	// Global zero-mouse keyboard engine (uses e.code for Alt combos so macOS Option-glyphs never break!)
	function handlePosKeydown(e: KeyboardEvent) {
		const el = e.target as HTMLElement | null;
		const isTyping = Boolean(el && ['INPUT', 'TEXTAREA', 'SELECT'].includes(el.tagName));

		// Ctrl+Enter / Cmd+Enter: Instant complete sale from anywhere (MacBook-friendly alternative to F12!)
		if ((e.ctrlKey || e.metaKey) && e.key === 'Enter' && !anyModalOpen && cart.length > 0) {
			e.preventDefault();
			if (canCompleteOrder) {
				void completeOrder();
			} else {
				focusPayZone();
			}
			return;
		}

		// Cross-platform Alt+<key> shortcuts matched by physical e.code (works on macOS, Windows, Linux!)
		if (e.altKey && !e.ctrlKey && !e.metaKey) {
			if (e.code === 'KeyD') {
				e.preventDefault();
				drawerModalOpen = !drawerModalOpen;
				return;
			}
			if (e.code === 'KeyP' && !anyModalOpen && priceOverrideAvailable) {
				const active = getActiveCartLine();
				if (active) {
					e.preventDefault();
					activeZone = 'cart';
					bargainLineKey = bargainLineKey === active.lineKey ? null : active.lineKey;
				}
				return;
			}
			if (e.code === 'KeyU' && !anyModalOpen) {
				const active = getActiveCartLine();
				if (active && active.units && active.units.length > 0) {
					e.preventDefault();
					cycleSelectedLineUnit(e.shiftKey ? -1 : 1);
				}
				return;
			}
			if (e.code === 'KeyC' && !anyModalOpen) {
				e.preventDefault();
				focusCartZone();
				return;
			}
			if (e.code === 'KeyT' && !anyModalOpen) {
				e.preventDefault();
				focusPayZone();
				return;
			}
			if (e.code === 'KeyK' && !anyModalOpen) {
				e.preventDefault();
				focusCustomerInline();
				return;
			}
			if (e.code === 'KeyX' && !anyModalOpen && selectedCustomer) {
				e.preventDefault();
				detachCustomer();
				focusOmnibox();
				return;
			}
			if (e.code === 'KeyO' && !anyModalOpen) {
				e.preventDefault();
				toggleInlineDiscount();
				return;
			}
			if (e.code === 'KeyS' && !anyModalOpen) {
				e.preventDefault();
				focusOmnibox(true);
				return;
			}
			// Alt+1 .. Alt+7: instant payment method selector from anywhere!
			const digitMatch = /^Digit([1-7])$/.exec(e.code);
			if (digitMatch && !anyModalOpen) {
				const method = quickMethods[Number(digitMatch[1]) - 1];
				if (method) {
					e.preventDefault();
					setPayment(method.id);
					if (cart.length > 0) focusPayZone();
				}
				return;
			}
			// Alt+ArrowUp / Alt+ArrowDown: navigate active cart lines even while typing in Omnibox!
			if (e.key === 'ArrowDown' && !anyModalOpen) {
				e.preventDefault();
				moveCartSelection(1);
				return;
			}
			if (e.key === 'ArrowUp' && !anyModalOpen) {
				e.preventDefault();
				moveCartSelection(-1);
				return;
			}
		}

		// Quick '/' to jump to Scan and '?' for Shortcuts when not typing
		if (!isTyping && !anyModalOpen && !e.altKey && !e.ctrlKey && !e.metaKey) {
			if (e.key === '/') {
				e.preventDefault();
				focusOmnibox(true);
				return;
			}
			if (e.key === '?') {
				e.preventDefault();
				shortcutsOpen = !shortcutsOpen;
				return;
			}
		}

		switch (e.key) {
			case 'F1':
				e.preventDefault();
				shortcutsOpen = !shortcutsOpen;
				break;
			case 'F2':
				e.preventDefault();
				heldOpen = false;
				shortcutsOpen = false;
				drawerModalOpen = false;
				customerDropdownOpen = false;
				focusOmnibox(true);
				break;
			case 'F3':
				e.preventDefault();
				if (e.shiftKey && selectedCustomer) {
					detachCustomer();
					focusOmnibox();
				} else {
					focusCustomerInline();
				}
				break;
			case 'F4':
				e.preventDefault();
				toggleInlineDiscount();
				break;
			case 'F6':
				e.preventDefault();
				if (!anyModalOpen) holdCurrentCart();
				break;
			case 'F7':
				e.preventDefault();
				heldOpen = !heldOpen;
				break;
			case 'F8':
				e.preventDefault();
				if (!anyModalOpen) focusCartZone();
				break;
			case 'F9':
				e.preventDefault();
				if (!anyModalOpen && cart.length > 0) clearCart();
				break;
			case 'F10':
				e.preventDefault();
				if (!anyModalOpen) focusTenderOrComplete();
				break;
			case 'F12':
				e.preventDefault();
				if (!anyModalOpen && cart.length > 0) void quickExactCashCheckout();
				break;
			case '+':
			case '=':
				if (!isTyping && !anyModalOpen && cart.length > 0 && activeZone !== 'cart') {
					e.preventDefault();
					adjustSelectedLineQty(1);
				}
				break;
			case '-':
				if (!isTyping && !anyModalOpen && cart.length > 0 && activeZone !== 'cart') {
					e.preventDefault();
					adjustSelectedLineQty(-1);
				}
				break;
			case 'Delete':
			case 'Backspace':
				if (!isTyping && !anyModalOpen && cart.length > 0 && activeZone !== 'cart') {
					const active = getActiveCartLine();
					if (active) {
						e.preventDefault();
						removeFromCart(active.lineKey);
					}
				}
				break;
			case 'Escape':
				if (!anyModalOpen && el !== omniboxRef && activeZone !== 'cart') {
					e.preventDefault();
					inlineNewCustomerOpen = false;
					customerDropdownOpen = false;
					focusOmnibox();
				}
				break;
		}
	}

	const quickMethods = [
		{
			id: 'CASH',
			label: 'Cash',
			icon: Banknote,
			iconClass: 'text-emerald-600',
			activeClass: 'border-emerald-500/50 bg-emerald-500/12 text-emerald-700 shadow-2xs',
			offlineSafe: true
		},
		{
			id: 'CARD',
			label: 'Card',
			icon: CreditCard,
			iconClass: 'text-indigo-600',
			activeClass: 'border-indigo-500/50 bg-indigo-500/12 text-indigo-700 shadow-2xs',
			offlineSafe: false
		},
		{
			id: 'BKASH',
			label: 'bKash',
			icon: QrCode,
			iconClass: 'text-pink-600',
			activeClass: 'border-pink-500/50 bg-pink-500/12 text-pink-700 shadow-2xs',
			offlineSafe: false
		},
		{
			id: 'BANK',
			label: 'Bank',
			icon: Landmark,
			iconClass: 'text-sky-600',
			activeClass: 'border-sky-500/50 bg-sky-500/12 text-sky-700 shadow-2xs',
			offlineSafe: false
		},
		{
			id: 'CREDIT',
			label: 'Credit',
			icon: Receipt,
			iconClass: 'text-amber-600',
			activeClass: 'border-amber-500/50 bg-amber-500/12 text-amber-700 shadow-2xs',
			offlineSafe: false
		},
		{
			id: 'ADVANCE',
			label: 'Advance',
			icon: Wallet,
			iconClass: 'text-violet-600',
			activeClass: 'border-violet-500/50 bg-violet-500/12 text-violet-700 shadow-2xs',
			offlineSafe: false
		},
		{
			id: 'SPLIT',
			label: 'Split',
			icon: Split,
			iconClass: 'text-teal-600',
			activeClass: 'border-teal-500/50 bg-teal-500/12 text-teal-700 shadow-2xs',
			offlineSafe: false
		}
	] as const;

	const customerDisplayName = $derived(
		selectedCustomer
			? [selectedCustomer.FirstName, selectedCustomer.LastName].filter(Boolean).join(' ') ||
					selectedCustomer.Username
			: 'Walk-in'
	);
</script>

<svelte:window onkeydown={handlePosKeydown} />

<div class="@container/pos flex w-full flex-col gap-2.5">
	<!-- ── 1. Compact Register Toolbar ── -->
	<header class="panel flex flex-wrap items-center justify-between gap-2 px-3 py-1.5">
		<div class="flex flex-wrap items-center gap-2">
			<h1 class="text-sm font-bold tracking-tight text-foreground">POS Register</h1>
			<span class="hidden h-4 w-px bg-border/80 sm:inline-block" aria-hidden="true"></span>

			<!-- Terminal & Local Catalog Cache Pill (Opens Offline Sync & Conflict Manager) -->
			<button
				type="button"
				onclick={() =>
					openOfflineDrawer(
						offlineConflicts > 0 ? 'conflicts' : offlinePending > 0 ? 'pending' : 'cache'
					)}
				class="inline-flex h-7 items-center gap-1.5 rounded-lg px-2 text-xs font-medium transition {offlineConflicts >
				0
					? 'bg-destructive/12 text-destructive hover:bg-destructive/18'
					: servingFromCache || !isOnline || offlinePending > 0
						? 'bg-warning/12 text-warning hover:bg-warning/18'
						: 'text-muted-foreground hover:bg-muted/70 hover:text-foreground'}"
				title={cacheMeta.lastSyncedAt
					? `Open Offline Sync & Conflict Manager · Last catalog sync ${new Date(cacheMeta.lastSyncedAt).toLocaleTimeString()}`
					: 'Open Offline Sync & Conflict Manager'}
			>
				{#if !isOnline || servingFromCache}
					<WifiOff class="h-3.5 w-3.5 shrink-0" />
				{:else}
					<Database class="h-3.5 w-3.5 shrink-0 text-primary" />
				{/if}
				<span class="font-mono font-semibold text-foreground">{cacheMeta.terminalId}</span>
				<span class="text-muted-foreground/60">·</span>
				<span>{cacheMeta.productCount} cached</span>
				{#if offlineConflicts > 0}
					<span class="rounded bg-destructive px-1.5 py-0.5 font-mono text-[10px] font-bold text-destructive-foreground">
						{offlineConflicts} conflict{offlineConflicts === 1 ? '' : 's'}
					</span>
				{:else if offlinePending > 0}
					<span class="rounded bg-warning/20 px-1.5 py-0.5 font-mono text-[10px] font-bold text-warning">
						{offlinePending} queued
					</span>
				{/if}
			</button>

			<span class="hidden h-4 w-px bg-border/80 sm:inline-block" aria-hidden="true"></span>

			<!-- Compact Cash Drawer Trigger (Alt+D) -->
			<button
				type="button"
				onclick={() => (drawerModalOpen = true)}
				class="inline-flex h-7 items-center gap-1.5 rounded-lg px-2 text-xs font-medium text-foreground transition hover:bg-muted/70"
			>
				<span
					class="h-2 w-2 rounded-full {drawerOpenState
						? 'bg-emerald-500'
						: drawerOpenState === false
							? 'bg-amber-500'
							: 'bg-muted-foreground/40'}"
					aria-hidden="true"
				></span>
				<span class="num-mono">
					{drawerOpenState ? `Drawer ${money(drawerExpectedCash)}` : 'Drawer'}
				</span>
				<kbd class="hidden rounded bg-muted px-1 font-mono text-[10px] text-muted-foreground sm:inline">
					Alt+D
				</kbd>
			</button>
		</div>

		<!-- Secondary Utility Triggers (Held, Sound, Shortcuts — Customer & Discount are inline in the Cart!) -->
		<div class="flex flex-wrap items-center gap-1">
			<TodaySalesProfit compact />
			<span class="mx-0.5 h-4 w-px bg-border/80" aria-hidden="true"></span>
			<button
				type="button"
				onclick={() => (heldOpen = true)}
				class="inline-flex h-7 items-center gap-1.5 rounded-lg px-2 text-xs font-medium transition {heldCarts.length > 0
					? 'bg-amber-500/15 text-amber-700'
					: 'text-foreground hover:bg-muted/70'}"
			>
				<Clock class="h-3.5 w-3.5 {heldCarts.length > 0 ? 'text-amber-600' : 'text-muted-foreground'}" />
				<span>Held ({heldCarts.length})</span>
				<kbd class="rounded bg-muted px-1 font-mono text-[10px] text-muted-foreground">F7</kbd>
			</button>

			<span class="mx-0.5 h-4 w-px bg-border/80" aria-hidden="true"></span>

			<button
				type="button"
				onclick={toggleMute}
				aria-label={soundMuted ? 'Unmute scan audio' : 'Mute scan audio'}
				title={soundMuted ? 'Sound muted' : 'Scan audio enabled'}
				class="inline-flex h-7 w-7 items-center justify-center rounded-lg text-muted-foreground transition hover:bg-muted/70 hover:text-foreground"
			>
				{#if soundMuted}
					<VolumeX class="h-3.5 w-3.5" />
				{:else}
					<Volume2 class="h-3.5 w-3.5" />
				{/if}
			</button>

			<button
				type="button"
				onclick={() => (shortcutsOpen = true)}
				class="inline-flex h-7 items-center gap-1.5 rounded-lg px-2 text-xs font-medium text-muted-foreground transition hover:bg-muted/70 hover:text-foreground"
			>
				<Keyboard class="h-3.5 w-3.5" />
				<span class="hidden sm:inline">Keys</span>
				<kbd class="rounded bg-muted px-1 font-mono text-[10px]">F1</kbd>
			</button>
		</div>
	</header>

	<!-- ── 2. Enterprise Split Workspace (Cart-Dominant 42% Catalog / 58% Cart & Inline Checkout) ── -->
	<div class="grid grid-cols-1 items-start gap-2.5 @[720px]/pos:grid-cols-[minmax(250px,0.82fr)_minmax(390px,1.18fr)] @[720px]/pos:items-stretch @[1120px]/pos:grid-cols-[minmax(380px,0.9fr)_minmax(480px,1.1fr)]">
		<!-- LEFT PANE: Unified Omnibox + Compact Catalog Grid -->
		<section
			class="panel flex min-h-0 flex-col overflow-hidden @[720px]/pos:h-[calc(100dvh-11.75rem)] @[720px]/pos:min-h-[460px]"
			aria-label="Product catalog and scanner"
		>
			<!-- Unified Scan / Search / Qty-Multiplier Omnibox -->
			<div class="border-b border-border/70 bg-muted/20 p-2">
				<div
					class="flex items-center gap-1.5 rounded-lg border bg-card px-2.5 py-1.5 shadow-2xs transition focus-within:border-primary focus-within:ring-2 focus-within:ring-primary/20 {omniboxError
						? 'border-destructive/60'
						: 'border-border/80'}"
				>
					<ScanBarcode class="h-4 w-4 shrink-0 text-primary" aria-hidden="true" />
					<label for="pos-omnibox" class="sr-only">Scan barcode, SKU, or type product name</label>
					<input
						id="pos-omnibox"
						bind:this={omniboxRef}
						bind:value={omniboxInput}
						onfocus={() => (activeZone = 'scan')}
						oninput={handleOmniboxInput}
						onkeydown={handleOmniboxKeydown}
						autocomplete="off"
						placeholder="Scan barcode, search SKU/name, or 5*SKU… (Tab → Cart, Enter → Pay)"
						class="min-w-0 flex-1 bg-transparent text-xs text-foreground outline-none placeholder:text-muted-foreground"
					/>
					{#if parsedOmnibox.qty !== 1}
						<span class="rounded bg-primary/12 px-1.5 py-0.5 font-mono text-[11px] font-bold text-primary">
							×{parsedOmnibox.qty}
						</span>
					{/if}
					{#if omniboxInput}
						<button
							type="button"
							onclick={() => {
								omniboxInput = '';
								omniboxError = null;
								focusOmnibox();
							}}
							aria-label="Clear search"
							class="inline-flex h-5 w-5 items-center justify-center rounded text-muted-foreground hover:bg-muted hover:text-foreground"
						>
							<X class="h-3 w-3" />
						</button>
					{/if}
					<kbd class="hidden rounded border border-border bg-muted px-1 py-0.5 font-mono text-[9px] font-semibold text-muted-foreground sm:inline">
						F2
					</kbd>
					<button
						type="button"
						onclick={() => (scannerOpen = true)}
						aria-label="Open camera barcode scanner"
						title="Camera Scan"
						class="inline-flex h-6 w-6 items-center justify-center rounded-md border border-border/80 bg-muted/40 text-foreground transition hover:border-primary/40 hover:bg-muted"
					>
						<Camera class="h-3.5 w-3.5" />
					</button>
					<button
						type="button"
						onclick={() => void fetchProducts(parsedOmnibox.query)}
						aria-label="Refresh product catalog"
						title="Refresh catalog"
						class="inline-flex h-6 w-6 items-center justify-center rounded-md border border-border/80 bg-muted/40 text-muted-foreground transition hover:border-primary/40 hover:text-foreground"
					>
						<RefreshCw class="h-3 w-3 {isCatalogLoading ? 'animate-spin' : ''}" />
					</button>
				</div>

				{#if omniboxError}
					<p class="mt-1.5 flex items-center justify-between rounded-md bg-destructive/10 px-2.5 py-1 text-[11px] font-medium text-destructive" role="alert">
						<span>{omniboxError}</span>
						<button
							type="button"
							onclick={() => (omniboxError = null)}
							class="ml-2 text-[10px] underline"
						>
							Esc
						</button>
					</p>
				{/if}
			</div>

			<!-- High-Density Keyboard-Selectable Product Grid -->
			<ProductGrid
				products={visibleProducts}
				highlightedIndex={highlightedProductIdx}
				bind:fetchStatus
				bind:fetchLimit
				{getProductPrice}
				{getAvailableStock}
				onAddToCart={(product) => {
					void addToCart(product, null, parsedOmnibox.qty).then((ok) => {
						if (ok) {
							playScanBeep();
							if (parsedOmnibox.qty !== 1) omniboxInput = '';
							focusOmnibox();
						}
					});
				}}
				onHighlight={(idx) => (highlightedProductIdx = idx)}
				onFilterChange={() => void fetchProducts(parsedOmnibox.query)}
			/>
		</section>

		<!-- RIGHT PANE: Server Customer Typeahead + Spacious High-Density Cart + 100% Inline Checkout Dock -->
		<section
			class="panel @container/cart flex min-h-0 flex-col overflow-hidden @[720px]/pos:h-[calc(100dvh-11.75rem)] @[720px]/pos:min-h-[460px]"
			aria-label="Active cart and checkout"
		>
			<!-- Inline Server-Search Customer Bar (F3 focuses directly; live dropdown of matching customers!) -->
			<div class="relative border-b border-border/70 bg-muted/20 px-3 py-1.5">
				{#if selectedCustomer}
					<div class="flex flex-wrap items-center justify-between gap-1.5 rounded-lg border border-emerald-500/30 bg-emerald-500/8 px-2.5 py-1 text-xs">
						<div class="flex min-w-0 items-center gap-1.5">
							<User class="h-3.5 w-3.5 shrink-0 text-emerald-600" />
							<span class="truncate font-semibold text-foreground">{customerDisplayName}</span>
							{#if selectedCustomer.loyalty?.Points != null}
								<span class="num-mono shrink-0 rounded bg-emerald-500/15 px-1.5 py-0 text-[10px] font-semibold text-emerald-700">
									{selectedCustomer.loyalty.Points} pts
								</span>
							{/if}
							{#if customerAdvance > 0}
								<span class="num-mono shrink-0 rounded bg-violet-500/15 px-1.5 py-0 text-[10px] font-semibold text-violet-700">
									Adv {money(customerAdvance)}
								</span>
							{/if}
						</div>

						<div class="flex items-center gap-1.5">
							{#if isOnline && selectedCustomer.loyalty?.Points && selectedCustomer.loyalty.Points > 0}
								<label class="inline-flex items-center gap-1 text-[10px] font-medium text-muted-foreground">
									<span>Redeem</span>
									<input
										bind:this={redeemPointsRef}
										type="number"
										min="0"
										max={selectedCustomer.loyalty.Points}
										bind:value={pointsToRedeem}
										onkeydown={(e) => {
											if (e.key === 'Enter' || e.key === 'Escape') {
												e.preventDefault();
												focusOmnibox();
											}
										}}
										aria-label="Loyalty points to redeem"
										class="glass-input num-mono h-5.5 w-16 rounded px-1.5 text-right text-[11px] font-semibold text-foreground"
									/>
								</label>
							{/if}
							<button
								type="button"
								onclick={() => {
									selectedCustomer = null;
									customerAdvance = 0;
									pointsToRedeem = 0;
									customerSearchTerm = '';
									quotedPrices = {};
									focusOmnibox();
								}}
								aria-label="Detach customer"
								class="inline-flex h-5 w-5 shrink-0 items-center justify-center rounded text-muted-foreground hover:bg-destructive/10 hover:text-destructive"
							>
								<X class="h-3.5 w-3.5" />
							</button>
						</div>
					</div>
				{:else if inlineNewCustomerOpen}
					<form
						onsubmit={(e) => {
							e.preventDefault();
							void saveNewCustomer(newCustomerForm);
						}}
						class="space-y-1.5"
					>
						<div class="grid grid-cols-2 gap-1.5">
							<input
								bind:this={newCustomerNameRef}
								type="text"
								required
								bind:value={newCustomerForm.name}
								onkeydown={(e) => {
									if (e.key === 'Escape') {
										e.preventDefault();
										inlineNewCustomerOpen = false;
										focusCustomerInline();
									}
								}}
								placeholder="Customer name *"
								aria-label="New customer name"
								class="glass-input h-7 rounded-md px-2 text-xs"
							/>
							<input
								type="text"
								bind:value={newCustomerForm.phone}
								placeholder="Phone number"
								aria-label="New customer phone"
								class="glass-input h-7 rounded-md px-2 text-xs"
							/>
						</div>
						<div class="flex items-center gap-1.5">
							<input
								type="email"
								bind:value={newCustomerForm.email}
								placeholder="Email (optional)"
								aria-label="New customer email"
								class="glass-input h-7 flex-1 rounded-md px-2 text-xs"
							/>
							<button
								type="button"
								onclick={() => (inlineNewCustomerOpen = false)}
								class="h-7 rounded-md px-2 text-xs font-medium text-muted-foreground hover:bg-muted"
							>
								Cancel
							</button>
							<button type="submit" class="btn-soothe h-7 px-2.5 text-xs font-semibold">
								Save
							</button>
						</div>
					</form>
				{:else}
					<div class="flex items-center gap-1.5">
						<div class="flex flex-1 items-center gap-1.5 rounded-lg border border-border/75 bg-card px-2 py-1 transition focus-within:border-primary focus-within:ring-2 focus-within:ring-primary/15">
							<User class="h-3.5 w-3.5 shrink-0 text-muted-foreground" />
							<input
								bind:this={customerInputRef}
								bind:value={customerSearchTerm}
								onfocus={handleCustomerFocus}
								oninput={handleCustomerInput}
								onblur={() => {
									setTimeout(() => {
										customerDropdownOpen = false;
									}, 160);
								}}
								onkeydown={(e) => {
									if (e.key === 'ArrowDown') {
										e.preventDefault();
										customerDropdownOpen = true;
										if (customerResults.length > 0) {
											customerHighlightIdx = (customerHighlightIdx + 1) % customerResults.length;
										}
									} else if (e.key === 'ArrowUp') {
										e.preventDefault();
										customerDropdownOpen = true;
										if (customerResults.length > 0) {
											customerHighlightIdx =
												(customerHighlightIdx - 1 + customerResults.length) %
												customerResults.length;
										}
									} else if (e.key === 'Enter') {
										e.preventDefault();
										void handleCustomerSearch();
									} else if (e.key === 'Escape') {
										e.preventDefault();
										customerDropdownOpen = false;
										customerSearchTerm = '';
										focusOmnibox();
									}
								}}
								autocomplete="off"
								placeholder="Walk-in · search customer (server)…"
								aria-label="Search and attach customer from server"
								aria-expanded={customerDropdownOpen}
								aria-controls="pos-customer-results"
								class="min-w-0 flex-1 bg-transparent text-xs text-foreground outline-none placeholder:text-muted-foreground"
							/>
							{#if customerSearching}
								<Loader2 class="h-3 w-3 shrink-0 animate-spin text-primary" />
							{/if}
							<kbd class="rounded bg-muted px-1 font-mono text-[9px] text-muted-foreground">F3</kbd>
						</div>
						<button
							type="button"
							disabled={!isOnline}
							onclick={() => openInlineNewCustomer()}
							title="Add new customer inline"
							aria-label="Add new customer"
							class="inline-flex h-7 items-center gap-1 rounded-lg border border-border/75 bg-card px-2 text-[11px] font-semibold text-foreground transition hover:border-primary/40 hover:bg-muted disabled:opacity-40"
						>
							<UserPlus class="h-3 w-3 text-primary" />
							<span class="hidden sm:inline">New</span>
						</button>
					</div>

					<!-- Server-Backed Customer Match Dropdown -->
					{#if customerDropdownOpen}
						<div
							id="pos-customer-results"
							role="listbox"
							aria-label="Matching customers"
							class="glass-float absolute right-3 left-3 z-40 mt-1 max-h-56 overflow-y-auto rounded-xl border border-border/85 p-1 shadow-xl"
						>
							{#if customerSearching && customerResults.length === 0}
								<div class="px-3 py-2.5 text-center text-xs text-muted-foreground">
									Searching customers…
								</div>
							{:else if customerResults.length === 0}
								<div class="flex items-center justify-between px-3 py-2 text-xs text-muted-foreground">
									<span>No matching customer found.</span>
									{#if isOnline}
										<button
											type="button"
											onmousedown={(e) => {
												e.preventDefault();
												openInlineNewCustomer(customerSearchTerm.trim());
											}}
											class="font-semibold text-primary hover:underline"
										>
											+ Create new
										</button>
									{/if}
								</div>
							{:else}
								{#each customerResults as cust, idx (cust.ID)}
									{@const fullName =
										[cust.FirstName, cust.LastName].filter(Boolean).join(' ') || cust.Username}
									<button
										type="button"
										role="option"
										aria-selected={idx === customerHighlightIdx}
										onmousedown={(e) => {
											e.preventDefault();
											attachCustomer(cust);
										}}
										onmouseenter={() => (customerHighlightIdx = idx)}
										class="flex w-full items-center justify-between gap-2 rounded-lg px-2.5 py-1.5 text-left text-xs transition {idx ===
										customerHighlightIdx
											? 'bg-primary/10 text-foreground'
											: 'text-foreground hover:bg-muted/60'}"
									>
										<div class="min-w-0">
											<p class="truncate font-semibold text-foreground">{fullName}</p>
											<p class="truncate text-[10px] text-muted-foreground">
												{cust.PhoneNumber || cust.Email || cust.Username}
											</p>
										</div>
										{#if cust.loyalty?.Points != null}
											<span class="num-mono shrink-0 rounded bg-emerald-500/12 px-1.5 py-0.5 text-[10px] font-semibold text-emerald-700">
												{cust.loyalty.Points} pt
											</span>
										{/if}
									</button>
								{/each}
							{/if}
						</div>
					{/if}
				{/if}
			</div>

			{#if !selectedCustomer && cartHasWarranty}
				<div class="flex flex-wrap items-center gap-1.5 border-b border-emerald-500/20 bg-emerald-500/[0.05] px-3 py-1.5 text-xs">
					<span class="font-medium text-emerald-700 dark:text-emerald-300">Warranty holder:</span>
					<input
						type="text"
						bind:value={warrantyCustomerName}
						placeholder="Buyer name (optional)"
						aria-label="Walk-in warranty buyer name"
						class="glass-input h-6.5 min-w-[120px] flex-1 rounded-md px-2 text-[11px]"
					/>
					<input
						type="tel"
						bind:value={warrantyCustomerPhone}
						placeholder="Phone for lookup (optional)"
						aria-label="Walk-in warranty buyer phone"
						class="glass-input num-mono h-6.5 min-w-[130px] flex-1 rounded-md px-2 text-[11px]"
					/>
				</div>
			{/if}

			<Cart
				{cart}
				{quotedPrices}
				{isQuoting}
				{selectedLineKey}
				bind:editingKey={bargainLineKey}
				bind:cartRegionEl={cartRegionRef}
				isFocusedZone={activeZone === 'cart'}
				onZoneFocus={() => (activeZone = 'cart')}
				onFocusScan={() => focusOmnibox()}
				onFocusPay={focusPayZone}
				onCycleUnit={cycleSelectedLineUnit}
				onMoveSelection={moveCartSelection}
				{getProductPrice}
				{getLinePrice}
				{getLineBasePrice}
				{priceOverrideAvailable}
				{priceOverrideRequireReason}
				{priceOverrideMaxDiscountPct}
				{priceOverrideMinMarginPct}
				{priceOverrideAllowBelowCost}
				{canOverrideBelowCost}
				{canSaveCustomerPrice}
				hasSelectedCustomer={!!selectedCustomer}
				onSelectLine={(key) => (selectedLineKey = key)}
				onRemove={removeFromCart}
				onUpdateQuantity={updateQuantity}
				onUpdateUnit={updateUnit}
				onAddAnotherUnit={addAnotherUnit}
				onUpdatePriceOverride={updatePriceOverride}
				{batchInfo}
				onUpdateBatch={updateLineBatch}
				onUpdateSerials={updateLineSerials}
				onGenerateApprovalCode={handleGenerateApprovalCode}
				onHold={holdCurrentCart}
				onClear={clearCart}
			/>

			<!-- Pinned Compact Totals & 100% Inline Payment Dock (ZERO Popups!) -->
			<div
				class="border-t border-border/80 bg-muted/20 p-2.5 transition-shadow {activeZone === 'pay'
					? 'ring-2 ring-inset ring-emerald-500/40'
					: ''}"
				onfocusin={() => (activeZone = 'pay')}
			>
				<!-- Compact Totals + Inline Discount -->
				<div class="space-y-1 text-[11px]">
					<div class="flex items-center justify-between gap-2 text-muted-foreground">
						<div class="flex items-center gap-2">
							<span>Subtotal <strong class="num-mono text-foreground">{money(subtotal)}</strong></span>
							{#if tax > 0}
								<span>· Tax <strong class="num-mono text-foreground">{money(tax)}</strong></span>
							{/if}
							{#if loyaltyDiscount > 0}
								<span class="text-emerald-600">· Pts −{money(loyaltyDiscount)}</span>
							{/if}
						</div>
						{#if discountAvailable && !inlineDiscountOpen && manualDiscountAmount === 0}
							<button
								type="button"
								onclick={toggleInlineDiscount}
								class="inline-flex items-center gap-0.5 font-medium text-primary hover:underline"
							>
								<Percent class="h-3 w-3" />
								Discount
								<kbd class="ml-0.5 rounded bg-muted px-1 font-mono text-[9px] text-muted-foreground">F4</kbd>
							</button>
						{/if}
					</div>

					<!-- Inline Zero-Popup Discount Row (F4 toggles/focuses directly!) -->
					{#if discountAvailable && (inlineDiscountOpen || manualDiscountAmount > 0)}
						<div class="rounded-lg border border-border/75 bg-card/90 p-1.5 space-y-1">
							<div class="flex flex-wrap items-center gap-1">
								<div class="inline-flex shrink-0 rounded border border-border/80 bg-muted/40 p-0.5 text-[10px] font-semibold">
									<button
										type="button"
										onclick={() => (discountType = 'percent')}
										class="rounded px-1.5 py-0 transition {discountType === 'percent'
											? 'bg-card text-foreground shadow-2xs'
											: 'text-muted-foreground'}"
									>
										%
									</button>
									<button
										type="button"
										onclick={() => (discountType = 'fixed')}
										class="rounded px-1.5 py-0 transition {discountType === 'fixed'
											? 'bg-card text-foreground shadow-2xs'
											: 'text-muted-foreground'}"
									>
										Fixed
									</button>
								</div>
								<input
									bind:this={discountInputRef}
									type="number"
									min="0"
									step="any"
									bind:value={discountValue}
									onkeydown={(e) => {
										if (e.key === '%') {
											e.preventDefault();
											discountType = discountType === 'percent' ? 'fixed' : 'percent';
										} else if (e.key === 'Enter') {
											e.preventDefault();
											if (discountRequireReason && discountValue > 0 && !discountReason.trim()) {
												discountReasonRef?.focus();
											} else {
												focusOmnibox();
											}
										} else if (e.key === 'Escape') {
											e.preventDefault();
											if (!(discountValue > 0)) {
												inlineDiscountOpen = false;
											}
											focusOmnibox();
										}
									}}
									placeholder={discountType === 'percent' ? `Max ${discountMaxPercent}%` : 'Amt'}
									aria-label="Manual order discount value"
									class="glass-input num-mono h-6.5 w-16 rounded px-1.5 text-xs font-semibold"
								/>
								<input
									bind:this={discountReasonRef}
									type="text"
									bind:value={discountReason}
									onkeydown={(e) => {
										if (e.key === 'Enter' || e.key === 'Escape') {
											e.preventDefault();
											focusOmnibox();
										}
									}}
									placeholder={discountRequireReason ? 'Reason *' : 'Reason'}
									aria-label="Manual discount reason"
									class="glass-input h-6.5 min-w-[90px] flex-1 rounded px-2 text-xs"
								/>
								{#if manualDiscountAmount > 0}
									<span class="num-mono shrink-0 text-[11px] font-semibold text-emerald-600">
										−{money(manualDiscountAmount)}
									</span>
								{/if}
								<button
									type="button"
									onclick={() => {
										discountValue = 0;
										discountReason = '';
										inlineDiscountOpen = false;
										focusOmnibox();
									}}
									aria-label="Clear discount"
									class="inline-flex h-5.5 w-5.5 shrink-0 items-center justify-center rounded text-muted-foreground hover:bg-destructive/10 hover:text-destructive"
								>
									<X class="h-3 w-3" />
								</button>
							</div>
							{#if discountInvalid}
								<p class="text-[10px] font-medium text-destructive">
									{discountValueInvalid
										? discountType === 'percent'
											? `Exceeds max ${discountMaxPercent}%`
											: `Exceeds max ${formatCurrency(effectiveMaxFixedAmount)}`
										: 'Enter a discount reason'}
								</p>
							{/if}
						</div>
					{/if}

					<!-- Grand Total Line -->
					<div class="flex items-baseline justify-between border-t border-border/65 pt-1.5">
						<div class="flex items-center gap-1.5">
							<span class="text-xs font-bold text-foreground">Total Due</span>
							{#if selectedCustomer && potentialPoints > 0}
								<span class="text-[10px] font-semibold text-emerald-600">
									+{potentialPoints} pt
								</span>
							{/if}
						</div>
						<span class="num-mono text-lg font-extrabold tracking-tight text-foreground">
							{money(total)}
						</span>
					</div>
				</div>

				<!-- Semantic-Colored Payment Method Selector (100% Inline — Alt+1..7 or ←→!) -->
				<div class="mt-2 flex flex-wrap gap-1" role="radiogroup" aria-label="Payment method">
					{#each quickMethods as m, mIdx (m.id)}
						{@const Icon = m.icon}
						{@const disabled = !isOnline && !m.offlineSafe}
						{@const active = paymentMethod === m.id}
						<button
							type="button"
							role="radio"
							aria-checked={active}
							{disabled}
							onclick={() => {
								setPayment(m.id);
								if (cart.length > 0) focusPayZone();
							}}
							onkeydown={(e) => {
								if (e.key === 'ArrowRight') {
									e.preventDefault();
									cyclePaymentMethod(1);
								} else if (e.key === 'ArrowLeft') {
									e.preventDefault();
									cyclePaymentMethod(-1);
								} else if (e.key === 'Enter' && cart.length > 0) {
									e.preventDefault();
									focusPayZone();
								} else if (e.key === 'Escape') {
									e.preventDefault();
									focusOmnibox();
								}
							}}
							title={disabled ? 'Requires online connection' : `${m.label} (Alt+${mIdx + 1})`}
							class="inline-flex h-7 items-center gap-1 rounded-md border px-2 text-[11px] font-semibold whitespace-nowrap transition {active
								? m.activeClass
								: 'border-border/75 bg-card/90 text-foreground/85 hover:border-border hover:bg-card'} disabled:cursor-not-allowed disabled:opacity-35"
						>
							<Icon class="h-3 w-3 shrink-0 {m.iconClass}" />
							<span>{m.label}</span>
							<kbd class="ml-0.5 font-mono text-[9px] opacity-55">{mIdx + 1}</kbd>
						</button>
					{/each}
				</div>

				<!-- Inline Method-Specific Controls (Cash Change Due / Split Legs / Credit Due Date / Advance — ZERO Popups!) -->
				{#if paymentMethod === 'CASH' && cart.length > 0}
					<div class="mt-2 flex flex-wrap items-center justify-between gap-1.5 rounded-lg border border-border/70 bg-card/90 px-2.5 py-1.5 text-[11px]">
						<div class="flex items-center gap-1.5">
							<label for="pos-inline-cash" class="font-medium text-muted-foreground">Cash</label>
							<input
								id="pos-inline-cash"
								bind:this={cashInputRef}
								type="number"
								min="0"
								step="0.01"
								bind:value={cashTendered}
								placeholder={total.toFixed(2)}
								onkeydown={(e) => {
									if (e.key === 'Enter' && canCompleteOrder && !isProcessing) {
										e.preventDefault();
										void completeOrder();
									} else if (e.key === 'Escape') {
										e.preventDefault();
										cashTendered = '';
										focusOmnibox();
									} else if (e.key === 'Tab' && e.shiftKey && cart.length > 0) {
										e.preventDefault();
										focusCartZone();
									} else if (
										String(cashTendered ?? '') === '' &&
										(e.key === 'ArrowRight' || e.key === 'ArrowLeft')
									) {
										e.preventDefault();
										cyclePaymentMethod(e.key === 'ArrowRight' ? 1 : -1);
									}
								}}
								class="glass-input num-mono h-6.5 w-24 rounded px-2 text-xs font-bold text-foreground"
							/>
							{#each cashQuickChips as amt, idx (amt)}
								<button
									type="button"
									onclick={() => (cashTendered = idx === 0 ? '' : amt.toFixed(2))}
									class="rounded border border-border/80 bg-muted/40 px-1.5 py-0.5 font-mono text-[10px] font-semibold text-foreground transition hover:border-emerald-500/40 hover:bg-emerald-500/10"
								>
									{idx === 0 ? 'Exact' : amt}
								</button>
							{/each}
						</div>
						<div class="num-mono font-bold {cashShortfall ? 'text-destructive' : 'text-emerald-600'}">
							{#if cashShortfall}
								Short {money(Math.abs(cashChangeDue))}
							{:else}
								Change {money(Math.max(0, cashChangeDue))}
							{/if}
						</div>
					</div>
				{:else if paymentMethod === 'CREDIT'}
					<div class="mt-2 flex flex-wrap items-center justify-between gap-2 rounded-lg border border-amber-500/30 bg-amber-500/8 px-2.5 py-1.5 text-[11px]">
						{#if !selectedCustomer}
							<span class="font-medium text-destructive">Attach a customer (F3) for Credit sales.</span>
						{:else}
							<span class="text-foreground">Due date:</span>
							<div class="w-36">
								<DateInput bind:value={dueDate} min={todayIso()} placeholder="Optional" />
							</div>
						{/if}
					</div>
				{:else if paymentMethod === 'ADVANCE'}
					<div class="mt-2 flex items-center justify-between rounded-lg border border-violet-500/30 bg-violet-500/8 px-2.5 py-1.5 text-[11px]">
						{#if !selectedCustomer}
							<span class="font-medium text-destructive">Attach a customer (F3) to use Advance.</span>
						{:else}
							<span class="text-muted-foreground">Available Advance</span>
							<span class="num-mono font-bold {total > customerAdvance + 0.001 ? 'text-destructive' : 'text-violet-700'}">
								{money(customerAdvance)}
							</span>
						{/if}
					</div>
				{:else if paymentMethod === 'SPLIT'}
					<SplitPaymentPanel
						legs={splitPayments}
						{total}
						hasCustomer={Boolean(selectedCustomer)}
						{customerAdvance}
						{dueDate}
						validation={splitValidation}
						canComplete={canCompleteOrder}
						{isProcessing}
						bind:firstAmountRef={splitFirstAmountRef}
						onChangeLegs={(next) => (splitPayments = next)}
						onChangeDueDate={(val) => (dueDate = val)}
						onAttachCustomer={focusCustomerInline}
						onSubmit={() => void completeOrder()}
						onEscape={() => focusOmnibox()}
					/>
				{/if}

				<!-- Primary Compact Checkout Actions -->
				<div class="mt-2 grid grid-cols-1 gap-1.5 @[300px]/cart:grid-cols-2">
					<button
						bind:this={completeBtnRef}
						type="button"
						disabled={!canCompleteOrder || isProcessing}
						onclick={() => void completeOrder()}
						onkeydown={(e) => {
							if (e.key === 'ArrowRight') {
								e.preventDefault();
								cyclePaymentMethod(1);
							} else if (e.key === 'ArrowLeft') {
								e.preventDefault();
								cyclePaymentMethod(-1);
							} else if (e.key === 'Escape') {
								e.preventDefault();
								focusOmnibox();
							}
						}}
						class="btn-soothe inline-flex h-9 items-center justify-center gap-1.5 px-3 text-xs font-semibold whitespace-nowrap disabled:opacity-45"
					>
						{#if isProcessing}
							<Loader2 class="h-3.5 w-3.5 animate-spin" />
							<span>Processing…</span>
						{:else}
							<span>Complete Sale</span>
							<kbd class="rounded bg-primary-foreground/20 px-1 py-0.5 font-mono text-[9px]">
								⌘/Ctrl+↵
							</kbd>
						{/if}
					</button>

					<button
						type="button"
						disabled={cart.length === 0 || isProcessing || discountInvalid || overrideInvalid}
						onclick={() => void quickExactCashCheckout()}
						class="inline-flex h-9 items-center justify-center gap-1.5 rounded-lg border border-emerald-600/35 bg-emerald-600 px-3 text-xs font-semibold whitespace-nowrap text-white shadow-xs transition hover:bg-emerald-700 disabled:opacity-40"
					>
						<Zap class="h-3.5 w-3.5" />
						<span>Exact Cash</span>
						<kbd class="rounded bg-white/20 px-1 py-0.5 font-mono text-[9px]">F12</kbd>
					</button>
				</div>
			</div>
		</section>
	</div>

	<!-- ── 3. Context-Aware Dynamic Keyboard Shortcut Strip ── -->
	<footer
		class="hidden flex-wrap items-center justify-between gap-2 rounded-lg border border-border/70 bg-card/85 px-3 py-1 text-[10px] text-muted-foreground md:flex"
	>
		<div class="flex flex-wrap items-center gap-x-2.5 gap-y-1">
			<span
				class="inline-flex items-center rounded px-1.5 py-0.5 font-mono text-[9px] font-bold tracking-wider uppercase {activeZone === 'scan'
					? 'bg-primary/12 text-primary'
					: activeZone === 'cart'
						? 'bg-indigo-500/15 text-indigo-700'
						: 'bg-emerald-500/15 text-emerald-700'}"
			>
				{activeZone === 'scan' ? 'Zone: Scan' : activeZone === 'cart' ? 'Zone: Cart' : 'Zone: Pay'}
			</span>

			{#if activeZone === 'scan'}
				<span><kbd class="shortcut-chip">↑↓</kbd> Pick</span>
				<span><kbd class="shortcut-chip">↵</kbd> {cart.length > 0 && !omniboxInput && !omniboxListTouched ? 'Pay' : 'Add'}</span>
				<button type="button" onclick={focusCartZone} class="hover:text-foreground">
					<kbd class="shortcut-chip">Tab</kbd> Cart
				</button>
				<button type="button" onclick={focusCustomerInline} class="hover:text-foreground">
					<kbd class="shortcut-chip">F3</kbd> Customer
				</button>
				{#if discountAvailable}
					<button type="button" onclick={toggleInlineDiscount} class="hover:text-foreground">
						<kbd class="shortcut-chip">F4</kbd> Discount
					</button>
				{/if}
				<span><kbd class="shortcut-chip">Alt+1-7</kbd> Pay Method</span>
			{:else if activeZone === 'cart'}
				<span><kbd class="shortcut-chip">↑↓</kbd> Line</span>
				<span><kbd class="shortcut-chip">+/-</kbd> Qty</span>
				<span><kbd class="shortcut-chip">Q / 0-9</kbd> Exact Qty</span>
				<span><kbd class="shortcut-chip">U</kbd> Unit</span>
				{#if priceOverrideAvailable}
					<span><kbd class="shortcut-chip">P</kbd> Bargain</span>
				{/if}
				<span><kbd class="shortcut-chip">Del</kbd> Remove</span>
				<button type="button" onclick={focusPayZone} class="font-medium text-emerald-700 hover:underline">
					<kbd class="shortcut-chip">↵</kbd> Pay
				</button>
				<button type="button" onclick={() => focusOmnibox()} class="hover:text-foreground">
					<kbd class="shortcut-chip">Esc</kbd> Scan
				</button>
			{:else}
				<span><kbd class="shortcut-chip">Alt+1-7</kbd> / <kbd class="shortcut-chip">←→</kbd> Method</span>
				<span><kbd class="shortcut-chip">↵</kbd> Complete Sale</span>
				<button type="button" onclick={() => void quickExactCashCheckout()} class="hover:text-foreground">
					<kbd class="shortcut-chip">F12</kbd> Exact Cash
				</button>
				<button type="button" onclick={focusCartZone} class="hover:text-foreground">
					<kbd class="shortcut-chip">Shift+Tab</kbd> Cart
				</button>
				<button type="button" onclick={() => focusOmnibox()} class="hover:text-foreground">
					<kbd class="shortcut-chip">Esc</kbd> Scan
				</button>
			{/if}
		</div>

		<div class="flex items-center gap-2.5">
			<button type="button" onclick={holdCurrentCart} class="hover:text-foreground">
				<kbd class="shortcut-chip">F6</kbd> Hold
			</button>
			<button type="button" onclick={() => (heldOpen = true)} class="hover:text-foreground">
				<kbd class="shortcut-chip">F7</kbd> Recall
			</button>
			<button type="button" onclick={() => (shortcutsOpen = true)} class="font-medium text-primary hover:underline">
				<kbd class="shortcut-chip">?</kbd> / <kbd class="shortcut-chip">F1</kbd> All Keys
			</button>
		</div>
	</footer>
</div>

<!-- ── Secondary Utility Dialogs Only (Held, Shortcuts, Drawer, Scanner, Receipt) ── -->

<!-- Held / Parked Carts Dialog (F7) -->
<HeldCartsDialog
	bind:open={heldOpen}
	{heldCarts}
	onRecall={recallHeldCart}
	onDelete={deleteHeldCart}
	onClose={() => focusOmnibox()}
/>

<!-- Keyboard Shortcuts Cheat Sheet (F1) -->
<ShortcutsDialog bind:open={shortcutsOpen} onClose={() => focusOmnibox()} />

<!-- Cash Drawer Dialog (Alt+D) -->
<dialog
	bind:this={drawerDialogEl}
	onclose={() => {
		drawerModalOpen = false;
		void refreshDrawerSummary();
		focusOmnibox();
	}}
	onclick={(e) => {
		if (e.target === drawerDialogEl) drawerModalOpen = false;
	}}
	aria-labelledby="pos-drawer-dialog-title"
	class="pos-utility-dialog pos-drawer-dialog w-[calc(100%-2rem)] max-w-[39rem] overflow-hidden rounded-2xl border border-border/80 bg-card/95 p-0 text-foreground shadow-2xl backdrop-blur-xl"
>
	<CashDrawerBar
		open={drawerModalOpen}
		onChange={() => void refreshDrawerSummary()}
		onClose={() => (drawerModalOpen = false)}
	/>
</dialog>

<CameraScanner
	bind:open={scannerOpen}
	onscan={(code: string) => {
		void resolveBarcodeCode(code, parsedOmnibox.qty);
	}}
/>

<ThermalReceiptModal bind:open={receiptOpen} order={receiptOrder} onClose={() => focusOmnibox()} />

<style>
	.shortcut-chip {
		display: inline-flex;
		align-items: center;
		border-radius: 0.3rem;
		border: 1px solid hsl(var(--border));
		background: hsl(var(--muted) / 0.8);
		padding: 0.05rem 0.35rem;
		font-family: var(--font-mono, ui-monospace, monospace);
		font-size: 0.65rem;
		font-weight: 600;
		color: hsl(var(--foreground));
	}

	.pos-utility-dialog {
		margin: auto;
	}
	.pos-utility-dialog:modal {
		overscroll-behavior: contain;
	}
	.pos-utility-dialog::backdrop {
		background: hsl(222 47% 11% / 0.42);
		backdrop-filter: blur(4px);
		overflow: hidden;
		overscroll-behavior: contain;
	}
	.pos-drawer-dialog[open] {
		animation: pos-drawer-in 180ms cubic-bezier(0.2, 0.8, 0.2, 1);
	}
	@keyframes pos-drawer-in {
		from {
			opacity: 0;
			transform: translateY(6px) scale(0.985);
		}
		to {
			opacity: 1;
			transform: translateY(0) scale(1);
		}
	}
	@media (prefers-reduced-motion: reduce) {
		.pos-drawer-dialog[open] {
			animation: none;
		}
	}
</style>
