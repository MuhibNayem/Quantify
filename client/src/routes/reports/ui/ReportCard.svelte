<!-- Shell for one report: title, plain-language explanation, optional actions,
     and consistent loading / empty states. -->
<script lang="ts">
	import type { ComponentType, Snippet } from 'svelte';
	import { Info } from 'lucide-svelte';

	let {
		title,
		subtitle = '',
		icon,
		help = '',
		loading = false,
		empty = false,
		emptyText = 'Nothing to show for this period.',
		class: className = '',
		id,
		actions,
		children
	}: {
		title: string;
		subtitle?: string;
		icon?: ComponentType;
		help?: string;
		loading?: boolean;
		empty?: boolean;
		emptyText?: string;
		class?: string;
		id?: string;
		actions?: Snippet;
		children: Snippet;
	} = $props();
</script>

<section {id} class="rc panel {className}">
	<header class="rc-head">
		<div class="flex min-w-0 items-start gap-3">
			{#if icon}
				{@const Icon = icon as any}
				<span class="rc-icon" aria-hidden="true"><Icon class="h-4 w-4" /></span>
			{/if}
			<div class="min-w-0">
				<h2 class="flex items-center gap-1.5 text-[0.9375rem] font-semibold text-foreground">
					{title}
					{#if help}
						<span class="rc-help" title={help} aria-label={help} role="img"><Info class="h-3.5 w-3.5" /></span>
					{/if}
				</h2>
				{#if subtitle}<p class="mt-0.5 text-xs text-muted-foreground">{subtitle}</p>{/if}
			</div>
		</div>
		{#if actions}<div class="flex shrink-0 items-center gap-2">{@render actions()}</div>{/if}
	</header>
	<div class="rc-body">
		{#if loading}
			<div class="space-y-2.5 p-5" aria-busy="true">
				{#each [0, 1, 2, 3] as i (i)}<div class="h-7 animate-pulse rounded-md bg-muted/70" style="width:{92 - i * 14}%"></div>{/each}
			</div>
		{:else if empty}
			<p class="rc-empty">{emptyText}</p>
		{:else}
			{@render children()}
		{/if}
	</div>
</section>

<style>
	.rc {
		display: flex;
		flex-direction: column;
		min-width: 0;
		overflow: hidden;
	}
	.rc-head {
		display: flex;
		align-items: flex-start;
		justify-content: space-between;
		gap: 1rem;
		padding: 1rem 1.25rem 0.875rem;
		border-bottom: 1px solid hsl(var(--border) / 0.6);
	}
	.rc-icon {
		display: grid;
		place-items: center;
		width: 2rem;
		height: 2rem;
		flex: none;
		border-radius: var(--radius-md);
		color: hsl(var(--primary));
		background: hsl(var(--primary) / 0.1);
	}
	.rc-help {
		display: inline-grid;
		color: hsl(var(--muted-foreground) / 0.8);
		cursor: help;
	}
	.rc-body {
		flex: 1;
		min-width: 0;
	}
	@media (max-width: 640px) {
		.rc-head {
			flex-wrap: wrap;
			padding: 0.875rem 1rem 0.75rem;
		}
	}
	.rc-empty {
		display: flex;
		align-items: center;
		justify-content: center;
		min-height: 9rem;
		padding: 1.5rem;
		font-size: 0.8125rem;
		text-align: center;
		color: hsl(var(--muted-foreground));
	}
</style>
