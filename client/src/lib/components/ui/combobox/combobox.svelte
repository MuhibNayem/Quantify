<script lang="ts">
	import Check from 'lucide-svelte/icons/check';
	import ChevronsUpDown from 'lucide-svelte/icons/chevrons-up-down';
	import {
		Command,
		CommandEmpty,
		CommandGroup,
		CommandInput,
		CommandItem,
		CommandList
	} from '$lib/components/ui/command';
	import { Popover, PopoverContent, PopoverTrigger } from '$lib/components/ui/popover';
	import { buttonVariants } from '$lib/components/ui/button';
	import { cn } from '$lib/utils';

	let {
		items = [],
		value = $bindable(''),
		placeholder = 'Select item...',
		class: className = '',
		className: legacyClassName = ''
	}: {
		items?: { value: string; label: string }[];
		value?: string;
		placeholder?: string;
		class?: string;
		className?: string;
	} = $props();

	let open = $state(false);
	const resolvedClass = $derived(cn('w-full justify-between', className, legacyClassName));
</script>

<Popover bind:open>
	<PopoverTrigger
		role="combobox"
		aria-expanded={open}
		class={cn(buttonVariants({ variant: 'outline' }), resolvedClass)}
	>
		<span class="truncate">
			{value ? (items.find((item) => String(item.value) === String(value))?.label ?? placeholder) : placeholder}
		</span>
		<ChevronsUpDown class="ml-2 h-4 w-4 shrink-0 opacity-50" />
	</PopoverTrigger>
	<PopoverContent class="z-[80] w-[var(--bits-popover-anchor-width,240px)] min-w-[200px] p-0">
		<Command>
			<CommandInput placeholder="Search item..." />
			<CommandEmpty>No item found.</CommandEmpty>
			<CommandList>
				<CommandGroup>
					{#each items as item (item.value)}
						<CommandItem
							value={item.label}
							onSelect={() => {
								value = item.value;
								open = false;
							}}
						>
							<Check class={cn('mr-2 h-4 w-4', String(value) !== String(item.value) && 'text-transparent')} />
							{item.label}
						</CommandItem>
					{/each}
				</CommandGroup>
			</CommandList>
		</Command>
	</PopoverContent>
</Popover>
