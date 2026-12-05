<script lang="ts">
	import { fade } from 'svelte/transition';
	import { Button } from '$lib/components/ui/button';
	import { cn } from '$lib/utils';
	import type { Component } from 'svelte';

	interface Tab {
		value: string;
		label: string;
		icon?: Component<any>;
	}

	let {
		tabs,
		value = $bindable(),
		onChange,
		class: className
	} = $props<{
		tabs: Tab[];
		value: string;
		onChange?: (value: string) => void;
		class?: string;
	}>();
</script>

<div
	role="tablist"
	class={cn(
		'glass-pill inline-flex max-w-full items-center gap-1 overflow-x-auto rounded-xl p-1 whitespace-nowrap [scrollbar-width:none] [&::-webkit-scrollbar]:hidden',
		className
	)}
>
	{#each tabs as tab (tab.value)}
		<div class="relative flex shrink-0 items-center">
			<Button
				size="sm"
				variant="ghost"
				role="tab"
				aria-selected={value === tab.value}
				onclick={() => {
					value = tab.value;
					onChange?.(tab.value);
				}}
				class={cn(
					'relative isolate h-8.5 shrink-0 rounded-lg border border-transparent px-3 py-1.5 text-xs font-medium whitespace-nowrap transition-colors duration-200 sm:text-sm',
					value === tab.value
						? 'text-foreground'
						: 'text-muted-foreground hover:text-foreground'
				)}
			>
				{#if value === tab.value}
					<div
						class="segmented-pill absolute inset-0 -z-10 rounded-lg border border-primary/15 shadow-xs"
						in:fade={{ duration: 180 }}
						out:fade={{ duration: 140 }}
					></div>
				{/if}
				{#if tab.icon}
					{@const Icon = tab.icon}
					<Icon size={15} class={cn('mr-1.5 shrink-0', value === tab.value && 'text-primary')} />
				{/if}
				<span>{tab.label}</span>
			</Button>
		</div>
	{/each}
</div>
