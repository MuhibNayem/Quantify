<!-- A titled group of settings rows. -->
<script lang="ts">
	import type { ComponentType, Snippet } from 'svelte';

	let {
		title,
		description = '',
		icon,
		actions,
		children
	}: {
		title: string;
		description?: string;
		icon?: ComponentType;
		actions?: Snippet;
		children: Snippet;
	} = $props();
</script>

<section class="sc panel">
	<header class="sc-head">
		<div class="flex min-w-0 items-start gap-3">
			{#if icon}
				{@const Icon = icon as any}
				<span class="sc-icon" aria-hidden="true"><Icon class="h-[18px] w-[18px]" /></span>
			{/if}
			<div class="min-w-0">
				<h2 class="section-title">{title}</h2>
				{#if description}<p class="mt-0.5 text-sm text-muted-foreground">{description}</p>{/if}
			</div>
		</div>
		{#if actions}<div class="flex shrink-0 items-center gap-2">{@render actions()}</div>{/if}
	</header>
	<div class="sc-body">{@render children()}</div>
</section>

<style>
	.sc {
		overflow: hidden;
	}
	.sc-head {
		display: flex;
		align-items: flex-start;
		justify-content: space-between;
		gap: 1rem;
		padding: 1.125rem 1.5rem;
		border-bottom: 1px solid hsl(var(--border) / 0.6);
		background: linear-gradient(180deg, hsl(var(--muted) / 0.35), transparent);
	}
	.sc-icon {
		display: grid;
		place-items: center;
		width: 2.25rem;
		height: 2.25rem;
		flex: none;
		border-radius: var(--radius-md);
		color: hsl(var(--primary));
		background: hsl(var(--primary) / 0.1);
		box-shadow: inset 0 0 0 1px hsl(var(--primary) / 0.15);
	}
	@media (max-width: 767px) {
		.sc-head {
			padding: 1rem 1.125rem;
			flex-wrap: wrap;
		}
	}
</style>
