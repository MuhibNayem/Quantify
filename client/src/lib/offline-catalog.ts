import { codeVariants } from '$lib/scanner/codes';
import { writable } from 'svelte/store';
import { browser } from '$app/environment';
import type { ProductUnit, Promotion, UserSummary } from '$lib/types';

export interface CachedPosProduct {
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
	stock: { currentQuantity: number };
	updatedAt?: number;
}

export interface CatalogCacheMeta {
	lastSyncedAt: number | null;
	productCount: number;
	terminalId: string;
}

const DB_NAME = 'quantify-pos-catalog';
const DB_VERSION = 1;
const STORE_PRODUCTS = 'products';
const STORE_UNITS = 'units';
const STORE_PROMOTIONS = 'promotions';
const STORE_CUSTOMERS = 'customers';
const STORE_META = 'meta';

const TERMINAL_STORAGE_KEY = 'quantify_pos_terminal_id';
const SEQ_STORAGE_KEY = 'quantify_pos_offline_seq';

export function getOrCreateTerminalId(): string {
	if (!browser) return 'POS-SERVER';
	try {
		const existing = window.localStorage.getItem(TERMINAL_STORAGE_KEY);
		if (existing && /^[A-Z0-9-]{4,32}$/.test(existing)) {
			return existing;
		}
		const bytes = new Uint8Array(2);
		crypto.getRandomValues(bytes);
		const suffix = Array.from(bytes)
			.map((b) => b.toString(16).padStart(2, '0'))
			.join('')
			.toUpperCase();
		const created = `POS-${suffix}`;
		window.localStorage.setItem(TERMINAL_STORAGE_KEY, created);
		return created;
	} catch {
		return 'POS-LOCAL';
	}
}

export function nextOfflineOrderRef(): { terminalId: string; orderRef: string } {
	const terminalId = getOrCreateTerminalId();
	const now = new Date();
	const ymd = `${now.getFullYear()}${String(now.getMonth() + 1).padStart(2, '0')}${String(
		now.getDate()
	).padStart(2, '0')}`;
	let seq = 1;
	if (browser) {
		try {
			const raw = window.localStorage.getItem(SEQ_STORAGE_KEY);
			if (raw) {
				const parsed = JSON.parse(raw) as { ymd?: string; seq?: number };
				if (parsed.ymd === ymd && typeof parsed.seq === 'number' && parsed.seq >= 0) {
					seq = parsed.seq + 1;
				}
			}
			window.localStorage.setItem(SEQ_STORAGE_KEY, JSON.stringify({ ymd, seq }));
		} catch {
			seq = Math.floor(Date.now() % 10000);
		}
	}
	const compactTerminal = terminalId.replace(/[^A-Z0-9]/g, '');
	return {
		terminalId,
		orderRef: `OFF-${compactTerminal}-${ymd}-${String(seq).padStart(4, '0')}`
	};
}

export const catalogCacheMeta = writable<CatalogCacheMeta>({
	lastSyncedAt: null,
	productCount: 0,
	terminalId: getOrCreateTerminalId()
});

function openCatalogDB(): Promise<IDBDatabase> {
	return new Promise((resolve, reject) => {
		if (!browser || typeof indexedDB === 'undefined') {
			reject(new Error('IndexedDB unavailable'));
			return;
		}
		const req = indexedDB.open(DB_NAME, DB_VERSION);
		req.onupgradeneeded = () => {
			const db = req.result;
			if (!db.objectStoreNames.contains(STORE_PRODUCTS)) {
				const store = db.createObjectStore(STORE_PRODUCTS, { keyPath: 'ID' });
				store.createIndex('sku', 'SKU', { unique: false });
				store.createIndex('barcode', 'BarcodeUPC', { unique: false });
			}
			if (!db.objectStoreNames.contains(STORE_UNITS)) {
				db.createObjectStore(STORE_UNITS, { keyPath: 'productId' });
			}
			if (!db.objectStoreNames.contains(STORE_PROMOTIONS)) {
				db.createObjectStore(STORE_PROMOTIONS, { keyPath: 'ID' });
			}
			if (!db.objectStoreNames.contains(STORE_CUSTOMERS)) {
				db.createObjectStore(STORE_CUSTOMERS, { keyPath: 'ID' });
			}
			if (!db.objectStoreNames.contains(STORE_META)) {
				db.createObjectStore(STORE_META, { keyPath: 'key' });
			}
		};
		req.onsuccess = () => resolve(req.result);
		req.onerror = () => reject(req.error);
	});
}

export async function refreshCatalogCacheMeta(): Promise<void> {
	if (!browser) return;
	try {
		const db = await openCatalogDB();
		const tx = db.transaction([STORE_PRODUCTS, STORE_META], 'readonly');
		const countReq = tx.objectStore(STORE_PRODUCTS).count();
		const metaReq = tx.objectStore(STORE_META).get('lastSyncedAt');
		const [productCount, syncedRow] = await Promise.all([
			new Promise<number>((res) => {
				countReq.onsuccess = () => res(countReq.result ?? 0);
				countReq.onerror = () => res(0);
			}),
			new Promise<{ value?: number } | undefined>((res) => {
				metaReq.onsuccess = () => res(metaReq.result as { value?: number } | undefined);
				metaReq.onerror = () => res(undefined);
			})
		]);
		catalogCacheMeta.set({
			lastSyncedAt: typeof syncedRow?.value === 'number' ? syncedRow.value : null,
			productCount,
			terminalId: getOrCreateTerminalId()
		});
	} catch {
		// Ignore IndexedDB errors in restricted contexts
	}
}

export async function cacheCatalogProducts(products: CachedPosProduct[]): Promise<void> {
	if (!browser || products.length === 0) return;
	try {
		const db = await openCatalogDB();
		const now = Date.now();
		await new Promise<void>((resolve, reject) => {
			const tx = db.transaction([STORE_PRODUCTS, STORE_META], 'readwrite');
			const store = tx.objectStore(STORE_PRODUCTS);
			for (const p of products) {
				store.put({
					...p,
					StockQuantity: p.stock?.currentQuantity ?? p.StockQuantity ?? 0,
					stock: { currentQuantity: p.stock?.currentQuantity ?? p.StockQuantity ?? 0 },
					updatedAt: now
				});
			}
			tx.objectStore(STORE_META).put({ key: 'lastSyncedAt', value: now });
			tx.oncomplete = () => resolve();
			tx.onerror = () => reject(tx.error);
		});
		await refreshCatalogCacheMeta();
	} catch {
		// Non-fatal
	}
}

export async function cacheCatalogPromotions(promotions: Promotion[]): Promise<void> {
	if (!browser) return;
	try {
		const db = await openCatalogDB();
		await new Promise<void>((resolve, reject) => {
			const tx = db.transaction(STORE_PROMOTIONS, 'readwrite');
			const store = tx.objectStore(STORE_PROMOTIONS);
			store.clear();
			for (const promo of promotions) {
				store.put(promo);
			}
			tx.oncomplete = () => resolve();
			tx.onerror = () => reject(tx.error);
		});
	} catch {
		// Non-fatal
	}
}

export async function getCachedPromotions(): Promise<Promotion[]> {
	if (!browser) return [];
	try {
		const db = await openCatalogDB();
		return await new Promise<Promotion[]>((resolve) => {
			const req = db.transaction(STORE_PROMOTIONS, 'readonly').objectStore(STORE_PROMOTIONS).getAll();
			req.onsuccess = () => resolve((req.result as Promotion[]) ?? []);
			req.onerror = () => resolve([]);
		});
	} catch {
		return [];
	}
}

export async function cacheProductUnits(productId: number, units: ProductUnit[]): Promise<void> {
	if (!browser) return;
	try {
		const db = await openCatalogDB();
		await new Promise<void>((resolve, reject) => {
			const tx = db.transaction(STORE_UNITS, 'readwrite');
			tx.objectStore(STORE_UNITS).put({ productId, units, updatedAt: Date.now() });
			tx.oncomplete = () => resolve();
			tx.onerror = () => reject(tx.error);
		});
	} catch {
		// Non-fatal
	}
}

export async function getCachedProductUnits(productId: number): Promise<ProductUnit[]> {
	if (!browser) return [];
	try {
		const db = await openCatalogDB();
		return await new Promise<ProductUnit[]>((resolve) => {
			const req = db.transaction(STORE_UNITS, 'readonly').objectStore(STORE_UNITS).get(productId);
			req.onsuccess = () => {
				const row = req.result as { units?: ProductUnit[] } | undefined;
				resolve(row?.units ?? []);
			};
			req.onerror = () => resolve([]);
		});
	} catch {
		return [];
	}
}

export async function cacheCustomers(customers: UserSummary[]): Promise<void> {
	if (!browser || customers.length === 0) return;
	try {
		const db = await openCatalogDB();
		await new Promise<void>((resolve, reject) => {
			const tx = db.transaction(STORE_CUSTOMERS, 'readwrite');
			const store = tx.objectStore(STORE_CUSTOMERS);
			for (const c of customers) {
				if (c && c.ID) store.put(c);
			}
			tx.oncomplete = () => resolve();
			tx.onerror = () => reject(tx.error);
		});
	} catch {
		// Non-fatal
	}
}

export async function searchCachedCustomers(query: string): Promise<UserSummary[]> {
	if (!browser) return [];
	try {
		const db = await openCatalogDB();
		const all = await new Promise<UserSummary[]>((resolve) => {
			const req = db.transaction(STORE_CUSTOMERS, 'readonly').objectStore(STORE_CUSTOMERS).getAll();
			req.onsuccess = () => resolve((req.result as UserSummary[]) ?? []);
			req.onerror = () => resolve([]);
		});
		const q = query.trim().toLowerCase();
		if (!q) return all.slice(0, 20);
		return all
			.filter((c) => {
				const haystack = [c.Username, c.FirstName, c.LastName, c.Email, c.PhoneNumber]
					.filter(Boolean)
					.join(' ')
					.toLowerCase();
				return haystack.includes(q);
			})
			.slice(0, 20);
	} catch {
		return [];
	}
}

export async function searchCachedProducts(
	query = '',
	statusFilter = 'IN_STOCK',
	limit = 100
): Promise<CachedPosProduct[]> {
	if (!browser) return [];
	try {
		const db = await openCatalogDB();
		const all = await new Promise<CachedPosProduct[]>((resolve) => {
			const req = db.transaction(STORE_PRODUCTS, 'readonly').objectStore(STORE_PRODUCTS).getAll();
			req.onsuccess = () => resolve((req.result as CachedPosProduct[]) ?? []);
			req.onerror = () => resolve([]);
		});
		const q = query.trim().toLowerCase();
		const filtered = all.filter((p) => {
			const qty = p.stock?.currentQuantity ?? p.StockQuantity ?? 0;
			if (statusFilter === 'IN_STOCK' && qty <= 0) return false;
			if (statusFilter === 'OUT_OF_STOCK' && qty > 0) return false;
			if (statusFilter === 'LOW_STOCK' && (qty <= 0 || qty > 10)) return false;
			if (!q) return true;
			return (
				p.Name.toLowerCase().includes(q) ||
				(p.SKU ?? '').toLowerCase().includes(q) ||
				(p.BarcodeUPC ?? '').toLowerCase().includes(q)
			);
		});
		filtered.sort((a, b) => a.Name.localeCompare(b.Name));
		return filtered.slice(0, Math.max(1, limit));
	} catch {
		return [];
	}
}

export async function findCachedProductByCode(
	code: string
): Promise<{ product: CachedPosProduct; unit: ProductUnit | null } | null> {
	if (!browser) return null;
	const needle = code.trim().toLowerCase();
	if (!needle) return null;
	try {
		const db = await openCatalogDB();
		const products = await new Promise<CachedPosProduct[]>((resolve) => {
			const req = db.transaction(STORE_PRODUCTS, 'readonly').objectStore(STORE_PRODUCTS).getAll();
			req.onsuccess = () => resolve((req.result as CachedPosProduct[]) ?? []);
			req.onerror = () => resolve([]);
		});
		// Match every equivalent form (UPC-A/EAN-13/GTIN-14, UPC-E).
		const variants = new Set(codeVariants(needle));
		const direct = products.find(
			(p) =>
				(p.BarcodeUPC && variants.has(p.BarcodeUPC.toLowerCase())) ||
				(p.SKU && p.SKU.toLowerCase() === needle)
		);
		if (direct) return { product: direct, unit: null };

		// Check cached selling-unit barcodes
		const unitRows = await new Promise<Array<{ productId: number; units: ProductUnit[] }>>(
			(resolve) => {
				const req = db.transaction(STORE_UNITS, 'readonly').objectStore(STORE_UNITS).getAll();
				req.onsuccess = () =>
					resolve((req.result as Array<{ productId: number; units: ProductUnit[] }>) ?? []);
				req.onerror = () => resolve([]);
			}
		);
		for (const row of unitRows) {
			const matchedUnit = row.units.find(
				(u) => u.Barcode && variants.has(u.Barcode.toLowerCase())
			);
			if (matchedUnit) {
				const prod = products.find((p) => p.ID === row.productId);
				if (prod) return { product: prod, unit: matchedUnit };
			}
		}
		return null;
	} catch {
		return null;
	}
}

/**
 * Immediately decrements cached stock quantities in IndexedDB after an offline
 * sale is queued so subsequent offline sales on this counter reflect accurate
 * remaining stock.
 */
export async function applyLocalStockDelta(
	items: Array<{ productId: number; baseQty: number }>
): Promise<void> {
	if (!browser || items.length === 0) return;
	try {
		const db = await openCatalogDB();
		await new Promise<void>((resolve, reject) => {
			const tx = db.transaction(STORE_PRODUCTS, 'readwrite');
			const store = tx.objectStore(STORE_PRODUCTS);
			for (const item of items) {
				const getReq = store.get(item.productId);
				getReq.onsuccess = () => {
					const prod = getReq.result as CachedPosProduct | undefined;
					if (!prod) return;
					const cur = prod.stock?.currentQuantity ?? prod.StockQuantity ?? 0;
					const next = Math.max(0, Math.round((cur - item.baseQty) * 1000000) / 1000000);
					prod.StockQuantity = next;
					prod.stock = { currentQuantity: next };
					store.put(prod);
				};
			}
			tx.oncomplete = () => resolve();
			tx.onerror = () => reject(tx.error);
		});
	} catch {
		// Non-fatal
	}
}

if (browser) {
	void refreshCatalogCacheMeta();
}
