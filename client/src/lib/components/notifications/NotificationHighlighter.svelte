<script lang="ts">
	import { untrack } from 'svelte';
	import { page } from '$app/stores';
	import { Sparkles, X } from 'lucide-svelte';

	let bannerVisible = $state(false);
	let bannerLabel = $state('');
	let hasActiveTarget = $state(false);

	// Non-reactive DOM handles so updating them never re-triggers $effect.
	let activeEl: HTMLElement | null = null;
	let cleanupTimer: ReturnType<typeof setTimeout> | null = null;
	let observer: MutationObserver | null = null;
	let observerTimeout: ReturnType<typeof setTimeout> | null = null;

	function clearCurrentHighlight() {
		if (cleanupTimer) {
			clearTimeout(cleanupTimer);
			cleanupTimer = null;
		}
		if (observer) {
			observer.disconnect();
			observer = null;
		}
		if (observerTimeout) {
			clearTimeout(observerTimeout);
			observerTimeout = null;
		}
		if (activeEl) {
			activeEl.classList.remove('notify-highlight');
			activeEl.removeAttribute('data-notify-highlighted');
			activeEl = null;
		}
		hasActiveTarget = false;
		bannerVisible = false;
	}

	function findTargetElement(candidates: string[]): HTMLElement | null {
		for (const raw of candidates) {
			const val = raw.trim();
			if (!val) continue;
			const escaped =
				typeof CSS !== 'undefined' && typeof CSS.escape === 'function'
					? CSS.escape(val)
					: val.replace(/"/g, '\\"');
			const match = document.querySelector<HTMLElement>(
				`[data-highlight-id="${escaped}"], [data-row-key="${escaped}"], [data-sku="${escaped}"]`
			);
			if (match) return match;
		}
		return null;
	}

	function applyHighlight(el: HTMLElement, label: string) {
		if (observer) {
			observer.disconnect();
			observer = null;
		}
		if (observerTimeout) {
			clearTimeout(observerTimeout);
			observerTimeout = null;
		}
		activeEl = el;
		hasActiveTarget = true;
		el.classList.remove('notify-highlight');
		void el.offsetWidth;
		el.classList.add('notify-highlight');
		el.setAttribute('data-notify-highlighted', 'true');

		const prefersReduced =
			typeof window !== 'undefined' &&
			window.matchMedia('(prefers-reduced-motion: reduce)').matches;
		el.scrollIntoView({
			behavior: prefersReduced ? 'auto' : 'smooth',
			block: 'center',
			inline: 'nearest'
		});

		bannerLabel = label;
		bannerVisible = true;

		if (typeof window !== 'undefined') {
			const url = new URL(window.location.href);
			if (url.searchParams.has('highlight')) {
				url.searchParams.delete('highlight');
				window.history.replaceState(window.history.state, '', url.toString());
			}
		}

		cleanupTimer = setTimeout(() => {
			if (activeEl === el) {
				el.classList.remove('notify-highlight');
				el.removeAttribute('data-notify-highlighted');
				activeEl = null;
				hasActiveTarget = false;
			}
			bannerVisible = false;
		}, 5200);
	}

	$effect(() => {
		if (typeof document === 'undefined') return;
		const searchStr = $page.url.search;
		const params = new URLSearchParams(searchStr);
		const highlight = params.get('highlight');
		const batchId = params.get('batchId');
		const alertId = params.get('alert');
		const returnId = params.get('return');
		const jobId = params.get('job');
		const poId = params.get('po');

		const candidates = [highlight, batchId, returnId, jobId, poId, alertId].filter(
			(v): v is string => Boolean(v && v.trim())
		);
		if (candidates.length === 0) return;

		untrack(() => {
			clearCurrentHighlight();

			const label = highlight
				? `Item #${highlight}`
				: batchId
					? `Batch #${batchId}`
					: returnId
						? `Return #${returnId}`
						: jobId
							? `Job #${jobId}`
							: poId
								? `PO #${poId}`
								: `Alert #${alertId}`;

			const immediate = findTargetElement(candidates);
			if (immediate) {
				applyHighlight(immediate, label);
				return;
			}

			observer = new MutationObserver(() => {
				const found = findTargetElement(candidates);
				if (found) {
					applyHighlight(found, label);
				}
			});
			observer.observe(document.body, { childList: true, subtree: true });

			observerTimeout = setTimeout(() => {
				if (observer) {
					observer.disconnect();
					observer = null;
				}
			}, 5000);
		});

		return () => {
			if (observer) {
				observer.disconnect();
				observer = null;
			}
			if (observerTimeout) {
				clearTimeout(observerTimeout);
				observerTimeout = null;
			}
		};
	});
</script>

{#if bannerVisible}
	<div
		role="status"
		aria-live="polite"
		class="fixed bottom-5 left-1/2 z-[90] flex -translate-x-1/2 items-center gap-2.5 rounded-full border border-primary/30 bg-card px-4 py-2 text-xs font-medium text-foreground shadow-[0_12px_36px_-8px_rgba(15,23,42,0.28)]"
	>
		<span class="flex h-5 w-5 items-center justify-center rounded-full bg-primary/15 text-primary">
			<Sparkles class="h-3 w-3" />
		</span>
		<span>
			Highlighted from notification:
			<strong class="font-semibold text-primary">{bannerLabel}</strong>
		</span>
		{#if hasActiveTarget}
			<button
				type="button"
				onclick={() => activeEl?.scrollIntoView({ behavior: 'smooth', block: 'center' })}
				class="rounded-md bg-primary/10 px-2 py-0.5 text-[11px] font-semibold text-primary hover:bg-primary/20"
			>
				Focus
			</button>
		{/if}
		<button
			type="button"
			aria-label="Dismiss highlight"
			onclick={clearCurrentHighlight}
			class="rounded-full p-0.5 text-muted-foreground hover:bg-muted hover:text-foreground"
		>
			<X class="h-3.5 w-3.5" />
		</button>
	</div>
{/if}
