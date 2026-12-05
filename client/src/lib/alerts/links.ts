// Where each alert, and each next step, should take the user. Every link
// carries the exact product / batch / quantity so the destination opens
// ready to act, not on a generic list.

import { productHref as canonicalProductHref, type ProductTab } from '$lib/products/links';

type ProductRef = { ID: number; SKU?: string } | null | undefined;

export function productHref(product: ProductRef, productId?: number, tab: ProductTab = 'overview'): string {
	return canonicalProductHref(product, { fallbackId: productId, tab });
}

/** The product page opened on Stock & batches with this alert's context and actions. */
export function alertHref(alert: { ID: number; ProductID: number; Product?: ProductRef }): string {
	return canonicalProductHref(alert.Product, {
		fallbackId: alert.ProductID,
		tab: 'stock',
		alertId: alert.ID
	});
}

/** A new purchase order prefilled with the product (and supplier / quantity when known). */
export function reorderHref(productId: number, opts: { qty?: number; supplierId?: number; alertId?: number } = {}): string {
	const q = new URLSearchParams({ new: '1', productId: String(productId) });
	if (opts.qty && opts.qty > 0) q.set('qty', String(Math.ceil(opts.qty)));
	if (opts.supplierId) q.set('supplierId', String(opts.supplierId));
	if (opts.alertId) q.set('alert', String(opts.alertId));
	return `/purchase-orders?${q}`;
}

/** The batch explorer focused on the product (and the exact batch for expiry alerts). */
export function batchHref(productId: number, batchId?: number | null): string {
	const q = new URLSearchParams({ task: 'batches', productId: String(productId) });
	if (batchId) q.set('batchId', String(batchId));
	return `/operations?${q}`;
}

export function adjustHref(productId: number): string {
	return `/operations?task=adjust&productId=${productId}`;
}

/** A new promotion prefilled for the product (to clear overstock or expiring stock). */
export function promoHref(productId: number): string {
	return `/promotions?new=1&productId=${productId}`;
}

export type AlertAction = { label: string; href: string; primary?: boolean };

/** The next steps for an alert, most useful first. */
export function alertActions(
	alert: { ID: number; Type: string; ProductID: number; BatchID?: number | null; Product?: ProductRef & { SupplierID?: number } },
	opts: { suggestedQty?: number } = {}
): AlertAction[] {
	const pid = alert.ProductID;
	const supplierId = (alert.Product as any)?.SupplierID;
	switch (alert.Type) {
		case 'OUT_OF_STOCK':
		case 'LOW_STOCK':
			return [
				{ label: 'Create purchase order', href: reorderHref(pid, { qty: opts.suggestedQty, supplierId, alertId: alert.ID }), primary: true },
				{ label: 'Adjust stock', href: adjustHref(pid) }
			];
		case 'EXPIRY_ALERT':
			return [
				{ label: alert.BatchID ? 'Open the expiring batch' : 'Open batches', href: batchHref(pid, alert.BatchID), primary: true },
				{ label: 'Run a promotion', href: promoHref(pid) }
			];
		case 'OVERSTOCK':
			return [
				{ label: 'Run a promotion', href: promoHref(pid), primary: true },
				{ label: 'Transfer stock', href: `/operations?task=transfer&productId=${pid}` }
			];
		default:
			return [{ label: 'Open product', href: productHref(alert.Product, pid), primary: true }];
	}
}

/**
 * Where opening a notification should go. Uses the server-provided `route`
 * when present, and otherwise works it out for notifications created before
 * routes were stored (alerts, returns, bulk jobs, briefings).
 */
export function notificationRoute(n: { Type?: string; Message?: string; Title?: string; Payload?: string | null }): string | null {
	let payload: Record<string, any> | null = null;
	try {
		payload = n.Payload ? JSON.parse(n.Payload) : null;
	} catch {
		payload = null;
	}
	const appendHighlight = (url: string, target: string | number | undefined | null): string => {
		if (target === undefined || target === null || String(target).trim() === '') return url;
		if (/[?&]highlight=/.test(url)) return url;
		return `${url}${url.includes('?') ? '&' : '?'}highlight=${encodeURIComponent(String(target))}`;
	};

	const route = payload?.route;
	if (typeof route === 'string' && route.startsWith('/') && !route.startsWith('//')) {
		const target =
			payload?.batchId ??
			payload?.poId ??
			payload?.returnId ??
			payload?.orderId ??
			payload?.jobId ??
			payload?.alertId ??
			payload?.productId;
		// Ensure alert-linked product notifications land on Stock & batches with the alert banner.
		if (payload?.alertId && /^\/products\/[^?]+$/.test(route)) {
			return appendHighlight(`${route}?tab=stock&alert=${payload.alertId}`, target);
		}
		return appendHighlight(route, target);
	}
	const msg = `${n.Title ?? ''} ${n.Message ?? ''}`;
	const type = n.Type ?? '';
	if (payload?.poId) {
		return `/purchase-orders?highlight=${payload.poId}`;
	}
	if (payload?.productId) {
		return payload.alertId
			? `/products/${payload.productId}?tab=stock&alert=${payload.alertId}&highlight=${payload.batchId ?? payload.alertId}`
			: `/products/${payload.productId}?tab=stock&highlight=${payload.batchId ?? payload.productId}`;
	}
	if (type.startsWith('RETURN')) {
		const ret = msg.match(/Return #(\d+)/);
		return ret ? `/returns?return=${ret[1]}&highlight=${ret[1]}` : '/returns';
	}
	if (type === 'BULK_JOB_STATUS') {
		const job = msg.match(/Job #(\d+)/);
		return job ? `/bulk?job=${job[1]}&highlight=${job[1]}` : '/bulk';
	}
	if (/morning briefing/i.test(msg)) return '/reports?view=overview';
	if (type === 'ALERT' || /LOW_STOCK|OUT_OF_STOCK|OVERSTOCK|EXPIRY/.test(type)) return '/alerts?view=live';
	return null;
}
