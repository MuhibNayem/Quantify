<script lang="ts">
	import { tick } from 'svelte';
	import { goto } from '$app/navigation';
	import { auth } from '$lib/stores/auth';
	import { density } from '$lib/stores/density';
	import { formatCurrency } from '$lib/utils';
	import { toggleMode } from 'mode-watcher';
	import { searchApi, type GlobalSearchHit } from '$lib/api/resources';
	import { addRecent, clearRecent, getRecent, type RecentEntityType, type RecentItem } from '$lib/recent';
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
		ArrowRight,
		SlidersHorizontal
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
		shortcut?: string;
		action: () => void;
	}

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
	let inputEl = $state<HTMLInputElement | null>(null);
	let rowEls: Record<string, HTMLButtonElement | undefined> = {};

	let debounceTimer: ReturnType<typeof setTimeout> | null = null;
	let activeAbort: AbortController | null = null;

	const authState = $derived($auth);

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

	function closeAndRun(fn: () => void) {
		open = false;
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
		open = false;
		goto(href);
	}

	function formatHitMeta(hit: GlobalSearchHit): string | undefined {
		if (!hit.meta) return undefined;
		if (hit.entity_type === 'order' || hit.entity_type === 'purchase_order') {
			const n = parseFloat(hit.meta);
			if (Number.isFinite(n)) return formatCurrency(n);
		}
		if (hit.entity_type === 'product') {
			const parts = hit.meta.split(' / ');
			const n = parseFloat(parts[0]);
			if (Number.isFinite(n)) {
				return parts[1] ? `${formatCurrency(n)} / ${parts[1]}` : formatCurrency(n);
			}
		}
		return hit.meta;
	}

	const serverEntries = $derived.by<PaletteEntry[]>(() => {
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
				meta: formatHitMeta(hit),
				href,
				action: () => navigateAndRecord(type, hit.entity_id, title, hit.subtitle, href)
			};
		});
	});

	const matchingPages = $derived.by<PaletteEntry[]>(() => {
		const q = query.trim().toLowerCase();
		if (!q) return allPageEntries.slice(0, 6);
		return allPageEntries
			.filter(
				(p) =>
					p.title.toLowerCase().includes(q) ||
					(p.subtitle && p.subtitle.toLowerCase().includes(q)) ||
					(p.badge && p.badge.toLowerCase().includes(q))
			)
			.slice(0, 8);
	});

	const matchingActionEntries = $derived.by<PaletteEntry[]>(() => {
		const q = query.trim().toLowerCase();
		if (!q) return [];
		return quickActions
			.filter(
				(a) =>
					a.label.toLowerCase().includes(q) ||
					a.subtitle.toLowerCase().includes(q) ||
					a.keywords.includes(q)
			)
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
				action: a.action
			}));
	});

	const allQueryEntries = $derived.by<PaletteEntry[]>(() => {
		const q = query.trim();
		if (!q) {
			const recents: PaletteEntry[] = recent.map((item) => ({
				key: `recent:${item.type}:${item.id}`,
				group: 'Recent',
				groupOrder: 0,
				scope: 'all',
				entityType: item.type,
				entityId: item.id,
				title: item.label,
				subtitle: item.subtitle || item.href,
				badge: ENTITY_META[item.type]?.label || item.type,
				href: item.href,
				action: () => navigateAndRecord(item.type, item.id, item.label, item.subtitle, item.href)
			}));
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

	const visibleEntries = $derived.by<PaletteEntry[]>(() => {
		if (activeScope === 'all') return allQueryEntries;
		return allQueryEntries.filter((e) => e.scope === activeScope);
	});

	const groupedVisible = $derived.by<Array<{ group: string; items: Array<{ entry: PaletteEntry; flatIdx: number }> }>>(() => {
		const map = new Map<string, { order: number; items: Array<{ entry: PaletteEntry; flatIdx: number }> }>();
		visibleEntries.forEach((entry, flatIdx) => {
			let bucket = map.get(entry.group);
			if (!bucket) {
				bucket = { order: entry.groupOrder, items: [] };
				map.set(entry.group, bucket);
			}
			bucket.items.push({ entry, flatIdx });
		});
		return Array.from(map.entries())
			.sort((a, b) => a[1].order - b[1].order)
			.map(([group, data]) => ({ group, items: data.items }));
	});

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
		}, 160);
	}

	function selectScope(scope: ScopeId) {
		activeScope = scope;
		activeIndex = 0;
		inputEl?.focus();
	}

	function cycleScope(dir: 1 | -1) {
		const idx = SCOPES.findIndex((s) => s.id === activeScope);
		const next = SCOPES[(idx + dir + SCOPES.length) % SCOPES.length];
		if (next) selectScope(next.id);
	}

	function handleKeydown(e: KeyboardEvent) {
		if (e.key === 'Escape') {
			e.preventDefault();
			open = false;
			return;
		}
		if (e.key === 'Tab') {
			e.preventDefault();
			cycleScope(e.shiftKey ? -1 : 1);
			return;
		}
		if (e.key === 'ArrowDown') {
			e.preventDefault();
			if (visibleEntries.length > 0) {
				activeIndex = (activeIndex + 1) % visibleEntries.length;
			}
			return;
		}
		if (e.key === 'ArrowUp') {
			e.preventDefault();
			if (visibleEntries.length > 0) {
				activeIndex = (activeIndex - 1 + visibleEntries.length) % visibleEntries.length;
			}
			return;
		}
		if (e.key === 'Enter') {
			e.preventDefault();
			const target = visibleEntries[activeIndex];
			if (target) {
				target.action();
			}
		}
	}

	function splitHighlight(text: string, rawQuery: string): Array<{ text: string; match: boolean }> {
		const q = rawQuery.trim();
		if (!q) return [{ text, match: false }];
		const lower = text.toLowerCase();
		const qLower = q.toLowerCase();
		const idx = lower.indexOf(qLower);
		if (idx === -1) return [{ text, match: false }];
		return [
			...(idx > 0 ? [{ text: text.slice(0, idx), match: false }] : []),
			{ text: text.slice(idx, idx + q.length), match: true },
			...(idx + q.length < text.length ? [{ text: text.slice(idx + q.length), match: false }] : [])
		];
	}

	function getBadgeTone(badge: string): string {
		const b = badge.toLowerCase();
		if (b.includes('out of stock') || b.includes('cancelled') || b.includes('inactive')) {
			return 'bg-destructive/10 text-destructive border-destructive/20';
		}
		if (b.includes('completed') || b.includes('received') || b.includes('active') || b.includes('gold')) {
			return 'bg-emerald-500/12 text-emerald-700 border-emerald-500/20 dark:text-emerald-300';
		}
		if (b.includes('pending') || b.includes('sent') || b.includes('draft') || b.includes('paused') || b.includes('silver')) {
			return 'bg-amber-500/12 text-amber-700 border-amber-500/20 dark:text-amber-300';
		}
		return 'bg-muted/80 text-muted-foreground border-border/70';
	}

	$effect(() => {
		if (open) {
			recent = getRecent();
			activeScope = 'all';
			activeIndex = 0;
			void tick().then(() => {
				inputEl?.focus();
				inputEl?.select();
			});
		} else {
			if (debounceTimer) clearTimeout(debounceTimer);
			if (activeAbort) activeAbort.abort();
			query = '';
			serverHits = [];
			loading = false;
			searchError = null;
		}
	});

	$effect(() => {
		if (activeIndex >= visibleEntries.length && visibleEntries.length > 0) {
			activeIndex = 0;
		}
		const active = visibleEntries[activeIndex];
		if (active) {
			rowEls[active.key]?.scrollIntoView({ block: 'nearest' });
		}
	});
</script>

{#if open}
	<!-- Backdrop -->
	<!-- svelte-ignore a11y_click_events_have_key_events a11y_no_static_element_interactions -->
	<div
		class="spotlight-backdrop fixed inset-0 z-[100] flex items-start justify-center bg-slate-950/35 px-3 pt-[10vh] backdrop-blur-md sm:px-6 sm:pt-[12vh]"
		role="dialog"
		aria-modal="true"
		aria-label="Global search and command center"
		onclick={() => (open = false)}
	>
		<!-- Modal Shell -->
		<div
			class="spotlight-panel relative flex w-full max-w-2xl flex-col overflow-hidden rounded-2xl border border-border/80 bg-card/95 shadow-[0_24px_70px_-15px_rgba(15,23,42,0.32)] backdrop-blur-2xl"
			onclick={(e) => e.stopPropagation()}
			onkeydown={handleKeydown}
			role="document"
		>
			<!-- Subtle Luminous Top Accent Hairline -->
			<div
				class="pointer-events-none h-[2px] w-full opacity-80"
				style="background: linear-gradient(90deg, hsl(var(--primary) / 0.15), hsl(var(--primary) / 0.85), hsl(186 72% 45% / 0.7), hsl(var(--primary) / 0.15));"
				aria-hidden="true"
			></div>

			<!-- Search Input Bar -->
			<div class="flex items-center gap-3 border-b border-border/70 px-4 py-3.5">
				<div class="flex h-8 w-8 shrink-0 items-center justify-center rounded-xl bg-primary/10 text-primary">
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
					autocomplete="off"
					spellcheck="false"
					placeholder="Search products, SKUs, customers, orders, POs, or pages…"
					aria-label="Global search"
					class="min-w-0 flex-1 bg-transparent text-[15px] font-medium text-foreground outline-none placeholder:font-normal placeholder:text-muted-foreground/80"
				/>

				{#if query}
					<button
						type="button"
						onclick={() => {
							query = '';
							void executeSearch('');
							inputEl?.focus();
						}}
						aria-label="Clear search query"
						class="flex h-7 w-7 shrink-0 items-center justify-center rounded-lg text-muted-foreground transition-colors hover:bg-muted hover:text-foreground"
					>
						<X class="h-3.5 w-3.5" aria-hidden="true" />
					</button>
				{/if}

				<button
					type="button"
					onclick={() => (open = false)}
					class="hidden shrink-0 items-center rounded-lg border border-border/80 bg-muted/60 px-2 py-1 font-mono text-[10px] font-medium text-muted-foreground transition-colors hover:bg-muted hover:text-foreground sm:inline-flex"
				>
					ESC
				</button>
			</div>

			<!-- Scope Filter Pills -->
			<div
				class="custom-scrollbar flex items-center gap-1.5 overflow-x-auto border-b border-border/60 bg-muted/25 px-4 py-2"
				role="tablist"
				aria-label="Search categories"
			>
				{#each SCOPES as scope (scope.id)}
					{@const count = scopeCounts[scope.id]}
					{@const isActive = activeScope === scope.id}
					<button
						type="button"
						role="tab"
						aria-selected={isActive}
						onclick={() => selectScope(scope.id)}
						class="inline-flex shrink-0 items-center gap-1.5 rounded-lg px-2.5 py-1 text-xs font-medium transition-all duration-150 {isActive
							? 'bg-primary text-primary-foreground shadow-xs'
							: 'text-muted-foreground hover:bg-muted/80 hover:text-foreground'}"
					>
						<span>{scope.label}</span>
						{#if query.trim() && count > 0}
							<span
								class="rounded-full px-1.5 py-0 font-mono text-[10px] {isActive
									? 'bg-white/20 text-primary-foreground'
									: 'bg-muted text-muted-foreground'}"
							>
								{count}
							</span>
						{/if}
					</button>
				{/each}
			</div>

			<!-- Results Body -->
			<div class="custom-scrollbar max-h-[min(56vh,460px)] overflow-y-auto p-2">
				{#if searchError}
					<div class="flex flex-col items-center justify-center px-6 py-10 text-center">
						<p class="text-sm font-medium text-destructive">{searchError}</p>
						<button
							type="button"
							onclick={() => void executeSearch(query)}
							class="mt-2 rounded-lg bg-muted px-3 py-1.5 text-xs font-medium text-foreground hover:bg-muted/80"
						>
							Retry Search
						</button>
					</div>
				{:else if visibleEntries.length === 0}
					<div class="flex flex-col items-center justify-center px-6 py-12 text-center">
						{#if loading}
							<Loader2 class="h-6 w-6 animate-spin text-primary/70" aria-hidden="true" />
							<p class="mt-3 text-sm font-medium text-foreground">Searching Quantify…</p>
							<p class="mt-1 text-xs text-muted-foreground">
								Scanning products, customers, orders, POs, and pricing
							</p>
						{:else}
							<div class="flex h-11 w-11 items-center justify-center rounded-2xl bg-muted/70 text-muted-foreground">
								<Search class="h-5 w-5" aria-hidden="true" />
							</div>
							<p class="mt-3 text-sm font-semibold text-foreground">
								No matches for “{query.trim()}”
							</p>
							<p class="mt-1 max-w-xs text-xs text-muted-foreground">
								Try a product SKU, barcode, customer name or phone, order number, PO ID (e.g.
								<span class="font-mono text-foreground">PO-1</span>), or switch filter tab with
								<kbd class="rounded border border-border bg-muted px-1 font-mono text-[10px]">Tab</kbd>.
							</p>
						{/if}
					</div>
				{:else}
					<div class="space-y-3 py-1">
						{#each groupedVisible as bucket (bucket.group)}
							<div>
								<div class="flex items-center justify-between px-2.5 pb-1">
									<span class="text-[10.5px] font-semibold tracking-[0.12em] text-muted-foreground uppercase">
										{bucket.group}
									</span>
									{#if bucket.group === 'Recent' && recent.length > 0}
										<button
											type="button"
											onclick={() => {
												clearRecent();
												recent = [];
											}}
											class="text-[11px] font-medium text-muted-foreground transition-colors hover:text-foreground"
										>
											Clear
										</button>
									{/if}
								</div>

								<div class="space-y-0.5">
									{#each bucket.items as { entry, flatIdx } (entry.key)}
										{@const isSelected = flatIdx === activeIndex}
										{@const cfg = ENTITY_META[entry.entityType] ?? ENTITY_META.page}
										{@const Icon = bucket.group === 'Recent' ? History : cfg.icon}
										{@const titleParts = splitHighlight(entry.title, query)}
										<button
											bind:this={rowEls[entry.key]}
											type="button"
											onmouseenter={() => (activeIndex = flatIdx)}
											onclick={() => entry.action()}
											class="group flex w-full items-center gap-3 rounded-xl px-2.5 py-2 text-left transition-colors duration-100 {isSelected
												? 'bg-primary/[0.085] text-foreground ring-1 ring-inset ring-primary/25'
												: 'text-foreground hover:bg-muted/60'}"
										>
											<!-- Semantic Tinted Icon Badge -->
											<div
												class="flex h-8 w-8 shrink-0 items-center justify-center rounded-lg transition-transform duration-150 {cfg.tint} {isSelected
													? 'scale-[1.03]'
													: ''}"
											>
												<Icon class="h-4 w-4" aria-hidden="true" />
											</div>

											<!-- Primary Title & Subtitle -->
											<div class="min-w-0 flex-1">
												<div class="flex items-center gap-2">
													<span class="truncate text-[13.5px] font-semibold tracking-[-0.005em] text-foreground">
														{#each titleParts as part}
															{#if part.match}
																<mark class="rounded bg-primary/20 px-0.5 text-foreground">{part.text}</mark>
															{:else}
																{part.text}
															{/if}
														{/each}
													</span>
												</div>
												{#if entry.subtitle}
													<p class="truncate text-[11.5px] text-muted-foreground">
														{entry.subtitle}
													</p>
												{/if}
											</div>

											<!-- Right-Aligned Metadata & Status Badge -->
											<div class="flex shrink-0 items-center gap-2">
												{#if entry.meta}
													<span class="num-mono hidden text-xs font-semibold text-foreground sm:inline">
														{entry.meta}
													</span>
												{/if}
												{#if entry.badge}
													<span
														class="rounded-md border px-1.5 py-0.5 text-[10.5px] font-medium whitespace-nowrap {getBadgeTone(entry.badge)}"
													>
														{entry.badge}
													</span>
												{/if}
												<span
													class="flex h-6 w-6 items-center justify-center rounded-md transition-opacity {isSelected
														? 'bg-primary/12 text-primary opacity-100'
														: 'text-muted-foreground opacity-0 group-hover:opacity-60'}"
													aria-hidden="true"
												>
													{#if isSelected}
														<CornerDownLeft class="h-3.5 w-3.5" />
													{:else}
														<ArrowRight class="h-3.5 w-3.5" />
													{/if}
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
				class="flex flex-wrap items-center justify-between gap-2 border-t border-border/70 bg-muted/35 px-4 py-2 text-[11px] text-muted-foreground"
			>
				<div class="flex flex-wrap items-center gap-3">
					<span class="inline-flex items-center gap-1">
						<kbd class="rounded border border-border bg-card px-1 py-0.5 font-mono text-[10px]">↑↓</kbd>
						<span>Navigate</span>
					</span>
					<span class="inline-flex items-center gap-1">
						<kbd class="rounded border border-border bg-card px-1 py-0.5 font-mono text-[10px]">↵</kbd>
						<span>Open</span>
					</span>
					<span class="inline-flex items-center gap-1">
						<kbd class="rounded border border-border bg-card px-1.5 py-0.5 font-mono text-[10px]">Tab</kbd>
						<span>Filter</span>
					</span>
					<span class="hidden items-center gap-1 sm:inline-flex">
						<kbd class="rounded border border-border bg-card px-1.5 py-0.5 font-mono text-[10px]">Esc</kbd>
						<span>Close</span>
					</span>
				</div>

				<div class="font-mono text-[10.5px] text-muted-foreground">
					{#if query.trim()}
						{visibleEntries.length} {visibleEntries.length === 1 ? 'result' : 'results'}
					{:else}
						Global Search · Quantify
					{/if}
				</div>
			</div>
		</div>
	</div>
{/if}

<style>
	@media (prefers-reduced-motion: no-preference) {
		.spotlight-backdrop {
			animation: spotlightFade 140ms ease-out;
		}
		.spotlight-panel {
			animation: spotlightPop 170ms cubic-bezier(0.22, 1, 0.36, 1);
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
</style>
