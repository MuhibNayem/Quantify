export type ProductTab = 'overview' | 'stock' | 'performance';

export type CatalogTabId =
	| 'products'
	| 'categories'
	| 'sub-categories'
	| 'suppliers'
	| 'locations'
	| 'mappings';

export type ProductLinkInput = {
	ID?: number | null;
	id?: number | null;
	ProductID?: number | null;
	productId?: number | null;
	SKU?: string | null;
	sku?: string | null;
	ProductSKU?: string | null;
	Name?: string | null;
	name?: string | null;
	ProductName?: string | null;
} | null | undefined;

export function resolveProductKey(product?: ProductLinkInput, fallbackId?: number | string | null): string {
	const rawSku = product?.SKU ?? product?.sku ?? product?.ProductSKU;
	if (rawSku && String(rawSku).trim() !== '') {
		return String(rawSku).trim();
	}
	const rawId = product?.ID ?? product?.id ?? product?.ProductID ?? product?.productId ?? fallbackId;
	return rawId != null && String(rawId).trim() !== '' ? String(rawId).trim() : '';
}

export function resolveProductLabel(
	product?: ProductLinkInput,
	fallbackLabel?: string | null,
	fallbackId?: number | string | null
): string {
	const name = product?.Name ?? product?.name ?? product?.ProductName ?? fallbackLabel;
	if (name && String(name).trim() !== '') return String(name).trim();
	const key = resolveProductKey(product, fallbackId);
	return key ? `Product #${key}` : 'Product';
}

/**
 * Canonical URL for a product detail page and its sections (?tab=stock | ?tab=performance).
 * Always prefers SKU (human-facing canonical key) and falls back to numeric ID.
 */
export function productHref(
	product?: ProductLinkInput,
	opts: {
		tab?: ProductTab;
		alertId?: number | null;
		fallbackId?: number | string | null;
	} = {}
): string {
	const key = resolveProductKey(product, opts.fallbackId);
	if (!key) return '/catalog?tab=products';

	const params = new URLSearchParams();
	if (opts.tab && opts.tab !== 'overview') {
		params.set('tab', opts.tab);
	}
	if (opts.alertId && opts.alertId > 0) {
		params.set('alert', String(opts.alertId));
	}
	const qs = params.toString();
	return `/products/${encodeURIComponent(key)}${qs ? `?${qs}` : ''}`;
}

export function catalogTabHref(tab: CatalogTabId = 'products'): string {
	return tab === 'products' ? '/catalog' : `/catalog?tab=${encodeURIComponent(tab)}`;
}

export function supplierHref(id: number | string): string {
	return `/suppliers/${encodeURIComponent(String(id))}`;
}

export function locationHref(id: number | string): string {
	return `/locations/${encodeURIComponent(String(id))}`;
}

export function subCategoryHref(id: number | string): string {
	return `/sub-categories/${encodeURIComponent(String(id))}`;
}
