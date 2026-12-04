const RECENT_KEY = 'quantify:recent';
const MAX = 8;

export type RecentEntityType =
	| 'product'
	| 'order'
	| 'purchase_order'
	| 'supplier'
	| 'customer'
	| 'category'
	| 'batch'
	| 'price_book'
	| 'promotion'
	| 'location'
	| 'user'
	| 'page';

export interface RecentItem {
	type: RecentEntityType;
	id: number | string;
	label: string;
	subtitle?: string;
	href: string;
	timestamp: number;
}

export function addRecent(item: Omit<RecentItem, 'timestamp'>) {
	if (typeof localStorage === 'undefined') return;
	const all = getRecent().filter((r) => !(r.type === item.type && String(r.id) === String(item.id)));
	all.unshift({ ...item, timestamp: Date.now() });
	localStorage.setItem(RECENT_KEY, JSON.stringify(all.slice(0, MAX)));
}

export function clearRecent() {
	if (typeof localStorage === 'undefined') return;
	localStorage.removeItem(RECENT_KEY);
}

export function getRecent(): RecentItem[] {
	if (typeof localStorage === 'undefined') return [];
	try {
		return JSON.parse(localStorage.getItem(RECENT_KEY) || '[]');
	} catch {
		return [];
	}
}
