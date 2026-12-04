<script lang="ts">
	import {
		Search,
		Sun,
		Moon,
		Rows2,
		Rows3,
		RefreshCcw,
		Menu
	} from 'lucide-svelte';
	import { toggleMode } from 'mode-watcher';
	import NotificationBell from '$lib/components/notifications/NotificationBell.svelte';
	import { density } from '$lib/stores/density';

	const { user = null, onToggleSidebar, onOpenSearch } = $props<{
		user?: { Username?: string } | null;
		onToggleSidebar?: () => void;
		onOpenSearch?: () => void;
	}>();
</script>

<header
	class="glass-chrome sticky top-0 z-40 flex h-16 shrink-0 items-center justify-between gap-3 border-b border-border/70 px-4 sm:px-6 lg:px-8"
>
	<div class="flex min-w-0 flex-1 items-center gap-3">
		{#if onToggleSidebar}
			<button
				type="button"
				onclick={onToggleSidebar}
				aria-label="Toggle navigation"
				class="glass-pill flex h-9 w-9 shrink-0 items-center justify-center rounded-xl text-foreground transition-transform hover:scale-105 lg:hidden"
			>
				<Menu class="h-4 w-4" aria-hidden="true" />
			</button>
		{/if}

		<!-- Unified Global Search Trigger (opens Spotlight Command & Search Modal) -->
		<button
			type="button"
			data-search-trigger
			onclick={() => onOpenSearch?.()}
			aria-label="Open global search (Command K)"
			class="group hidden h-9 w-full max-w-md items-center gap-2.5 rounded-xl border border-border/80 bg-card/75 px-3 text-left text-sm text-muted-foreground shadow-2xs backdrop-blur-md transition-all duration-150 hover:border-primary/40 hover:bg-card hover:text-foreground hover:shadow-sm focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-primary sm:flex"
		>
			<Search
				class="h-3.5 w-3.5 shrink-0 text-muted-foreground transition-colors group-hover:text-primary"
				aria-hidden="true"
			/>
			<span class="min-w-0 flex-1 truncate text-[13px]">
				Search products, orders, customers, POs…
			</span>
			<kbd
				class="inline-flex shrink-0 items-center gap-0.5 rounded-md border border-border/80 bg-muted/70 px-1.5 py-0.5 font-mono text-[10px] font-medium text-muted-foreground transition-colors group-hover:border-primary/30 group-hover:text-foreground"
			>
				⌘K
			</kbd>
		</button>
	</div>

	<!-- Right Actions (flush with main content right rail) -->
	<div class="flex shrink-0 items-center gap-1">
		<button
			type="button"
			onclick={() => onOpenSearch?.()}
			aria-label="Global search"
			title="Search (⌘K)"
			class="flex h-9 w-9 items-center justify-center rounded-xl text-muted-foreground transition-colors hover:bg-muted hover:text-foreground sm:hidden"
		>
			<Search class="h-4 w-4" aria-hidden="true" />
		</button>

		<button
			type="button"
			class="hidden h-9 w-9 items-center justify-center rounded-xl text-muted-foreground transition-colors hover:bg-muted hover:text-foreground sm:flex"
			onclick={() => window.location.reload()}
			aria-label="Refresh data"
			title="Refresh"
		>
			<RefreshCcw class="h-3.5 w-3.5" aria-hidden="true" />
		</button>

		<button
			type="button"
			class="hidden h-9 w-9 items-center justify-center rounded-xl text-muted-foreground transition-colors hover:bg-muted hover:text-foreground sm:flex"
			onclick={() => density.toggle()}
			aria-label="Toggle table density"
			title="Toggle density"
		>
			{#if $density === 'comfortable'}
				<Rows3 class="h-3.5 w-3.5" aria-hidden="true" />
			{:else}
				<Rows2 class="h-3.5 w-3.5" aria-hidden="true" />
			{/if}
		</button>

		<button
			type="button"
			class="flex h-9 w-9 items-center justify-center rounded-xl text-muted-foreground transition-colors hover:bg-muted hover:text-foreground"
			onclick={toggleMode}
			aria-label="Toggle dark mode"
			title="Toggle theme"
		>
			<Sun class="h-3.5 w-3.5 dark:hidden" aria-hidden="true" />
			<Moon class="hidden h-3.5 w-3.5 dark:block" aria-hidden="true" />
		</button>

		<NotificationBell />

		<!-- User Pill -->
		<div
			class="ml-1.5 flex h-9 items-center gap-2 rounded-full border border-border/80 bg-muted/40 py-0.5 pr-3 pl-1"
		>
			<div
				class="flex h-7 w-7 items-center justify-center rounded-full text-[11px] font-semibold text-white shadow-sm"
				style="background: var(--gradient-clay);"
			>
				{user?.Username?.slice(0, 2)?.toUpperCase() ?? '??'}
			</div>
			<div class="hidden leading-tight md:block">
				<p class="text-[13px] font-medium tracking-[-0.005em] text-foreground">
					{user?.Username ?? 'Guest'}
				</p>
				<p class="flex items-center gap-1 text-[10.5px] text-muted-foreground">
					<span class="live-dot" style="width:5px;height:5px"></span> Online
				</p>
			</div>
		</div>
	</div>
</header>
