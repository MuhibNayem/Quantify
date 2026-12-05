<script lang="ts">
	import { tick } from 'svelte';
	import { beforeNavigate, goto } from '$app/navigation';
	import { auth } from '$lib/stores/auth';
	import { density } from '$lib/stores/density';
	import { settings } from '$lib/stores/settings';
	import { toggleMode } from 'mode-watcher';
	import { searchApi, type GlobalSearchHit } from '$lib/api/resources';
	import {
		addRecent,
		clearRecent,
		getRecent,
		type RecentEntityType,
		type RecentItem
	} from '$lib/recent';
	import { navSections } from '$lib/constants/navigation';
	import {
		Search,
		Loader2,
		X,
		CornerDownLeft,
		Package,
		Users,
		ShoppingBag,
		ShoppingCart,
		Truck,
		FolderTree,
		Boxes,
		BadgeDollarSign,
		Megaphone,
		MapPin,
		UserCog,
		Compass,
		Sparkles,
		Plus,
		PackagePlus,
		MoonStar,
		Rows3,
		LogOut,
		History,
		SlidersHorizontal,
		RotateCcw
	} from 'lucide-svelte';

	let { open = $bindable(false) } = $props<{ open?: boolean }>();

	type ScopeId =
		| 'all'
		| 'product'
		| 'customer'
		| 'order'
		| 'purchase_order'
		| 'supplier'
		| 'more'
		| 'pages';

	interface PaletteEntry {
		key: string;
		group: string;
		groupOrder: number;
		scope: ScopeId;
		entityType: RecentEntityType;
		entityId: number | string;
		title: string;
		subtitle?: string;
		badge?: string;
		meta?: string;
		href?: string;
		icon?: typeof Package;
		tint?: string;
		action: () => void;
	}

	interface GroupedBucket {
		group: string;
		groupId: string;
		items: Array<{ entry: PaletteEntry; flatIdx: number; optionId: string }>;
	}

	const LISTBOX_ID = 'quantify-command-listbox';

	const SCOPES: { id: ScopeId; label: string }[] = [
		{ id: 'all', label: 'All' },
		{ id: 'product', label: 'Products' },
		{ id: 'customer', label: 'Customers' },
		{ id: 'order', label: 'Orders' },
		{ id: 'purchase_order', label: 'POs' },
		{ id: 'supplier', label: 'Suppliers' },
		{ id: 'more', label: 'Pricing & Ops' },
		{ id: 'pages', label: 'Pages' }
	];

	const ENTITY_META: Record<
		string,
		{
			label: string;
			order: number;
			scope: ScopeId;
			icon: typeof Package;
			tint: string;
		}
	> = {
		product: {
			label: 'Products',
			order: 1,
			scope: 'product',
			icon: Package,
			tint: 'bg-teal-500/12 text-teal-700 dark:text-teal-300'
		},
		customer: {
			label: 'Customers',
			order: 2,
			scope: 'customer',
			icon: Users,
			tint: 'bg-emerald-500/12 text-emerald-700 dark:text-emerald-300'
		},
		order: {
			label: 'Orders',
			order: 3,
			scope: 'order',
			icon: ShoppingBag,
			tint: 'bg-sky-500/12 text-sky-700 dark:text-sky-300'
		},
		purchase_order: {
			label: 'Purchase Orders',
			order: 4,
			scope: 'purchase_order',
			icon: ShoppingCart,
			tint: 'bg-indigo-500/12 text-indigo-700 dark:text-indigo-300'
		},
		supplier: {
			label: 'Suppliers',
			order: 5,
			scope: 'supplier',
			icon: Truck,
			tint: 'bg-amber-500/12 text-amber-700 dark:text-amber-300'
		},
		price_book: {
			label: 'Price Books',
			order: 6,
			scope: 'more',
			icon: BadgeDollarSign,
			tint: 'bg-violet-500/12 text-violet-700 dark:text-violet-300'
		},
		promotion: {
			label: 'Promotions',
			order: 7,
			scope: 'more',
			icon: Megaphone,
			tint: 'bg-rose-500/12 text-rose-700 dark:text-rose-300'
		},
		batch: {
			label: 'Batches & Lots',
			order: 8,
			scope: 'more',
			icon: Boxes,
			tint: 'bg-cyan-500/12 text-cyan-700 dark:text-cyan-300'
		},
		category: {
			label: 'Categories',
			order: 9,
			scope: 'more',
			icon: FolderTree,
			tint: 'bg-orange-500/12 text-orange-700 dark:text-orange-300'
		},
		location: {
			label: 'Locations',
			order: 10,
			scope: 'more',
			icon: MapPin,
			tint: 'bg-blue-500/12 text-blue-700 dark:text-blue-300'
		},
		user: {
			label: 'Team',
			order: 11,
			scope: 'more',
			icon: UserCog,
			tint: 'bg-slate-500/12 text-slate-700 dark:text-slate-300'
		},
		page: {
			label: 'Pages',
			order: 12,
			scope: 'pages',
			icon: Compass,
			tint: 'bg-primary/10 text-primary'
		}
	};

	let query = $state('');
	let activeScope = $state<ScopeId>('all');
	let serverHits = $state<GlobalSearchHit[]>([]);
	let loading = $state(false);
	let searchError = $state<string | null>(null);
	let activeIndex = $state(0);
	let recent = $state<RecentItem[]>([]);
	let inputMode = $state<'keyboard' | 'pointer'>('keyboard');
	let liveAnnouncement = $state('');

	let dialogEl = $state<HTMLDialogElement | null>(null);
	let inputEl = $state<HTMLInputElement | null>(null);
	let listEl = $state<HTMLDivElement | null>(null);
	let tabEls: Partial<Record<ScopeId, HTMLButtonElement | null>> = {};

	let debounceTimer: ReturnType<typeof setTimeout> | null = null;
	let announceTimer: ReturnType<typeof setTimeout> | null = null;
	let activeAbort: AbortController | null = null;
	let lastPointerX = -1;
	let lastPointerY = -1;
	let pressedOutsideDialog = false;

	const authState = $derived($auth);
	const settingsState = $derived($settings);

	const currencyFormatter = $derived.by(() => {
		const locale = settingsState.locale || 'en-US';
		const currency = settingsState.currency_code || 'USD';
		return (amount: number): string => {
			try {
				return new Intl.NumberFormat(locale, {
					style: 'currency',
					currency
				}).format(amount);
			} catch {
				return `${currency} ${amount.toFixed(2)}`;
			}
		};
	});

	function canAccess(permission?: string, anyPermission?: string[]): boolean {
		const perms = authState.permissions;
		if (!perms || perms.length === 0) return true;
		if (permission && !perms.includes(permission)) return false;
		if (anyPermission && anyPermission.length > 0 && !anyPermission.some((p) => perms.includes(p))) {
			return false;
		}
		return true;
	}

	const allPageEntries = $derived.by<PaletteEntry[]>(() => {
		const list: PaletteEntry[] = [];
		for (const section of navSections) {
			for (const item of section.items) {
				if (item.href && canAccess(item.permission, item.anyPermission)) {
					const href = item.href;
					list.push({
						key: `page:${href}`,
						group: 'Pages',
						groupOrder: 12,
						scope: 'pages',
						entityType: 'page',
						entityId: href,
						title: item.label,
						subtitle: item.description || section.title,
						badge: section.title,
						href,
						action: () => navigateAndRecord('page', href, item.label, item.description, href)
					});
				}
				if (item.children) {
					for (const child of item.children) {
						if (!canAccess(child.permission, child.anyPermission)) continue;
						const href = child.href;
						list.push({
							key: `page:${href}`,
							group: 'Pages',
							groupOrder: 12,
							scope: 'pages',
							entityType: 'page',
							entityId: href,
							title: child.label,
							subtitle: child.description || `${item.label} · ${section.title}`,
							badge: item.label,
							href,
							action: () =>
								navigateAndRecord('page', href, child.label, child.description || item.label, href)
						});
					}
				}
			}
		}
		return list;
	});

	const quickActions: Array<{
		id: string;
		label: string;
		subtitle: string;
		keywords: string;
		icon: typeof Sparkles;
		tint: string;
		action: () => void;
	}> = [
		{
			id: 'open-pos',
			label: 'Open POS Register',
			subtitle: 'Start scanning & checkout',
			keywords: 'pos checkout sell register cashier',
			icon: Sparkles,
			tint: 'bg-primary/12 text-primary',
			action: () => closeAndRun(() => goto('/pos'))
		},
		{
			id: 'new-product',
			label: 'New Product',
			subtitle: 'Add SKU, pricing & units',
			keywords: 'create add product sku item catalog',
			icon: Plus,
			tint: 'bg-teal-500/12 text-teal-700 dark:text-teal-300',
			action: () => closeAndRun(() => goto('/catalog?tab=products&new=1'))
		},
		{
			id: 'receive-batch',
			label: 'Receive Stock Batch',
			subtitle: 'Post incoming stock with UOM',
			keywords: 'receive stock batch inventory warehouse',
			icon: PackagePlus,
			tint: 'bg-emerald-500/12 text-emerald-700 dark:text-emerald-300',
			action: () => closeAndRun(() => goto('/operations?task=receive'))
		},
		{
			id: 'new-po',
			label: 'Purchase Orders',
			subtitle: 'Create or receive supplier PO',
			keywords: 'po purchase order replenishment supplier',
			icon: ShoppingCart,
			tint: 'bg-indigo-500/12 text-indigo-700 dark:text-indigo-300',
			action: () => closeAndRun(() => goto('/purchase-orders'))
		},
		{
			id: 'pricing-rules',
			label: 'Price Books & Simulator',
			subtitle: 'Tiered B2B & unit pricing',
			keywords: 'pricing price book wholesale contract simulator',
			icon: SlidersHorizontal,
			tint: 'bg-violet-500/12 text-violet-700 dark:text-violet-300',
			action: () => closeAndRun(() => goto('/pricing'))
		},
		{
			id: 'toggle-theme',
			label: 'Toggle Dark / Light Theme',
			subtitle: 'Switch appearance mode',
			keywords: 'theme dark light mode appearance',
			icon: MoonStar,
			tint: 'bg-amber-500/12 text-amber-700 dark:text-amber-300',
			action: () => closeAndRun(() => toggleMode())
		},
		{
			id: 'toggle-density',
			label: 'Toggle Table Density',
			subtitle: 'Compact or comfortable rows',
			keywords: 'density compact comfortable table spacing',
			icon: Rows3,
			tint: 'bg-sky-500/12 text-sky-700 dark:text-sky-300',
			action: () => closeAndRun(() => density.toggle())
		},
		{
			id: 'logout',
			label: 'Sign Out',
			subtitle: 'End current session',
			keywords: 'logout sign out exit account',
			icon: LogOut,
			tint: 'bg-rose-500/12 text-rose-700 dark:text-rose-300',
			action: () => closeAndRun(() => auth.logout())
		}
	];

	function closeForAction() {
		open = false;
		if (dialogEl?.open) {
			dialogEl.close();
		}
		// Prevent browser focus restoration to the invoking button from
		// re-activating it on Enter or leaving a stray focus ring on navigation.
		if (
			typeof document !== 'undefined' &&
			document.activeElement instanceof HTMLElement &&
			document.activeElement !== document.body
		) {
			document.activeElement.blur();
		}
	}

	function closeAndRun(fn: () => void) {
		closeForAction();
		fn();
	}

	function navigateAndRecord(
		type: RecentEntityType,
		id: number | string,
		label: string,
		subtitle: string | undefined,
		href: string
	) {
		addRecent({ type, id, label, subtitle, href });
		closeForAction();
		void goto(href);
	}

	beforeNavigate(() => {
		if (open || dialogEl?.open) {
			closeForAction();
		}
	});

	function formatHitMeta(hit: GlobalSearchHit, fmt: (n: number) => string): string | undefined {
		if (!hit.meta) return undefined;
		if (hit.entity_type === 'order' || hit.entity_type === 'purchase_order') {
			const n = parseFloat(hit.meta);
			if (Number.isFinite(n)) return fmt(n);
		}
		if (hit.entity_type === 'product') {
			const parts = hit.meta.split(' / ');
			const n = parseFloat(parts[0]);
			if (Number.isFinite(n)) {
				return parts[1] ? `${fmt(n)} / ${parts[1]}` : fmt(n);
			}
		}
		return hit.meta;
	}

	const serverEntries = $derived.by<PaletteEntry[]>(() => {
		const fmt = currencyFormatter;
		return serverHits.map((hit) => {
			const type = (hit.entity_type || 'product').toLowerCase() as RecentEntityType;
			const metaCfg = ENTITY_META[type] ?? ENTITY_META.product;
			const href = hit.route || '/';
			const title = hit.title || hit.content || `#${hit.entity_id}`;
			return {
				key: `${type}:${hit.entity_id}:${href}`,
				group: metaCfg.label,
				groupOrder: metaCfg.order,
				scope: metaCfg.scope,
				entityType: type,
				entityId: hit.entity_id,
				title,
				subtitle: hit.subtitle,
				badge: hit.badge,
				meta: formatHitMeta(hit, fmt),
				href,
				icon: metaCfg.icon,
				tint: metaCfg.tint,
				action: () => navigateAndRecord(type, hit.entity_id, title, hit.subtitle, href)
			};
		});
	});

	const matchingPages = $derived.by<PaletteEntry[]>(() => {
		const q = query.trim().toLowerCase();
		if (!q) return allPageEntries.slice(0, 6);
		const tokens = q.split(/\s+/).filter(Boolean);
		return allPageEntries
			.filter((p) => {
				const haystack = `${p.title} ${p.subtitle ?? ''} ${p.badge ?? ''}`.toLowerCase();
				return tokens.every((t) => haystack.includes(t));
			})
			.slice(0, 8);
	});

	const matchingActionEntries = $derived.by<PaletteEntry[]>(() => {
		const q = query.trim().toLowerCase();
		if (!q) return [];
		const tokens = q.split(/\s+/).filter(Boolean);
		return quickActions
			.filter((a) => {
				const haystack = `${a.label} ${a.subtitle} ${a.keywords}`.toLowerCase();
				return tokens.every((t) => haystack.includes(t));
			})
			.map((a) => ({
				key: `action:${a.id}`,
				group: 'Quick Actions',
				groupOrder: 13,
				scope: 'pages' as ScopeId,
				entityType: 'page' as RecentEntityType,
				entityId: a.id,
				title: a.label,
				subtitle: a.subtitle,
				badge: 'Action',
				icon: a.icon,
				tint: a.tint,
				action: a.action
			}));
	});

	const allQueryEntries = $derived.by<PaletteEntry[]>(() => {
		const q = query.trim();
		if (!q) {
			const recents: PaletteEntry[] = recent.map((item) => {
				const cfg = ENTITY_META[item.type] ?? ENTITY_META.page;
				return {
					key: `recent:${item.type}:${item.id}`,
					group: 'Recent',
					groupOrder: 0,
					scope: 'all',
					entityType: item.type,
					entityId: item.id,
					title: item.label,
					subtitle: item.subtitle || item.href,
					badge: cfg.label,
					href: item.href,
					icon: History,
					tint: cfg.tint,
					action: () => navigateAndRecord(item.type, item.id, item.label, item.subtitle, item.href)
				};
			});
			const actionItems: PaletteEntry[] = quickActions.slice(0, 6).map((a) => ({
				key: `action:${a.id}`,
				group: 'Quick Actions',
				groupOrder: 1,
				scope: 'pages',
				entityType: 'page',
				entityId: a.id,
				title: a.label,
				subtitle: a.subtitle,
				badge: 'Action',
				icon: a.icon,
				tint: a.tint,
				action: a.action
			}));
			return [...recents, ...actionItems, ...matchingPages];
		}
		return [...serverEntries, ...matchingPages, ...matchingActionEntries];
	});

	const scopeCounts = $derived.by<Record<ScopeId, number>>(() => {
		const counts: Record<ScopeId, number> = {
			all: 0,
			product: 0,
			customer: 0,
			order: 0,
			purchase_order: 0,
			supplier: 0,
			more: 0,
			pages: 0
		};
		for (const entry of allQueryEntries) {
			counts.all++;
			if (entry.scope !== 'all') {
				counts[entry.scope]++;
			}
		}
		return counts;
	});

	/**
	 * SINGLE SOURCE OF TRUTH for both visual rendering and keyboard navigation.
	 * Group entries first, sort groups by `groupOrder`, and ONLY THEN assign
	 * sequential `flatIdx` values (`0, 1, 2, ...`) in exact top-to-bottom DOM order.
	 * This guarantees ArrowDown / ArrowUp always steps linearly without scattering.
	 */
	const navigationModel = $derived.by<{
		groups: GroupedBucket[];
		ordered: PaletteEntry[];
		optionIds: string[];
	}>(() => {
		const filtered =
			activeScope === 'all'
				? allQueryEntries
				: allQueryEntries.filter((e) => e.scope === activeScope);

		const bucketMap = new Map<string, { order: number; items: PaletteEntry[] }>();
		for (const entry of filtered) {
			let bucket = bucketMap.get(entry.group);
			if (!bucket) {
				bucket = { order: entry.groupOrder, items: [] };
				bucketMap.set(entry.group, bucket);
			}
			bucket.items.push(entry);
		}

		const sortedBuckets = Array.from(bucketMap.entries()).sort((a, b) => a[1].order - b[1].order);

		const groups: GroupedBucket[] = [];
		const ordered: PaletteEntry[] = [];
		const optionIds: string[] = [];
		let cursor = 0;

		for (const [group, data] of sortedBuckets) {
			const groupId = `cmd-group-${group.toLowerCase().replace(/[^a-z0-9]+/g, '-')}`;
			const items: GroupedBucket['items'] = [];
			for (const entry of data.items) {
				const flatIdx = cursor++;
				const optionId = `cmd-opt-${flatIdx}`;
				items.push({ entry, flatIdx, optionId });
				ordered.push(entry);
				optionIds.push(optionId);
			}
			groups.push({ group, groupId, items });
		}

		return { groups, ordered, optionIds };
	});

	const groupedVisible = $derived(navigationModel.groups);
	const orderedEntries = $derived(navigationModel.ordered);
	const activeOptionId = $derived(
		orderedEntries.length > 0 ? navigationModel.optionIds[activeIndex] : undefined
	);

	function scrollRowIntoView(index: number) {
		if (!listEl) return;
		if (index <= 0) {
			listEl.scrollTop = 0;
			return;
		}
		const target = listEl.querySelector<HTMLElement>(`[data-flat-index="${index}"]`);
		target?.scrollIntoView({ block: 'nearest', behavior: 'instant' });
	}

	function setActiveByKeyboard(nextIndex: number) {
		if (orderedEntries.length === 0) return;
		inputMode = 'keyboard';
		const len = orderedEntries.length;
		const normalized = ((nextIndex % len) + len) % len;
		activeIndex = normalized;
		void tick().then(() => scrollRowIntoView(normalized));
	}

	function setActiveClampedByKeyboard(nextIndex: number) {
		if (orderedEntries.length === 0) return;
		inputMode = 'keyboard';
		const clamped = Math.max(0, Math.min(orderedEntries.length - 1, nextIndex));
		activeIndex = clamped;
		void tick().then(() => scrollRowIntoView(clamped));
	}

	async function executeSearch(raw: string) {
		const q = raw.trim();
		if (activeAbort) {
			activeAbort.abort();
			activeAbort = null;
		}
		if (!q) {
			serverHits = [];
			loading = false;
			searchError = null;
			return;
		}
		const controller = new AbortController();
		activeAbort = controller;
		loading = true;
		searchError = null;
		try {
			const data = await searchApi.query(q, { limit: 50, signal: controller.signal });
			if (controller.signal.aborted) return;
			serverHits = Array.isArray(data) ? data : [];
			inputMode = 'keyboard';
			activeIndex = 0;
			void tick().then(() => {
				if (listEl) listEl.scrollTop = 0;
			});
		} catch (err: unknown) {
			if (controller.signal.aborted) return;
			const isCancel =
				(err as { code?: string; name?: string })?.code === 'ERR_CANCELED' ||
				(err as { name?: string })?.name === 'CanceledError';
			if (!isCancel) {
				serverHits = [];
				searchError = 'Search request failed. Check your connection.';
			}
		} finally {
			if (!controller.signal.aborted) {
				loading = false;
			}
		}
	}

	function handleInput() {
		inputMode = 'keyboard';
		activeIndex = 0;
		if (debounceTimer) clearTimeout(debounceTimer);
		const snapshot = query;
		if (!snapshot.trim()) {
			void executeSearch('');
			return;
		}
		loading = true;
		debounceTimer = setTimeout(() => {
			void executeSearch(snapshot);
		}, 150);
	}

	function selectScope(scope: ScopeId) {
		activeScope = scope;
		inputMode = 'keyboard';
		activeIndex = 0;
		inputEl?.focus();
		void tick().then(() => {
			if (listEl) listEl.scrollTop = 0;
			tabEls[scope]?.scrollIntoView({ block: 'nearest', inline: 'nearest' });
		});
	}

	function cycleScope(dir: 1 | -1) {
		// When cycling via Tab, skip empty categories so keyboard users jump straight to tabs with hits.
		const eligible = SCOPES.filter(
			(s) => s.id === 'all' || s.id === activeScope || scopeCounts[s.id] > 0
		);
		const pool = eligible.length > 1 ? eligible : SCOPES;
		const idx = pool.findIndex((s) => s.id === activeScope);
		const next = pool[(idx + dir + pool.length) % pool.length];
		if (next) selectScope(next.id);
	}

	function handleKeydown(e: KeyboardEvent) {
		if (e.isComposing) return;

		if (e.key === 'Escape') {
			e.preventDefault();
			e.stopPropagation();
			open = false;
			return;
		}
		if (e.key === 'Tab') {
			e.preventDefault();
			cycleScope(e.shiftKey ? -1 : 1);
			return;
		}
		if (e.key === 'ArrowDown' || (e.ctrlKey && !e.metaKey && !e.altKey && e.key.toLowerCase() === 'n')) {
			e.preventDefault();
			setActiveByKeyboard(activeIndex + 1);
			return;
		}
		if (e.key === 'ArrowUp' || (e.ctrlKey && !e.metaKey && !e.altKey && e.key.toLowerCase() === 'p')) {
			e.preventDefault();
			setActiveByKeyboard(activeIndex - 1);
			return;
		}
		if (e.key === 'PageDown') {
			e.preventDefault();
			setActiveClampedByKeyboard(activeIndex + 6);
			return;
		}
		if (e.key === 'PageUp') {
			e.preventDefault();
			setActiveClampedByKeyboard(activeIndex - 6);
			return;
		}
		if (e.key === 'Home' && (e.metaKey || e.ctrlKey || !query)) {
			e.preventDefault();
			setActiveClampedByKeyboard(0);
			return;
		}
		if (e.key === 'End' && (e.metaKey || e.ctrlKey || !query)) {
			e.preventDefault();
			setActiveClampedByKeyboard(orderedEntries.length - 1);
			return;
		}
		if (e.key === 'Enter') {
			e.preventDefault();
			e.stopPropagation();
			const target = orderedEntries[activeIndex];
			if (target) {
				target.action();
			}
		}
	}

	function handleListPointerMove(e: PointerEvent) {
		if (Math.abs(e.clientX - lastPointerX) > 2 || Math.abs(e.clientY - lastPointerY) > 2) {
			lastPointerX = e.clientX;
			lastPointerY = e.clientY;
			if (inputMode !== 'pointer') {
				inputMode = 'pointer';
			}
		}
	}

	function handleRowPointerActivate(flatIdx: number) {
		if (inputMode === 'pointer' && activeIndex !== flatIdx) {
			activeIndex = flatIdx;
		}
	}

	function isPointerOutsideDialog(e: PointerEvent): boolean {
		if (!dialogEl) return false;
		const r = dialogEl.getBoundingClientRect();
		return e.clientX < r.left || e.clientX > r.right || e.clientY < r.top || e.clientY > r.bottom;
	}

	function handleDialogPointerDown(e: PointerEvent) {
		pressedOutsideDialog = isPointerOutsideDialog(e);
	}

	function handleDialogPointerUp(e: PointerEvent) {
		if (pressedOutsideDialog && isPointerOutsideDialog(e)) {
			open = false;
		}
		pressedOutsideDialog = false;
	}

	function splitHighlight(text: string, rawQuery: string): Array<{ text: string; match: boolean }> {
		const q = rawQuery.trim();
		if (!q || !text) return [{ text, match: false }];
		const tokens = Array.from(
			new Set(
				q
					.split(/\s+/)
					.map((t) => t.trim())
					.filter((t) => t.length > 0)
			)
		).sort((a, b) => b.length - a.length);
		if (tokens.length === 0) return [{ text, match: false }];

		const escaped = tokens.map((t) => t.replace(/[.*+?^${}()|[\]\\]/g, '\\$&'));
		const regex = new RegExp(`(${escaped.join('|')})`, 'gi');
		const parts = text.split(regex);
		const lowerSet = new Set(tokens.map((t) => t.toLowerCase()));

		return parts
			.filter((p) => p.length > 0)
			.map((p) => ({
				text: p,
				match: lowerSet.has(p.toLowerCase())
			}));
	}

	function getBadgeTone(badge: string): string {
		const b = badge.toLowerCase();
		if (b.includes('out of stock') || b.includes('cancelled') || b.includes('inactive')) {
			return 'bg-destructive/10 text-destructive border-destructive/20';
		}
		if (
			b.includes('in stock') ||
			b.includes('completed') ||
			b.includes('received') ||
			b.includes('active') ||
			b.includes('gold')
		) {
			return 'bg-emerald-500/12 text-emerald-700 border-emerald-500/20 dark:text-emerald-300';
		}
		if (
			b.includes('low stock') ||
			b.includes('pending') ||
			b.includes('sent') ||
			b.includes('draft') ||
			b.includes('paused') ||
			b.includes('silver')
		) {
			return 'bg-amber-500/12 text-amber-700 border-amber-500/20 dark:text-amber-300';
		}
		return 'bg-muted/80 text-muted-foreground border-border/70';
	}

	// Sync native <dialog> top-layer modal state with `open` prop.
	$effect(() => {
		const dlg = dialogEl;
		if (!dlg) return;

		if (open) {
			recent = getRecent();
			activeScope = 'all';
			activeIndex = 0;
			inputMode = 'keyboard';
			lastPointerX = -1;
			lastPointerY = -1;

			if (!dlg.open) {
				dlg.showModal();
			}
			void tick().then(() => {
				if (listEl) listEl.scrollTop = 0;
				inputEl?.focus();
				inputEl?.select();
			});
		} else {
			if (dlg.open) {
				dlg.close();
			}
			if (debounceTimer) clearTimeout(debounceTimer);
			if (announceTimer) clearTimeout(announceTimer);
			if (activeAbort) activeAbort.abort();
			query = '';
			serverHits = [];
			loading = false;
			searchError = null;
			liveAnnouncement = '';
		}
	});

	// Keep `activeIndex` strictly within bounds whenever list shrinks.
	$effect(() => {
		if (orderedEntries.length === 0) {
			activeIndex = 0;
		} else if (activeIndex >= orderedEntries.length) {
			activeIndex = 0;
		}
	});

	// Debounced polite screen-reader announcement for settled search counts.
	$effect(() => {
		if (!open) return;
		const q = query.trim();
		const count = orderedEntries.length;
		const isLoading = loading;
		if (announceTimer) clearTimeout(announceTimer);
		if (!q || isLoading) return;
		announceTimer = setTimeout(() => {
			liveAnnouncement =
				count === 0
					? `No matches found for ${q}`
					: `${count} ${count === 1 ? 'result' : 'results'} available for ${q}`;
		}, 280);
	});
</script>

<!-- Native top-layer modal dialog (auto inert background, focus containment, focus restoration, Esc dismissal) -->
<dialog
	bind:this={dialogEl}
	{...({ closedby: 'any' } as Record<string, string>)}
	aria-label="Global search and command center"
	oncancel={(e) => {
		e.preventDefault();
		open = false;
	}}
	onclose={() => {
		if (open) open = false;
	}}
	onpointerdown={handleDialogPointerDown}
	onpointerup={handleDialogPointerUp}
	onkeydown={handleKeydown}
	class="spotlight-dialog"
>
	{#if open}
		<div class="spotlight-panel relative flex w-full flex-col overflow-hidden rounded-2xl border border-border/90 bg-card text-card-foreground">
			<!-- Subtle Luminous Top Accent Hairline -->
			<div
				class="pointer-events-none h-[2px] w-full shrink-0"
				style="background: linear-gradient(90deg, hsl(var(--primary) / 0.12), hsl(var(--primary) / 0.85), hsl(186 72% 45% / 0.72), hsl(var(--primary) / 0.12));"
				aria-hidden="true"
			></div>

			<!-- Search Input Bar -->
			<div class="relative flex items-center gap-3 border-b border-border/80 bg-card px-4 py-3.5">
				<div
					class="flex h-8 w-8 shrink-0 items-center justify-center rounded-xl bg-primary/10 text-primary"
				>
					{#if loading}
						<Loader2 class="h-4 w-4 animate-spin" aria-hidden="true" />
					{:else}
						<Search class="h-4 w-4" aria-hidden="true" />
					{/if}
				</div>

				<input
					bind:this={inputEl}
					bind:value={query}
					oninput={handleInput}
					type="text"
					role="combobox"
					aria-expanded="true"
					aria-autocomplete="list"
					aria-controls={LISTBOX_ID}
					aria-activedescendant={activeOptionId}
					aria-label="Search products, SKUs, customers, orders, POs, or pages"
					autocomplete="off"
					autocorrect="off"
					autocapitalize="off"
					spellcheck="false"
					placeholder="Search products, SKUs, customers, orders, POs, or pages…"
					class="min-w-0 flex-1 bg-transparent text-[15px] font-medium text-foreground outline-none placeholder:font-normal placeholder:text-muted-foreground/75"
				/>

				{#if query}
					<button
						type="button"
						onclick={() => {
							query = '';
							activeScope = 'all';
							activeIndex = 0;
							inputMode = 'keyboard';
							void executeSearch('');
							inputEl?.focus();
						}}
						aria-label="Clear search query"
						class="flex h-7 w-7 shrink-0 items-center justify-center rounded-lg text-muted-foreground transition-colors hover:bg-muted hover:text-foreground focus-visible:outline-2 focus-visible:outline-offset-1 focus-visible:outline-primary"
					>
						<X class="h-3.5 w-3.5" aria-hidden="true" />
					</button>
				{/if}

				<button
					type="button"
					onclick={() => (open = false)}
					aria-label="Close global search"
					class="hidden shrink-0 items-center rounded-lg border border-border/90 bg-muted/70 px-2 py-1 font-mono text-[10px] font-semibold tracking-wide text-muted-foreground shadow-[0_1px_0_rgba(15,23,42,0.06)] transition-colors hover:bg-muted hover:text-foreground focus-visible:outline-2 focus-visible:outline-offset-1 focus-visible:outline-primary sm:inline-flex"
				>
					ESC
				</button>

				<!-- Non-disruptive top progress shimmer while refreshing hits -->
				{#if loading && orderedEntries.length > 0}
					<div
						class="spotlight-progress pointer-events-none absolute right-0 bottom-0 left-0 h-[2px] overflow-hidden"
						aria-hidden="true"
					>
						<div class="spotlight-progress-bar h-full w-1/3 bg-primary/80"></div>
					</div>
				{/if}
			</div>

			<!-- Scope Filter Pills -->
			<div
				class="custom-scrollbar flex items-center gap-1.5 overflow-x-auto border-b border-border/70 bg-muted/35 px-4 py-2"
				role="tablist"
				aria-label="Filter search by category"
			>
				{#each SCOPES as scope (scope.id)}
					{@const count = scopeCounts[scope.id]}
					{@const isActive = activeScope === scope.id}
					{@const isDimmed = Boolean(query.trim()) && scope.id !== 'all' && count === 0 && !isActive}
					<button
						bind:this={tabEls[scope.id]}
						type="button"
						role="tab"
						tabindex="-1"
						aria-selected={isActive}
						onclick={() => selectScope(scope.id)}
						class="inline-flex shrink-0 items-center gap-1.5 rounded-lg px-2.5 py-1 text-xs font-medium transition-all duration-150 focus-visible:outline-2 focus-visible:outline-offset-1 focus-visible:outline-primary {isActive
							? 'bg-primary text-primary-foreground shadow-xs'
							: isDimmed
								? 'text-muted-foreground/50 hover:bg-muted/60 hover:text-muted-foreground'
								: 'text-muted-foreground hover:bg-muted hover:text-foreground'}"
					>
						<span>{scope.label}</span>
						{#if query.trim() && count > 0}
							<span
								class="num-mono rounded-full px-1.5 py-0 text-[10px] font-semibold {isActive
									? 'bg-white/20 text-primary-foreground'
									: 'bg-background/90 text-muted-foreground ring-1 ring-border/70'}"
							>
								{count}
							</span>
						{/if}
					</button>
				{/each}
			</div>

			<!-- Results Body -->
			<div
				bind:this={listEl}
				id={LISTBOX_ID}
				role="listbox"
				aria-label="Search results"
				onpointermove={handleListPointerMove}
				class="cmd-listbox custom-scrollbar max-h-[min(56vh,460px)] overflow-y-auto bg-card px-2 py-2 {inputMode === 'keyboard'
					? 'is-kb-nav'
					: ''}"
			>
				{#if searchError}
					<div class="flex flex-col items-center justify-center px-6 py-10 text-center" role="alert">
						<p class="text-sm font-medium text-destructive">{searchError}</p>
						<button
							type="button"
							onclick={() => void executeSearch(query)}
							class="mt-3 inline-flex items-center gap-1.5 rounded-lg border border-border bg-muted/70 px-3 py-1.5 text-xs font-medium text-foreground transition-colors hover:bg-muted"
						>
							<RotateCcw class="h-3.5 w-3.5" aria-hidden="true" />
							Retry Search
						</button>
					</div>
				{:else if orderedEntries.length === 0}
					<div class="flex flex-col items-center justify-center px-6 py-12 text-center">
						{#if loading}
							<Loader2 class="h-6 w-6 animate-spin text-primary/80" aria-hidden="true" />
							<p class="mt-3 text-sm font-semibold text-foreground">Searching Quantify…</p>
							<p class="mt-1 text-xs text-muted-foreground">
								Scanning products, SKUs, customers, orders, POs, and pricing
							</p>
						{:else}
							<div
								class="flex h-11 w-11 items-center justify-center rounded-2xl bg-muted text-muted-foreground"
							>
								<Search class="h-5 w-5" aria-hidden="true" />
							</div>
							<p class="mt-3 text-sm font-semibold text-foreground">
								{#if activeScope !== 'all' && scopeCounts.all > 0}
									No {SCOPES.find((s) => s.id === activeScope)?.label.toLowerCase()} match “{query.trim()}”
								{:else}
									No matches for “{query.trim()}”
								{/if}
							</p>
							<p class="mt-1 max-w-xs text-xs text-muted-foreground">
								{#if activeScope !== 'all' && scopeCounts.all > 0}
									Found {scopeCounts.all} {scopeCounts.all === 1 ? 'result' : 'results'} in other
									categories.
								{:else}
									Try a product name, SKU, barcode, customer phone, order number, or switch tabs with
									<kbd class="rounded border border-border bg-muted px-1 font-mono text-[10px]">Tab</kbd>.
								{/if}
							</p>
							{#if activeScope !== 'all' && scopeCounts.all > 0}
								<button
									type="button"
									onclick={() => selectScope('all')}
									class="mt-3 rounded-lg bg-primary px-3 py-1.5 text-xs font-medium text-primary-foreground shadow-xs transition-opacity hover:opacity-90"
								>
									Show all {scopeCounts.all} results
								</button>
							{/if}
						{/if}
					</div>
				{:else}
					<div class="space-y-2 pb-1">
						{#each groupedVisible as bucket, bucketIdx (bucket.group)}
							<div
								role="group"
								aria-labelledby={bucket.groupId}
								class={bucketIdx > 0 ? 'border-t border-border/55 pt-2' : ''}
							>
								<div class="flex items-center justify-between px-2.5 pt-0.5 pb-1.5">
									<div class="flex items-center gap-2">
										<span
											id={bucket.groupId}
											class="text-[10.5px] font-semibold tracking-[0.11em] text-muted-foreground uppercase"
										>
											{bucket.group}
										</span>
										<span
											class="num-mono rounded-md bg-muted/90 px-1.5 py-0.5 text-[10px] font-medium text-muted-foreground"
										>
											{bucket.items.length}
										</span>
									</div>
									{#if bucket.group === 'Recent' && recent.length > 0}
										<button
											type="button"
											tabindex="-1"
											onclick={() => {
												clearRecent();
												recent = [];
												activeIndex = 0;
												inputEl?.focus();
											}}
											class="text-[11px] font-medium text-muted-foreground transition-colors hover:text-foreground"
										>
											Clear
										</button>
									{/if}
								</div>

								<div class="space-y-0.5">
									{#each bucket.items as { entry, flatIdx, optionId } (entry.key)}
										{@const isSelected = flatIdx === activeIndex}
										{@const cfg = ENTITY_META[entry.entityType] ?? ENTITY_META.page}
										{@const Icon = entry.icon ?? (bucket.group === 'Recent' ? History : cfg.icon)}
										{@const iconTint = entry.tint ?? cfg.tint}
										{@const titleParts = splitHighlight(entry.title, query)}
										{@const subtitleParts = entry.subtitle ? splitHighlight(entry.subtitle, query) : []}
										<button
											id={optionId}
											role="option"
											aria-selected={isSelected}
											tabindex="-1"
											type="button"
											data-flat-index={flatIdx}
											data-active={isSelected ? 'true' : undefined}
											onpointerenter={() => handleRowPointerActivate(flatIdx)}
											onpointermove={() => handleRowPointerActivate(flatIdx)}
											onclick={() => entry.action()}
											class="cmd-row group relative flex w-full items-center gap-3 rounded-xl px-3 py-2 text-left transition-colors duration-75 {isSelected
												? 'bg-primary/[0.09] text-foreground ring-1 ring-inset ring-primary/25 dark:bg-primary/[0.16] dark:ring-primary/35'
												: 'text-foreground'}"
										>
											<!-- Crisp Left Active Indicator Bar -->
											<span
												class="pointer-events-none absolute top-2 bottom-2 left-0.5 w-[3px] rounded-full transition-opacity duration-75 {isSelected
													? 'bg-primary opacity-100'
													: 'opacity-0'}"
												aria-hidden="true"
											></span>

											<!-- Semantic Tinted Icon Badge -->
											<div
												class="flex h-8 w-8 shrink-0 items-center justify-center rounded-lg transition-transform duration-100 {iconTint} {isSelected
													? 'scale-[1.03]'
													: ''}"
											>
												<Icon class="h-4 w-4" aria-hidden="true" />
											</div>

											<!-- Primary Title & Subtitle -->
											<div class="min-w-0 flex-1">
												<div class="flex items-center gap-2">
													<span
														class="truncate text-[13.5px] font-semibold tracking-[-0.005em] text-foreground"
													>
														{#each titleParts as part}
															{#if part.match}
																<mark
																	class="rounded-[3px] bg-primary/18 px-0.5 font-semibold text-foreground dark:bg-primary/30"
																	>{part.text}</mark
																>
															{:else}
																{part.text}
															{/if}
														{/each}
													</span>
												</div>
												{#if entry.subtitle}
													<p class="truncate text-[11.5px] text-muted-foreground">
														{#each subtitleParts as part}
															{#if part.match}
																<mark
																	class="rounded-[3px] bg-primary/15 px-0.5 font-medium text-foreground dark:bg-primary/25"
																	>{part.text}</mark
																>
															{:else}
																{part.text}
															{/if}
														{/each}
													</p>
												{/if}
											</div>

											<!-- Right-Aligned Metadata, Status Badge & Action Cue -->
											<div class="flex shrink-0 items-center gap-2">
												{#if entry.meta}
													<span
														class="num-mono hidden text-xs font-semibold whitespace-nowrap text-foreground sm:inline"
													>
														{entry.meta}
													</span>
												{/if}
												{#if entry.badge}
													<span
														class="rounded-md border px-1.5 py-0.5 text-[10.5px] font-medium whitespace-nowrap {getBadgeTone(
															entry.badge
														)}"
													>
														{entry.badge}
													</span>
												{/if}
												<span
													class="flex h-6 min-w-6 items-center justify-center rounded-md px-1 transition-opacity duration-75 {isSelected
														? 'bg-primary text-primary-foreground opacity-100 shadow-2xs'
														: 'opacity-0'}"
													aria-hidden="true"
												>
													<CornerDownLeft class="h-3 w-3" />
												</span>
											</div>
										</button>
									{/each}
								</div>
							</div>
						{/each}
					</div>
				{/if}
			</div>

			<!-- Keyboard Hint Footer -->
			<div
				class="flex flex-wrap items-center justify-between gap-2 border-t border-border/80 bg-muted/40 px-4 py-2 text-[11px] text-muted-foreground"
			>
				<div class="flex flex-wrap items-center gap-3">
					<span class="inline-flex items-center gap-1.5">
						<kbd class="cmd-kbd">↑↓</kbd>
						<span>Navigate</span>
					</span>
					<span class="inline-flex items-center gap-1.5">
						<kbd class="cmd-kbd">↵</kbd>
						<span>Open</span>
					</span>
					<span class="inline-flex items-center gap-1.5">
						<kbd class="cmd-kbd">Tab</kbd>
						<span>Filter</span>
					</span>
					<span class="hidden items-center gap-1.5 sm:inline-flex">
						<kbd class="cmd-kbd">Esc</kbd>
						<span>Close</span>
					</span>
				</div>

				<div class="num-mono flex items-center gap-2 text-[10.5px] font-medium text-muted-foreground">
					{#if orderedEntries.length > 0}
						<span>{activeIndex + 1} / {orderedEntries.length}</span>
						{#if query.trim()}
							<span class="text-border" aria-hidden="true">·</span>
							<span>{orderedEntries.length} {orderedEntries.length === 1 ? 'result' : 'results'}</span>
						{/if}
					{:else if !query.trim()}
						<span>Global Search · Quantify</span>
					{/if}
				</div>
			</div>

			<!-- Screen reader live status -->
			<div class="sr-only" aria-live="polite" aria-atomic="true">
				{liveAnnouncement}
			</div>
		</div>
	{/if}
</dialog>

<style>
	.spotlight-dialog {
		margin: 0 auto;
		padding: 0;
		border: 0;
		background: transparent;
		max-width: min(44rem, calc(100vw - 1.5rem));
		width: 100%;
		overflow: visible;
		color: inherit;
		inset: 0;
		top: min(11vh, 96px);
		bottom: auto;
	}

	.spotlight-dialog:modal {
		overscroll-behavior: contain;
	}

	.spotlight-dialog::backdrop {
		background: rgb(15 23 42 / 0.42);
		backdrop-filter: blur(8px);
		-webkit-backdrop-filter: blur(8px);
		overflow: hidden;
		overscroll-behavior: contain;
	}

	.spotlight-panel {
		box-shadow:
			0 28px 72px -16px rgb(15 23 42 / 0.34),
			0 8px 20px -6px rgb(15 23 42 / 0.14),
			0 0 0 1px rgb(15 23 42 / 0.04);
	}

	:global(.dark) .spotlight-panel {
		box-shadow:
			0 28px 72px -14px rgb(0 0 0 / 0.65),
			0 8px 24px -6px rgb(0 0 0 / 0.45),
			inset 0 1px 0 0 rgb(255 255 255 / 0.06);
	}

	.cmd-row {
		scroll-margin-top: 38px;
		scroll-margin-bottom: 10px;
	}

	/* Suppress passive hover highlight during keyboard navigation so only one row is highlighted. */
	.cmd-listbox:not(.is-kb-nav) .cmd-row:not([data-active='true']):hover {
		background-color: hsl(var(--muted) / 0.65);
	}

	.cmd-kbd {
		display: inline-flex;
		align-items: center;
		justify-content: center;
		border-radius: 5px;
		border: 1px solid hsl(var(--border));
		background: hsl(var(--card));
		padding: 1px 5px;
		font-family: var(--font-mono);
		font-size: 10px;
		font-weight: 500;
		line-height: 1.35;
		color: hsl(var(--foreground) / 0.8);
		box-shadow: 0 1px 0 hsl(var(--border));
	}

	@media (prefers-reduced-motion: no-preference) {
		.spotlight-dialog::backdrop {
			animation: spotlightFade 140ms ease-out;
		}
		.spotlight-panel {
			animation: spotlightPop 165ms cubic-bezier(0.22, 1, 0.36, 1);
		}
		.spotlight-progress-bar {
			animation: spotlightShimmer 900ms cubic-bezier(0.4, 0, 0.2, 1) infinite;
		}
	}

	@keyframes spotlightFade {
		from {
			opacity: 0;
		}
		to {
			opacity: 1;
		}
	}

	@keyframes spotlightPop {
		from {
			opacity: 0;
			transform: translateY(-8px) scale(0.985);
		}
		to {
			opacity: 1;
			transform: translateY(0) scale(1);
		}
	}

	@keyframes spotlightShimmer {
		0% {
			transform: translateX(-100%);
		}
		100% {
			transform: translateX(400%);
		}
	}
</style>
