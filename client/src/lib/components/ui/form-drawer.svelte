<script lang="ts">
	import type { ComponentType, Snippet } from 'svelte';
	import * as Sheet from '$lib/components/ui/sheet';
	import { cn } from '$lib/utils';

	type DrawerSize = 'sm' | 'md' | 'lg' | 'xl';

	let {
		open = $bindable(false),
		title,
		subtitle = '',
		overline = '',
		icon,
		size = 'md',
		onOpenChange,
		children,
		footer
	}: {
		open?: boolean;
		title: string;
		subtitle?: string;
		overline?: string;
		icon?: ComponentType;
		size?: DrawerSize;
		onOpenChange?: (open: boolean) => void;
		children: Snippet;
		footer?: Snippet;
	} = $props();

	const widthClass = $derived(
		size === 'sm'
			? 'sm:max-w-md'
			: size === 'lg'
				? 'sm:max-w-xl'
				: size === 'xl'
					? 'sm:max-w-2xl'
					: 'sm:max-w-lg'
	);
</script>

<Sheet.Root bind:open {onOpenChange}>
	<Sheet.Content
		side="right"
		class={cn(
			'glass-float flex h-full w-full flex-col gap-0 overflow-hidden rounded-none border-l border-border/75 p-0 shadow-2xl sm:rounded-l-2xl',
			widthClass
		)}
	>
		<!-- Sticky Frosted Header -->
		<header class="shrink-0 border-b border-border/70 bg-muted/30 px-6 py-5 pr-12">
			<div class="flex items-start gap-3.5">
				{#if icon}
					{@const Icon = icon as any}
					<span
						class="mt-0.5 flex h-10 w-10 shrink-0 items-center justify-center rounded-xl border border-primary/20 bg-primary/12 text-primary shadow-xs"
						aria-hidden="true"
					>
						<Icon class="h-5 w-5" />
					</span>
				{/if}
				<div class="min-w-0 flex-1 space-y-1">
					{#if overline}
						<p class="overline">{overline}</p>
					{/if}
					<Sheet.Title class="font-display text-lg font-semibold tracking-tight text-foreground">
						{title}
					</Sheet.Title>
					{#if subtitle}
						<Sheet.Description class="text-sm leading-snug text-muted-foreground">
							{subtitle}
						</Sheet.Description>
					{/if}
				</div>
			</div>
		</header>

		<!-- Scrollable Form Body -->
		<div class="custom-scrollbar flex-1 overflow-y-auto overscroll-contain px-6 py-5">
			{@render children()}
		</div>

		<!-- Sticky Action Footer -->
		{#if footer}
			<footer
				class="shrink-0 border-t border-border/70 bg-muted/35 px-6 py-4 backdrop-blur-md"
			>
				{@render footer()}
			</footer>
		{/if}
	</Sheet.Content>
</Sheet.Root>
