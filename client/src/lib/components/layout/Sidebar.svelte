<!-- client/src/lib/components/layout/Sidebar.svelte
     Enterprise sidebar: frosted glass chrome, logical collapsible submenus,
     semantic button/list disclosure (no <details>), aria-current="page",
     and intrinsic-size progressive animation. -->
<script lang="ts">
	import { onMount } from 'svelte';
	import {
		navSections,
		isNavRouteActive,
		type NavItem,
		type NavSubItem
	} from '$lib/constants/navigation';
	import { page } from '$app/stores';
	import { resolve } from '$app/paths';
	import { cn } from '$lib/utils';
	import { auth, checkUserPermission } from '$lib/stores/auth';
	import { LogOut, ChevronRight } from 'lucide-svelte';
	import BrandMark from '$lib/components/ui/BrandMark.svelte';
	import { settings } from '$lib/stores/settings';

	const STORAGE_KEY = 'quantify:sidebar:open-groups';

	let { user = null, open = $bindable(false) } = $props<{
		user?: { Username?: string; Role?: string | { Name?: string } } | null;
		open?: boolean;
	}>();

	function buildInitialExpanded(): Record<string, boolean> {
		const initial: Record<string, boolean> = {};
		for (const section of navSections) {
			for (const item of section.items) {
				if (item.children && item.children.length > 0) {
					initial[item.id] = Boolean(item.defaultOpen);
				}
			}
		}
		return initial;
	}

	let expandedGroups = $state<Record<string, boolean>>(buildInitialExpanded());
	let hydrated = $state(false);

	onMount(() => {
		try {
			const saved = window.localStorage.getItem(STORAGE_KEY);
			if (saved) {
				const parsed = JSON.parse(saved) as Record<string, boolean>;
				if (parsed && typeof parsed === 'object') {
					expandedGroups = { ...expandedGroups, ...parsed };
				}
			}
		} catch {
			// Ignore malformed or restricted storage
		}
		hydrated = true;
	});

	function persistExpanded(next: Record<string, boolean>) {
		if (typeof window === 'undefined') return;
		try {
			window.localStorage.setItem(STORAGE_KEY, JSON.stringify(next));
		} catch {
			// Ignore storage quota / privacy mode errors
		}
	}

	function toggleGroup(id: string) {
		const next = { ...expandedGroups, [id]: !expandedGroups[id] };
		expandedGroups = next;
		persistExpanded(next);
	}

	const handleLogout = async () => {
		await auth.logout();
		window.location.href = '/login';
	};

	const permissions = $derived($auth.permissions || []);

	function hasAccess(entry: { permission?: string; anyPermission?: string[] }): boolean {
		if (entry.anyPermission && entry.anyPermission.length > 0) {
			return entry.anyPermission.some((perm) =>
				checkUserPermission($auth.user, permissions, perm)
			);
		}
		if (!entry.permission) return true;
		return checkUserPermission($auth.user, permissions, entry.permission);
	}

	type FilteredNavItem = Omit<NavItem, 'children'> & {
		children?: NavSubItem[];
	};

	const filteredSections = $derived(
		navSections
			.map((section) => {
				const items: FilteredNavItem[] = [];
				for (const item of section.items) {
					if (item.children && item.children.length > 0) {
						if (!hasAccess(item)) continue;
						const visibleChildren = item.children.filter((child) => hasAccess(child));
						if (visibleChildren.length === 0) continue;
						items.push({ ...item, children: visibleChildren });
					} else if (item.href && hasAccess(item)) {
						items.push(item);
					}
				}
				return { ...section, items };
			})
			.filter((section) => section.items.length > 0)
	);

	function resolveHref(href: string): string {
		const [path, query] = href.split('?');
		const base = resolve(path as '/');
		return query ? `${base}?${query}` : base;
	}

	function groupHasActiveChild(item: FilteredNavItem, pathname: string, search: string): boolean {
		return Boolean(
			item.children?.some((child) =>
				isNavRouteActive(child.href, pathname, search, child.exact, child.defaultForPath)
			)
		);
	}

	// Automatically expand the submenu containing the active route on navigation.
	let lastLocationKey = '';
	$effect(() => {
		const pathname = $page.url.pathname;
		const search = $page.url.search;
		const locationKey = `${pathname}${search}`;
		if (!hydrated && locationKey === lastLocationKey) return;
		const shouldSync = locationKey !== lastLocationKey || hydrated;
		if (!shouldSync) return;
		lastLocationKey = locationKey;

		let changed = false;
		const next = { ...expandedGroups };
		for (const section of filteredSections) {
			for (const item of section.items) {
				if (item.children && groupHasActiveChild(item, pathname, search) && !next[item.id]) {
					next[item.id] = true;
					changed = true;
				}
			}
		}
		if (changed) {
			expandedGroups = next;
			persistExpanded(next);
		}
	});

	const roleName = $derived(
		user?.Role
			? (typeof user.Role === 'string' ? user.Role : user.Role.Name).toLowerCase()
			: 'role pending'
	);

	const userInitial = $derived(user?.Username ? user.Username.charAt(0).toUpperCase() : 'U');
	const userName = $derived(user?.Username ?? 'Pending approval');
</script>

<!-- Mobile overlay -->
{#if open}
	<button
		type="button"
		class="fixed inset-0 z-40 bg-slate-900/25 backdrop-blur-sm lg:hidden"
		onclick={() => (open = false)}
		aria-label="Close navigation"
	></button>
{/if}

<!-- Sidebar -->
<aside
	class={cn(
		'glass-chrome fixed inset-y-0 left-0 z-50 flex h-screen w-64 flex-col border-r border-border/70 transition-transform duration-300 ease-out xl:w-[264px]',
		open ? 'translate-x-0' : '-translate-x-full',
		'lg:static lg:z-auto lg:translate-x-0'
	)}
>
	<!-- Brand (exact h-16 match with Topbar for a continuous flush hairline) -->
	<div class="flex h-16 flex-shrink-0 items-center gap-3 border-b border-border/70 px-5">
		<BrandMark size={34} class="rounded-[10px] shadow-sm transition-transform hover:scale-[1.03]" />
		<div class="flex min-w-0 flex-col leading-none">
			<span class="truncate font-display text-[15.5px] font-semibold tracking-tight text-foreground">
				{$settings.business_name && $settings.business_name !== 'Quantify Business'
					? $settings.business_name
					: 'Quantify'}
			</span>
			<span
				class="mt-1 text-[0.6rem] font-semibold tracking-[0.16em] text-muted-foreground uppercase"
			>
				Commerce OS
			</span>
		</div>
	</div>

	<!-- Primary Navigation -->
	<nav class="flex flex-1 flex-col overflow-hidden" aria-label="Primary">
		<div class="custom-scrollbar flex-1 space-y-5 overflow-y-auto px-3 py-5">
			{#each filteredSections as section (section.title)}
				<div>
					<p class="px-3 overline">{section.title}</p>
					<ul class="mt-2 space-y-0.5">
						{#each section.items as item (item.id)}
							{#if item.children && item.children.length > 0}
								{@const isExpanded = Boolean(expandedGroups[item.id])}
								{@const hasActiveChild = groupHasActiveChild(
									item,
									$page.url.pathname,
									$page.url.search
								)}
								{@const submenuId = `sidebar-submenu-${item.id}`}
								<li>
									<button
										type="button"
										aria-expanded={isExpanded}
										aria-controls={submenuId}
										onclick={() => toggleGroup(item.id)}
										class={cn(
											'group relative flex w-full items-center gap-3 rounded-lg px-3 py-2 text-left text-[13.5px] transition-colors duration-150',
											hasActiveChild
												? 'bg-primary/[0.045] font-semibold text-foreground'
												: 'font-medium text-muted-foreground hover:bg-muted/70 hover:text-foreground'
										)}
									>
										<item.icon
											class={cn(
												'h-[16px] w-[16px] flex-shrink-0 transition-colors',
												hasActiveChild
													? 'text-primary'
													: 'text-muted-foreground/80 group-hover:text-foreground'
											)}
											aria-hidden="true"
										/>
										<span class="flex-1 truncate tracking-[-0.005em]">{item.label}</span>
										{#if hasActiveChild && !isExpanded}
											<span
												class="h-1.5 w-1.5 flex-shrink-0 rounded-full bg-primary"
												aria-hidden="true"
											></span>
										{/if}
										<ChevronRight
											class={cn(
												'sidebar-chevron h-3.5 w-3.5 flex-shrink-0 text-muted-foreground/70 group-hover:text-foreground',
												isExpanded && 'rotate-90 text-foreground/80'
											)}
											aria-hidden="true"
										/>
									</button>

									<ul
										id={submenuId}
										hidden={!isExpanded}
										class="sidebar-submenu mt-0.5 ml-[1.1875rem] border-l border-border/70 pl-3"
									>
										{#each item.children as child (child.href)}
											{@const childActive = isNavRouteActive(
												child.href,
												$page.url.pathname,
												$page.url.search,
												child.exact,
												child.defaultForPath
											)}
											<li class="py-[1px]">
												<a
													href={resolveHref(child.href)}
													aria-current={childActive ? 'page' : undefined}
													class={cn(
														'sidebar-sublink group relative flex items-center gap-2.5 rounded-lg px-2.5 py-2 text-[13px] transition-colors duration-150',
														childActive
															? 'bg-primary/[0.08] font-semibold text-primary'
															: 'text-muted-foreground hover:bg-muted/65 hover:text-foreground'
													)}
													onclick={() => (open = false)}
												>
													{#if childActive}
														<span
															class="sidebar-subrail absolute top-1/2 -left-[13px] h-4 w-[2px] -translate-y-1/2 rounded-full bg-primary"
															aria-hidden="true"
														></span>
													{/if}
													<span class="truncate tracking-[-0.005em]">{child.label}</span>
												</a>
											</li>
										{/each}
									</ul>
								</li>
							{:else if item.href}
								{@const active = isNavRouteActive(
									item.href,
									$page.url.pathname,
									$page.url.search,
									item.exact
								)}
								<li>
									<a
										href={resolveHref(item.href)}
										aria-current={active ? 'page' : undefined}
										class={cn(
											'sidebar-link group relative flex items-center gap-3 rounded-lg px-3 py-2 text-[13.5px] transition-colors duration-150',
											active
												? 'bg-primary/[0.075] font-semibold text-primary'
												: 'font-medium text-muted-foreground hover:bg-muted/70 hover:text-foreground'
										)}
										onclick={() => (open = false)}
									>
										{#if active}
											<span
												class="sidebar-rail absolute top-1/2 -left-3 h-5 w-[3px] -translate-y-1/2 rounded-r-full bg-primary"
												aria-hidden="true"
											></span>
										{/if}
										<item.icon
											class={cn(
												'h-[16px] w-[16px] flex-shrink-0 transition-colors',
												active
													? 'text-primary'
													: 'text-muted-foreground/80 group-hover:text-foreground'
											)}
											aria-hidden="true"
										/>
										<span class="truncate tracking-[-0.005em]">{item.label}</span>
									</a>
								</li>
							{/if}
						{/each}
					</ul>
				</div>
			{/each}
		</div>

		<!-- User -->
		<div class="border-t border-border/70 p-3">
			<div
				class="flex items-center gap-2.5 rounded-xl border border-border bg-muted/40 px-2.5 py-2.5"
			>
				<div
					class="flex h-9 w-9 flex-shrink-0 items-center justify-center rounded-full text-sm font-semibold text-white shadow-sm"
					style="background: var(--gradient-primary);"
				>
					{userInitial}
				</div>
				<div class="min-w-0 flex-1 leading-tight">
					<p class="truncate text-sm font-semibold tracking-[-0.005em] text-foreground">
						{userName}
					</p>
					<p class="truncate text-[11px] text-muted-foreground capitalize">{roleName}</p>
				</div>
				<button
					type="button"
					class="flex h-8 w-8 flex-shrink-0 items-center justify-center rounded-lg text-muted-foreground transition-colors hover:bg-card hover:text-foreground"
					onclick={handleLogout}
					aria-label="Sign out"
					title="Sign out"
				>
					<LogOut class="h-3.5 w-3.5" aria-hidden="true" />
				</button>
			</div>
		</div>
	</nav>
</aside>

<style>
	/* Progressive intrinsic-size submenu slide animation:
	   Gated behind @supports (interpolate-size: allow-keywords) and reduced-motion preference
	   so unsupported browsers keep clean native [hidden] toggle behavior. */
	@supports (interpolate-size: allow-keywords) {
		@media (prefers-reduced-motion: no-preference) {
			.sidebar-submenu {
				interpolate-size: allow-keywords;
				display: grid;
				block-size: auto;
				opacity: 1;
				clip-path: inset(-6px);
				transition:
					block-size 0.22s cubic-bezier(0.22, 1, 0.36, 1),
					opacity 0.18s ease,
					content-visibility 0.22s;
				transition-behavior: allow-discrete;
			}

			.sidebar-submenu[hidden] {
				block-size: 0;
				opacity: 0;
				margin-block-start: 0;
				content-visibility: hidden;
			}
		}
	}

	@media (prefers-reduced-motion: no-preference) {
		.sidebar-chevron {
			transition:
				transform 0.2s cubic-bezier(0.22, 1, 0.36, 1),
				color 0.15s ease;
		}
	}

	/* Ensure active page indicator stays legible in forced-colors (High Contrast) mode */
	@media (forced-colors: active) {
		.sidebar-link[aria-current='page'],
		.sidebar-sublink[aria-current='page'] {
			outline: 1px solid Highlight;
		}
		.sidebar-rail,
		.sidebar-subrail {
			background-color: Highlight;
		}
	}
</style>
