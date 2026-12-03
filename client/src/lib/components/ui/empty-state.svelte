<script lang="ts">
	import type { ComponentType } from 'svelte';
	import { Button } from '$lib/components/ui/button';
	import StateIllustration from '$lib/components/ui/StateIllustration.svelte';

	type IllustrationVariant =
		| 'empty-box'
		| 'analytics'
		| 'orders'
		| 'finance'
		| 'pos'
		| 'alerts'
		| 'users'
		| 'audit'
		| 'search';

	let {
		icon,
		illustration = 'empty-box',
		title,
		description = '',
		actionLabel = '',
		onAction
	}: {
		icon?: ComponentType;
		illustration?: IllustrationVariant;
		title: string;
		description?: string;
		actionLabel?: string;
		onAction?: () => void;
	} = $props();
</script>

<div class="flex flex-col items-center justify-center px-6 py-12 text-center">
	<div class="relative mb-3 flex items-center justify-center">
		<StateIllustration variant={illustration} size={112} />
		{#if icon}
			{@const Icon = icon as any}
			<div
				class="glass-pill absolute -right-1 bottom-1 flex h-8 w-8 items-center justify-center rounded-xl border border-primary/20 text-primary shadow-sm"
			>
				<Icon size={16} stroke-width={2} />
			</div>
		{/if}
	</div>
	<h3 class="font-display text-base font-semibold tracking-tight text-foreground">{title}</h3>
	{#if description}
		<p class="mt-1.5 max-w-sm text-sm leading-relaxed text-muted-foreground">{description}</p>
	{/if}
	{#if actionLabel && onAction}
		<Button onclick={onAction} size="sm" class="btn-soothe mt-4 rounded-lg px-4 font-medium">
			{actionLabel}
		</Button>
	{/if}
</div>
