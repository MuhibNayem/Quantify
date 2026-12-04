<script lang="ts">
	import {
		ChevronLeft,
		ChevronRight,
		ChevronsLeft,
		ChevronsRight
	} from 'lucide-svelte';
	import Select from '$lib/components/ui/select/select.svelte';

	let {
		page = 1,
		pageSize = 20,
		totalItems = 0,
		pageSizeOptions = [10, 20, 50, 100],
		loading = false,
		itemLabel = 'records',
		onPageChange,
		onPageSizeChange
	}: {
		page: number;
		pageSize: number;
		totalItems: number;
		pageSizeOptions?: number[];
		loading?: boolean;
		itemLabel?: string;
		onPageChange: (page: number) => void;
		onPageSizeChange?: (pageSize: number) => void;
	} = $props();

	let totalPages = $derived(Math.max(1, Math.ceil(totalItems / Math.max(1, pageSize))));
	let safePage = $derived(Math.min(Math.max(1, page), totalPages));
	let startItem = $derived(totalItems === 0 ? 0 : (safePage - 1) * pageSize + 1);
	let endItem = $derived(totalItems === 0 ? 0 : Math.min(safePage * pageSize, totalItems));

	let jumpInput = $state('');

	type PageToken = number | 'ellipsis-left' | 'ellipsis-right';

	let pageTokens = $derived.by<PageToken[]>(() => {
		if (totalPages <= 7) {
			return Array.from({ length: totalPages }, (_, i) => i + 1);
		}
		const tokens: PageToken[] = [1];
		const left = Math.max(2, safePage - 1);
		const right = Math.min(totalPages - 1, safePage + 1);

		if (left > 2) tokens.push('ellipsis-left');
		for (let p = left; p <= right; p++) {
			tokens.push(p);
		}
		if (right < totalPages - 1) tokens.push('ellipsis-right');
		tokens.push(totalPages);
		return tokens;
	});

	function goTo(target: number) {
		if (loading) return;
		const clamped = Math.min(Math.max(1, target), totalPages);
		if (clamped !== safePage) {
			onPageChange(clamped);
		}
	}

	let pageSizeSelectOptions = $derived(
		pageSizeOptions.map((opt) => ({ value: String(opt), label: String(opt) }))
	);

	function handlePageSizeSelect(raw: string) {
		const next = Number(raw);
		if (Number.isFinite(next) && next > 0 && onPageSizeChange) {
			onPageSizeChange(next);
		}
	}

	function handleJumpSubmit(event: SubmitEvent) {
		event.preventDefault();
		const parsed = Number.parseInt(jumpInput.trim(), 10);
		if (Number.isFinite(parsed)) {
			goTo(parsed);
		}
		jumpInput = '';
	}
</script>

<div
	class="flex flex-col gap-3 border-t border-border/70 bg-muted/20 px-4 py-3 text-xs sm:flex-row sm:items-center sm:justify-between"
>
	<!-- Range counter -->
	<div class="flex flex-wrap items-center gap-3 text-muted-foreground">
		<span class="tabular-nums">
			{#if totalItems === 0}
				Showing <strong class="font-semibold text-foreground">0</strong> {itemLabel}
			{:else}
				Showing
				<strong class="font-semibold text-foreground">{startItem}–{endItem}</strong>
				of
				<strong class="font-semibold text-foreground">{totalItems.toLocaleString()}</strong>
				{itemLabel}
			{/if}
		</span>

		{#if onPageSizeChange}
			<div class="inline-flex items-center gap-1.5">
				<span class="text-[11px] font-medium text-muted-foreground">Rows</span>
				<Select
					value={String(pageSize)}
					options={pageSizeSelectOptions}
					disabled={loading}
					class="w-auto"
					menuMinWidth={88}
					style="h-7 min-w-[3.75rem] gap-1.5 rounded-md px-2.5 text-xs font-medium tabular-nums"
					onchange={handlePageSizeSelect}
				/>
			</div>
		{/if}
	</div>

	<!-- Page buttons + optional direct jump -->
	<div class="flex flex-wrap items-center gap-2">
		<nav aria-label="Table pagination" class="flex items-center gap-1">
			<button
				type="button"
				onclick={() => goTo(1)}
				disabled={safePage <= 1 || loading}
				aria-label="First page"
				title="First page"
				class="inline-flex h-7 w-7 items-center justify-center rounded-md border border-border/80 bg-card text-muted-foreground transition hover:border-primary/35 hover:bg-muted/60 hover:text-foreground focus-visible:outline-2 focus-visible:outline-offset-1 focus-visible:outline-primary disabled:pointer-events-none disabled:opacity-40"
			>
				<ChevronsLeft class="h-3.5 w-3.5" aria-hidden="true" />
			</button>

			<button
				type="button"
				onclick={() => goTo(safePage - 1)}
				disabled={safePage <= 1 || loading}
				aria-label="Previous page"
				title="Previous page"
				class="inline-flex h-7 items-center gap-1 rounded-md border border-border/80 bg-card px-2 font-medium text-muted-foreground transition hover:border-primary/35 hover:bg-muted/60 hover:text-foreground focus-visible:outline-2 focus-visible:outline-offset-1 focus-visible:outline-primary disabled:pointer-events-none disabled:opacity-40"
			>
				<ChevronLeft class="h-3.5 w-3.5" aria-hidden="true" />
				<span class="hidden sm:inline">Prev</span>
			</button>

			<div class="flex items-center gap-1">
				{#each pageTokens as token (token)}
					{#if typeof token === 'number'}
						<button
							type="button"
							onclick={() => goTo(token)}
							disabled={loading}
							aria-current={token === safePage ? 'page' : undefined}
							aria-label={`Page ${token}`}
							class="inline-flex h-7 min-w-7 items-center justify-center rounded-md px-2 font-mono text-xs tabular-nums transition focus-visible:outline-2 focus-visible:outline-offset-1 focus-visible:outline-primary {token ===
							safePage
								? 'border border-primary bg-primary font-semibold text-primary-foreground shadow-xs'
								: 'border border-transparent text-muted-foreground hover:border-border hover:bg-card hover:text-foreground'}"
						>
							{token}
						</button>
					{:else}
						<span
							aria-hidden="true"
							class="inline-flex h-7 w-6 select-none items-center justify-center text-muted-foreground/70"
						>
							&hellip;
						</span>
					{/if}
				{/each}
			</div>

			<button
				type="button"
				onclick={() => goTo(safePage + 1)}
				disabled={safePage >= totalPages || loading}
				aria-label="Next page"
				title="Next page"
				class="inline-flex h-7 items-center gap-1 rounded-md border border-border/80 bg-card px-2 font-medium text-muted-foreground transition hover:border-primary/35 hover:bg-muted/60 hover:text-foreground focus-visible:outline-2 focus-visible:outline-offset-1 focus-visible:outline-primary disabled:pointer-events-none disabled:opacity-40"
			>
				<span class="hidden sm:inline">Next</span>
				<ChevronRight class="h-3.5 w-3.5" aria-hidden="true" />
			</button>

			<button
				type="button"
				onclick={() => goTo(totalPages)}
				disabled={safePage >= totalPages || loading}
				aria-label="Last page"
				title="Last page"
				class="inline-flex h-7 w-7 items-center justify-center rounded-md border border-border/80 bg-card text-muted-foreground transition hover:border-primary/35 hover:bg-muted/60 hover:text-foreground focus-visible:outline-2 focus-visible:outline-offset-1 focus-visible:outline-primary disabled:pointer-events-none disabled:opacity-40"
			>
				<ChevronsRight class="h-3.5 w-3.5" aria-hidden="true" />
			</button>
		</nav>

		{#if totalPages > 7}
			<form onsubmit={handleJumpSubmit} class="hidden items-center gap-1.5 md:inline-flex">
				<span class="text-[11px] text-muted-foreground">Go to</span>
				<input
					type="number"
					min="1"
					max={totalPages}
					bind:value={jumpInput}
					placeholder={String(safePage)}
					aria-label="Jump to page number"
					class="h-7 w-13 rounded-md border border-border bg-card px-2 text-center font-mono text-xs tabular-nums text-foreground outline-none transition focus-visible:border-primary focus-visible:ring-2 focus-visible:ring-primary/20"
				/>
			</form>
		{/if}
	</div>
</div>
