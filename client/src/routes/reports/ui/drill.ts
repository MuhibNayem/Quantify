// Click-through for analytics: any figure can open a drawer with the records
// behind it. Views call openDrill(); the drawer on the reports page renders it.
import { writable } from 'svelte/store';

export type DrillFilters = Record<string, string | number | boolean | undefined>;

export type DrillSpec =
	| {
			kind: 'orders';
			title: string;
			subtitle?: string;
			/** Narrowing filters for /reports/drill/orders (day, productId, userId…). */
			filters?: DrillFilters;
			/** Override the page range (e.g. one day). */
			from?: string;
			to?: string;
			/** Extra link shown in the header, e.g. the product or customer page. */
			link?: { label: string; href: string };
	  }
	| {
			kind: 'facts';
			title: string;
			subtitle?: string;
			facts: { label: string; value: string; tone?: 'good' | 'bad' }[];
			link?: { label: string; href: string };
	  };

export const drill = writable<DrillSpec | null>(null);

export function openDrill(spec: DrillSpec) {
	drill.set(spec);
}

/** Svelte action: make a clickable table row reachable and operable by keyboard. */
export function clickable(node: HTMLElement) {
	node.tabIndex = 0;
	const onKey = (e: KeyboardEvent) => {
		if (e.key === 'Enter' || e.key === ' ') {
			e.preventDefault();
			node.click();
		}
	};
	node.addEventListener('keydown', onKey);
	return { destroy: () => node.removeEventListener('keydown', onKey) };
}
