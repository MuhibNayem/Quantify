<script lang="ts">
	import { onMount, type Snippet } from 'svelte';
	import '../app.css';
	import { ModeWatcher } from 'mode-watcher';
	import { Toaster } from '$lib/components/ui/sonner';
	import Sidebar from '$lib/components/layout/Sidebar.svelte';
	import Topbar from '$lib/components/layout/Topbar.svelte';
	import CommandPalette from '$lib/components/command-palette.svelte';
	import Onboarding from '$lib/components/onboarding.svelte';
	import OfflineBanner from '$lib/components/offline-banner.svelte';
	import { page } from '$app/stores';
	import { auth } from '$lib/stores/auth';
	import { settings } from '$lib/stores/settings';
	import { navSections, flattenNavLinks, isNavRouteActive } from '$lib/constants/navigation';

	const { data, children } = $props<{
		data: { user: { Username?: string; Role?: string } | null };
		children?: Snippet;
	}>();

	onMount(() => {
		if (!import.meta.env.DEV && 'serviceWorker' in navigator) {
			navigator.serviceWorker.register('/sw.js').catch((error) => {
				console.error('Service worker registration failed', error);
			});
		}
	});

	const publicRoutes = ['/login', '/register', '/forgot-password', '/reset-password', '/mfa'];
	let sidebarOpen = $state(false);
	let paletteOpen = $state(false);
	let onboardingOpen = $state(false);
	let onboardingRef = $state<Onboarding | null>(null);
	const isPublicRoute = $derived(publicRoutes.includes($page.url.pathname));
	const authState = $derived($auth);

	const extraTitles: Record<string, string> = {
		'/login': 'Sign In',
		'/register': 'Create Account',
		'/forgot-password': 'Forgot Password',
		'/reset-password': 'Reset Password',
		'/mfa': 'Two-Factor Verification',
		'/returns': 'Returns',
		'/products': 'Product Details',
		'/purchase-orders': 'Purchase Orders'
	};

	const pageTitle = $derived.by(() => {
		const pathname = $page.url.pathname;
		const brandName =
			$settings.business_name && $settings.business_name !== 'Quantify Business'
				? $settings.business_name
				: 'Quantify';
		const navMatch = flattenNavLinks(navSections).find((item) =>
			isNavRouteActive(item.href, pathname, $page.url.search, item.exact, item.defaultForPath)
		);
		if (navMatch) return `${navMatch.label} — ${brandName}`;
		const extraKey = Object.keys(extraTitles).find((k) => pathname.startsWith(k));
		if (extraKey) return `${extraTitles[extraKey]} — ${brandName}`;
		return brandName;
	});

	function isTyping(el: EventTarget | null): boolean {
		return el instanceof HTMLElement && ['INPUT', 'TEXTAREA', 'SELECT'].includes(el.tagName);
	}

	function handleGlobalKeydown(e: KeyboardEvent) {
		if ((e.metaKey || e.ctrlKey) && e.key === 'k') {
			e.preventDefault();
			paletteOpen = !paletteOpen;
		}
		if (e.key === '/' && !isTyping(e.target)) {
			e.preventDefault();
			document.querySelector<HTMLElement>('[data-search-input]')?.focus();
		}
		if (e.key === 'Escape') paletteOpen = false;
	}

	let sessionVerified = false;

	$effect(() => {
		if (authState.user) {
			settings.load();
			// Validate the httpOnly cookie session once per page load and
			// refresh identity/permissions if the server disagrees.
			if (!sessionVerified) {
				sessionVerified = true;
				auth.verify();
			}
			if (onboardingRef?.shouldShow()) {
				onboardingOpen = true;
			}
		}
	});
</script>

<svelte:head>
	<title>{pageTitle}</title>
</svelte:head>

<ModeWatcher />
<OfflineBanner />
<svelte:window onkeydown={handleGlobalKeydown} />
<CommandPalette bind:open={paletteOpen} />
<Onboarding bind:this={onboardingRef} bind:open={onboardingOpen} />

{#if isPublicRoute}
	{@render children?.()}
{:else}
	<a href="#main-content" class="skip-link">Skip to main content</a>

	<!-- Fixed Height Layout -->
	<div class="app-canvas relative z-0 flex h-screen overflow-hidden text-foreground">
		<!-- Sidebar (fixed height, non-scrolling page) -->
		<Sidebar bind:open={sidebarOpen} user={authState.user ?? data?.user} />

		<!-- Mobile overlay -->
		{#if sidebarOpen}
			<div
				class="fixed inset-0 z-30 bg-foreground/20 backdrop-blur-sm lg:hidden"
				onclick={() => (sidebarOpen = false)}
			></div>
		{/if}

		<!-- Main Section (scrolls independently) -->
		<div class="flex h-full min-w-0 flex-1 flex-col overflow-hidden">
			<Topbar
				user={authState.user ?? data?.user}
				onToggleSidebar={() => (sidebarOpen = !sidebarOpen)}
			/>

			<main
				id="main-content"
				class="custom-scrollbar flex-1 overflow-y-auto scroll-smooth px-3 pt-4 pb-16 sm:px-6 sm:pt-6 lg:px-8 xl:px-12"
			>
				{@render children?.()}
			</main>
		</div>
	</div>
{/if}

<div aria-live="polite" aria-atomic="true">
	<Toaster />
</div>

<style lang="postcss">
	.skip-link {
		position: absolute;
		top: -100%;
		left: 1rem;
		z-index: 9999;
		padding: 0.75rem 1.5rem;
		border-radius: 0 0 var(--radius) var(--radius);
		background: hsl(var(--primary));
		color: hsl(var(--primary-foreground));
		font-weight: 600;
		text-decoration: none;
		transition: top 0.2s ease;
	}

	.skip-link:focus {
		top: 0;
	}

	/* Layout improvements */
	html,
	body {
		height: 100%;
		overflow: hidden; /* Prevent body scroll */
	}

	main {
		scrollbar-width: thin;
		scrollbar-color: hsl(var(--muted-foreground) / 0.25) transparent;
	}

	main::-webkit-scrollbar {
		width: 6px;
	}

	main::-webkit-scrollbar-thumb {
		background: hsl(var(--muted-foreground) / 0.22);
		border-radius: 3px;
	}
	main::-webkit-scrollbar-thumb:hover {
		background: hsl(var(--muted-foreground) / 0.4);
	}

	/* Responsive adjustments */
	@media (max-width: 1024px) {
		main {
			padding-left: 1.5rem !important;
			padding-right: 1.5rem !important;
		}
	}

	@media (max-width: 768px) {
		main {
			padding: 1rem !important;
			padding-bottom: 4rem;
		}
		.flex.h-screen {
			flex-direction: column;
			height: 100vh;
		}
	}

	@media (max-width: 480px) {
		main {
			padding: 0.75rem !important;
		}
	}
</style>
