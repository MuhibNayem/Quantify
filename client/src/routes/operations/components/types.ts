export type OperationTaskId =
	| 'overview'
	| 'batches'
	| 'adjust'
	| 'receive'
	| 'transfer'
	| 'split'
	| 'count'
	| 'labels';

export type BatchRow = {
	ID: number;
	ProductID: number;
	ProductName: string;
	ProductSKU: string;
	BaseUnitSymbol: string;
	LocationID: number;
	LocationName: string;
	BatchNumber: string;
	Quantity: number;
	UnitCost: number;
	Value: number;
	ExpiryDate?: string | null;
	CreatedAt: string;
};

export type BatchSummary = {
	activeBatches: number;
	totalUnits: number;
	totalValue: number;
	expiredCount: number;
	expiringSoonCount: number;
};

export type MovementRow = {
	ID: number;
	ProductID: number;
	ProductName: string;
	ProductSKU: string;
	BaseUnitSymbol: string;
	LocationID: number;
	LocationName: string;
	Type: string;
	Quantity: number;
	UnitCost: number;
	ReasonCode: string;
	Notes: string;
	AdjustedBy: number;
	AdjustedByName: string;
	AdjustedAt: string;
	PreviousQuantity: number;
	NewQuantity: number;
};

export type StocktakeLine = {
	ID: number;
	ProductID: number;
	ProductName?: string;
	ProductSKU?: string;
	BatchNumber?: string;
	SystemQuantity: number;
	CountedQuantity: number;
	Counted: boolean;
	Variance?: number;
	UnitCost?: number;
};

export type Stocktake = {
	ID: number;
	Reference: string;
	Status: string;
	LocationID: number;
	Location?: { ID: number; Name: string };
	Notes?: string;
	CreatedAt?: string;
	Lines?: StocktakeLine[];
};

export function fmtQty(n: number | null | undefined): string {
	return typeof n === 'number' && Number.isFinite(n)
		? n.toLocaleString(undefined, { maximumFractionDigits: 4 })
		: '—';
}

export function expiryState(date?: string | null): {
	tone: 'neutral' | 'danger' | 'warning' | 'success';
	label: string;
	days: number;
} {
	if (!date) return { tone: 'neutral', label: 'No expiry', days: Infinity };
	const days = Math.ceil((new Date(date).getTime() - Date.now()) / 86_400_000);
	if (days < 0) return { tone: 'danger', label: `Expired ${-days}d ago`, days };
	if (days === 0) return { tone: 'danger', label: 'Expires today', days: 0 };
	if (days <= 30) return { tone: 'warning', label: `Expires in ${days}d`, days };
	return {
		tone: 'success',
		label: new Date(date).toLocaleDateString(undefined, {
			day: 'numeric',
			month: 'short',
			year: 'numeric'
		}),
		days
	};
}

export function reasonLabel(code?: string): string {
	const map: Record<string, string> = {
		MANUAL: 'Manual Adjustment',
		OPENING_STOCK: 'Opening Stock',
		PURCHASE: 'PO Goods Receipt',
		SALE: 'POS Sale',
		RETURN: 'Customer Return',
		PURCHASE_RETURN: 'Supplier Return',
		DAMAGED: 'Damaged / Expired',
		SHRINKAGE: 'Shrinkage / Loss',
		OWNER_USE: 'Owner Drawings',
		FREE_SAMPLE: 'Free Sample',
		STOCK_TAKE_CORRECTION: 'Cycle Count Variance',
		TRANSFER_IN: 'Transfer In',
		TRANSFER_OUT: 'Transfer Out',
		TRANSFER: 'Location Transfer'
	};
	const key = (code || '').toUpperCase();
	return map[key] || (code ? code.replace(/_/g, ' ') : 'Stock Move');
}

export function movementBadge(type: string, reasonCode?: string): {
	className: string;
	label: string;
	sign: '+' | '−' | '⇄';
} {
	const t = (type || '').toUpperCase();
	const r = (reasonCode || '').toUpperCase();
	if (r.includes('TRANSFER') || t.includes('TRANSFER')) {
		return {
			className: 'badge-info',
			label: t === 'STOCK_OUT' || r === 'TRANSFER_OUT' ? 'Transfer Out' : 'Transfer In',
			sign: '⇄'
		};
	}
	if (t === 'STOCK_IN') {
		return { className: 'badge-success', label: 'Stock In', sign: '+' };
	}
	return { className: 'badge-danger', label: 'Stock Out', sign: '−' };
}
