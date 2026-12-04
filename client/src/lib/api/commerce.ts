import api from '$lib/api';

/* ------------------------------------------------------------------ types */

export type WarrantyType = '' | 'replacement' | 'repair' | 'replacement_then_repair';
export type WarrantyProvider = '' | 'shop' | 'brand' | 'supplier';
export type SerialTracking = 'none' | 'optional' | 'required';

export interface Warranty {
	ID: number;
	WarrantyNumber: string;
	OrderID: number;
	OrderNumber: string;
	OrderItemID: number;
	ProductID: number;
	Product?: { ID: number; Name: string; SKU: string; Brand?: string };
	SerialNumber: string;
	Quantity: number;
	CustomerID?: number;
	CustomerName: string;
	CustomerPhone: string;
	StartDate: string;
	EndDate: string;
	DurationDays: number;
	Type: WarrantyType;
	Provider: WarrantyProvider;
	Terms: string;
	Status: 'active' | 'claimed' | 'void';
	DaysRemaining: number;
	IsExpired: boolean;
}

export type ClaimStatus =
	| 'received'
	| 'diagnosing'
	| 'sent_to_vendor'
	| 'in_repair'
	| 'repaired'
	| 'replaced'
	| 'rejected'
	| 'handed_over'
	| 'cancelled';

export interface ClaimEvent {
	ID: number;
	CreatedAt: string;
	FromStatus: string;
	ToStatus: ClaimStatus;
	Note: string;
	UserID: number;
}

export interface WarrantyClaim {
	ID: number;
	CreatedAt: string;
	UpdatedAt: string;
	ClaimNumber: string;
	WarrantyID: number;
	Warranty?: Warranty;
	ProductID: number;
	Product?: { ID: number; Name: string; SKU: string };
	SerialNumber: string;
	Status: ClaimStatus;
	IssueDescription: string;
	Diagnosis: string;
	Resolution: string;
	VendorSupplierID?: number;
	VendorSupplier?: { ID: number; Name: string };
	VendorReference: string;
	VendorSentAt?: string;
	ReplacementBatchID?: number;
	ReplacementSerial: string;
	ReplacementCost: string | number;
	RepairCost: string | number;
	ChargeToVendor: boolean;
	JournalEntryID?: number;
	HandedOverAt?: string;
	Events?: ClaimEvent[];
}

export interface ProductSerial {
	ID: number;
	CreatedAt: string;
	ProductID: number;
	SerialNumber: string;
	BatchID?: number;
	Status: 'in_stock' | 'sold' | 'returned' | 'under_claim' | 'replaced' | 'scrapped';
	OrderID?: number;
	SoldAt?: string;
}

export interface SupplierOffer {
	ID: number;
	ProductID: number;
	SupplierID: number;
	SupplierName: string;
	SupplierSKU: string;
	UnitID?: number | null;
	UnitName: string;
	UnitFactor: number;
	Price: number;
	BaseUnitPrice: number;
	MinOrderQty: number;
	LeadTimeDays: number;
	IsPreferred: boolean;
	IsCheapest: boolean;
	IsFastest: boolean;
	LastPurchasePrice?: number;
	LastPurchasedAt?: string;
	PriceChange?: number;
	Notes: string;
}

export interface SellableBatch {
	id: number;
	batchNumber: string;
	quantity: number;
	expiryDate?: string | null;
	receivedAt: string;
	sellingPrice: number;
	hasOwnPrice: boolean;
	mrp?: number | null;
	locationId: number;
	location: string;
	unitCost?: number;
}

export interface SellableBatches {
	batches: SellableBatch[];
	costingMethod: 'fefo' | 'fifo' | 'wac';
	pricingMode: 'catalog' | 'batch';
	enforceMRP: boolean;
	catalogPrice: number;
}

export interface ItemsSoldRow {
	productId: number;
	sku: string;
	name: string;
	category: string;
	unit: string;
	orders: number;
	qtySold: number;
	qtyReturned: number;
	avgSellPrice: number;
	avgBuyCost: number;
	revenue: number;
	cogs: number;
	profit: number;
	marginPercent: number;
	batchPricedQty: number;
}

export interface ItemsSoldTotals {
	products: number;
	orders: number;
	revenue: number;
	cogs: number;
	profit: number;
	marginPercent: number;
	orderDiscounts: number;
	tax: number;
}

/* ---------------------------------------------------------------- labels */

export const CLAIM_STATUS_LABEL: Record<ClaimStatus, string> = {
	received: 'Received',
	diagnosing: 'Diagnosing',
	sent_to_vendor: 'Sent to vendor',
	in_repair: 'In repair',
	repaired: 'Repaired',
	replaced: 'Replaced',
	rejected: 'Rejected',
	handed_over: 'Handed over',
	cancelled: 'Cancelled'
};

export const WARRANTY_TYPE_LABEL: Record<string, string> = {
	'': 'Warranty',
	replacement: 'Replacement',
	repair: 'Repair / service',
	replacement_then_repair: 'Replacement, then repair'
};

export const WARRANTY_PROVIDER_LABEL: Record<string, string> = {
	'': '',
	shop: 'Shop warranty',
	brand: 'Brand / manufacturer',
	supplier: 'Supplier / distributor'
};

/** "1 year", "6 months", "45 days" */
export function formatWarrantyPeriod(days: number): string {
	if (!days || days <= 0) return 'No warranty';
	if (days % 365 === 0) {
		const y = days / 365;
		return `${y} year${y > 1 ? 's' : ''}`;
	}
	if (days % 30 === 0) {
		const m = days / 30;
		return `${m} month${m > 1 ? 's' : ''}`;
	}
	return `${days} day${days > 1 ? 's' : ''}`;
}

/* ------------------------------------------------------------------- api */

export const warrantyApi = {
	lookup: (q: string) =>
		api.get<{ warranties: Warranty[]; total: number }>('/warranties', { params: { q } }).then((r) => r.data),
	list: (params: { status?: string; page?: number; limit?: number }) =>
		api.get<{ warranties: Warranty[]; total: number }>('/warranties', { params }).then((r) => r.data),
	get: (id: number) =>
		api.get<{ warranty: Warranty; claims: WarrantyClaim[] }>(`/warranties/${id}`).then((r) => r.data),
	listClaims: (params: { status?: string; q?: string; page?: number; limit?: number }) =>
		api
			.get<{ claims: WarrantyClaim[]; total: number; counts: Record<string, number> }>('/warranty-claims', {
				params
			})
			.then((r) => r.data),
	getClaim: (id: number) =>
		api.get<{ claim: WarrantyClaim; next: ClaimStatus[] }>(`/warranty-claims/${id}`).then((r) => r.data),
	createClaim: (data: { warrantyId: number; serialNumber?: string; issueDescription: string; allowExpired?: boolean }) =>
		api.post<WarrantyClaim>('/warranty-claims', data).then((r) => r.data),
	transition: (
		id: number,
		data: {
			status: ClaimStatus;
			note?: string;
			diagnosis?: string;
			resolution?: string;
			vendorSupplierId?: number;
			vendorReference?: string;
			replacementBatchId?: number;
			replacementSerial?: string;
			repairCost?: string;
			chargeToVendor?: boolean;
		}
	) =>
		api
			.post<{ claim: WarrantyClaim; next: ClaimStatus[] }>(`/warranty-claims/${id}/transition`, data)
			.then((r) => r.data),
	listSerials: (productId: number, params: { status?: string; q?: string } = {}) =>
		api
			.get<{ serials: ProductSerial[] }>(`/products/${productId}/serials`, { params })
			.then((r) => r.data.serials || []),
	registerSerials: (productId: number, serials: string[], batchId?: number) =>
		api
			.post<{ added: number; skipped: string[] }>(`/products/${productId}/serials`, { serials, batchId })
			.then((r) => r.data)
};

export const supplierPriceApi = {
	list: (productId: number) =>
		api
			.get<{ suppliers: SupplierOffer[] }>(`/products/${productId}/suppliers`)
			.then((r) => r.data.suppliers || []),
	create: (productId: number, data: Record<string, unknown>) =>
		api.post(`/products/${productId}/suppliers`, data).then((r) => r.data),
	update: (id: number, data: Record<string, unknown>) =>
		api.put(`/product-suppliers/${id}`, data).then((r) => r.data),
	remove: (id: number) => api.delete(`/product-suppliers/${id}`)
};

export const batchPricingApi = {
	sellable: (productId: number, locationId?: number | null) =>
		api
			.get<SellableBatches>(`/sales/products/${productId}/batches`, {
				params: locationId ? { locationId } : undefined
			})
			.then((r) => r.data),
	reprice: (batchId: number, data: { sellingPrice: number | null; mrp: number | null; applyToCatalog?: boolean }) =>
		api.patch(`/batches/${batchId}/pricing`, data).then((r) => r.data),
	poolWAC: () => api.post<{ products: number }>('/inventory/costing/pool').then((r) => r.data)
};

export const itemsSoldApi = {
	get: (params: { startDate: string; endDate: string; q?: string; sort?: string; categoryId?: number }) =>
		api
			.get<{ items: ItemsSoldRow[]; totals: ItemsSoldTotals }>('/reports/items-sold', { params })
			.then((r) => r.data)
};

/**
 * Simulates how the server will split a line across batches (same issue
 * order) and returns the quantity-weighted price per base unit plus the
 * pieces, so the cart shows exactly what checkout will charge.
 */
export function previewBatchPrice(
	batches: SellableBatch[],
	baseQty: number,
	catalogPrice: number,
	pinnedBatchId?: number | null
): {
	unitPrice: number;
	mrpCap: number | null;
	usesBatchPrice: boolean;
	pieces: Array<{ batch: SellableBatch; qty: number }>;
	shortfall: number;
} {
	const pool = pinnedBatchId ? batches.filter((b) => b.id === pinnedBatchId) : batches;
	let left = baseQty;
	let priceSum = 0;
	let mrpSum = 0;
	let anyMrp = false;
	let usesBatchPrice = false;
	const pieces: Array<{ batch: SellableBatch; qty: number }> = [];
	for (const b of pool) {
		if (left <= 1e-9) break;
		const take = Math.min(left, b.quantity);
		if (take <= 0) continue;
		pieces.push({ batch: b, qty: take });
		priceSum += take * b.sellingPrice;
		if (b.mrp && b.mrp > 0) {
			anyMrp = true;
			mrpSum += take * b.mrp;
		} else {
			mrpSum += take * b.sellingPrice;
		}
		if (Math.abs(b.sellingPrice - catalogPrice) > 1e-9) usesBatchPrice = true;
		left -= take;
	}
	const shortfall = Math.max(0, left);
	if (shortfall > 0) {
		priceSum += shortfall * catalogPrice;
		mrpSum += shortfall * catalogPrice;
	}
	const unitPrice = baseQty > 0 ? priceSum / baseQty : catalogPrice;
	return {
		unitPrice: Math.round(unitPrice * 10000) / 10000,
		mrpCap: anyMrp && baseQty > 0 ? Math.round((mrpSum / baseQty) * 10000) / 10000 : null,
		usesBatchPrice,
		pieces,
		shortfall
	};
}
