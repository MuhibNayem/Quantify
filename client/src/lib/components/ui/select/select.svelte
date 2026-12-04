<script lang="ts">
	import { createEventDispatcher, tick } from 'svelte';
	import { Check, ChevronDown } from 'lucide-svelte';
	import { cn } from '$lib/utils';

	type SelectOption = {
		value: string | number;
		label: string;
	};

	let {
		value = $bindable(''),
		options = [],
		placeholder = 'Select an option',
		label = '',
		disabled = false,
		style = '',
		class: className = '',
		menuMinWidth = 160,
		onchange
	}: {
		value?: string | number;
		options?: SelectOption[];
		placeholder?: string;
		label?: string;
		disabled?: boolean;
		style?: string;
		class?: string;
		menuMinWidth?: number;
		onchange?: (value: string) => void;
	} = $props();

	const dispatch = createEventDispatcher<{ change: string }>();

	let isOpen = $state(false);
	let highlightedIndex = $state(-1);
	let selectRef: HTMLElement | null = null;
	let triggerRef: HTMLButtonElement | null = null;
	let menuRef = $state<HTMLUListElement | null>(null);

	let menuCoords = $state({
		top: undefined as number | undefined,
		bottom: undefined as number | undefined,
		left: 0,
		minWidth: 180,
		maxHeight: 260,
		placement: 'bottom' as 'bottom' | 'top'
	});

	const normalizedValue = $derived(value === null || value === undefined ? '' : String(value));
	const selectedOption = $derived(options.find((o) => String(o.value) === normalizedValue));
	const selectedLabel = $derived(selectedOption?.label || placeholder);
	const hasSelection = $derived(Boolean(selectedOption));

	function portal(node: HTMLElement) {
		document.body.appendChild(node);
		return {
			destroy() {
				node.remove();
			}
		};
	}

	function updatePosition() {
		if (!triggerRef || typeof window === 'undefined') return;
		const rect = triggerRef.getBoundingClientRect();
		const vw = window.innerWidth;
		const vh = window.innerHeight;
		const margin = 8;
		const gap = 6;

		const spaceBelow = Math.max(0, vh - rect.bottom - margin);
		const spaceAbove = Math.max(0, rect.top - margin);
		const openAbove = spaceBelow < 210 && spaceAbove > spaceBelow;
		const availHeight = openAbove ? spaceAbove - gap : spaceBelow - gap;
		const maxHeight = Math.max(120, Math.min(280, availHeight));

		const minWidth = Math.max(rect.width, menuMinWidth);
		const maxAllowedWidth = vw - margin * 2;
		const clampedLeft = Math.max(
			margin,
			Math.min(rect.left, vw - Math.min(minWidth, maxAllowedWidth) - margin)
		);

		menuCoords = {
			top: openAbove ? undefined : rect.bottom + gap,
			bottom: openAbove ? vh - rect.top + gap : undefined,
			left: clampedLeft,
			minWidth: Math.min(minWidth, maxAllowedWidth),
			maxHeight,
			placement: openAbove ? 'top' : 'bottom'
		};
	}

	async function openMenu() {
		if (disabled) return;
		isOpen = true;
		const idx = options.findIndex((o) => String(o.value) === normalizedValue);
		highlightedIndex = idx >= 0 ? idx : options.length > 0 ? 0 : -1;
		await tick();
		updatePosition();
	}

	function closeMenu() {
		isOpen = false;
		highlightedIndex = -1;
	}

	const toggleDropdown = () => {
		if (disabled) return;
		if (isOpen) {
			closeMenu();
		} else {
			void openMenu();
		}
	};

	const selectOption = (optionValue: string | number) => {
		const strVal = String(optionValue);
		value = strVal;
		closeMenu();
		onchange?.(strVal);
		dispatch('change', strVal);
		triggerRef?.focus();
	};

	function handleKeydown(e: KeyboardEvent) {
		if (disabled) return;
		if (!isOpen) {
			if (e.key === 'ArrowDown' || e.key === 'ArrowUp' || e.key === 'Enter' || e.key === ' ') {
				e.preventDefault();
				void openMenu();
			}
			return;
		}
		if (e.key === 'Escape') {
			e.preventDefault();
			closeMenu();
			triggerRef?.focus();
		} else if (e.key === 'ArrowDown') {
			e.preventDefault();
			if (options.length > 0) {
				highlightedIndex = (highlightedIndex + 1) % options.length;
			}
		} else if (e.key === 'ArrowUp') {
			e.preventDefault();
			if (options.length > 0) {
				highlightedIndex = (highlightedIndex - 1 + options.length) % options.length;
			}
		} else if (e.key === 'Enter' || e.key === ' ') {
			e.preventDefault();
			if (highlightedIndex >= 0 && highlightedIndex < options.length) {
				selectOption(options[highlightedIndex].value);
			}
		} else if (e.key === 'Tab') {
			closeMenu();
		}
	}

	$effect(() => {
		if (!isOpen || typeof window === 'undefined') return;
		const handleOutside = (event: MouseEvent) => {
			const target = event.target as Node | null;
			if (
				target &&
				selectRef &&
				!selectRef.contains(target) &&
				(!menuRef || !menuRef.contains(target))
			) {
				closeMenu();
			}
		};
		const handleReposition = () => updatePosition();
		window.addEventListener('mousedown', handleOutside);
		window.addEventListener('scroll', handleReposition, true);
		window.addEventListener('resize', handleReposition);
		return () => {
			window.removeEventListener('mousedown', handleOutside);
			window.removeEventListener('scroll', handleReposition, true);
			window.removeEventListener('resize', handleReposition);
		};
	});
</script>

<div class={cn('relative w-full min-w-0', className)} bind:this={selectRef}>
	{#if label}
		<span class="overline mb-1.5 block text-muted-foreground">{label}</span>
	{/if}

	<button
		type="button"
		bind:this={triggerRef}
		onclick={toggleDropdown}
		onkeydown={handleKeydown}
		{disabled}
		aria-haspopup="listbox"
		aria-expanded={isOpen}
		class={cn(
			'glass-input flex h-10 w-full min-w-0 items-center justify-between gap-2 px-3 text-left text-sm leading-none whitespace-nowrap transition-all',
			isOpen && 'border-primary ring-3 ring-ring/15',
			disabled && 'cursor-not-allowed opacity-50',
			style
		)}
	>
		<span class={cn('min-w-0 flex-1 truncate leading-tight', hasSelection ? 'font-medium text-foreground' : 'text-muted-foreground')}>
			{selectedLabel}
		</span>
		<ChevronDown
			size={15}
			class={cn(
				'shrink-0 text-muted-foreground transition-transform duration-200 ease-out',
				isOpen && 'rotate-180 text-primary'
			)}
		/>
	</button>

	{#if isOpen}
		<ul
			use:portal
			bind:this={menuRef}
			role="listbox"
			data-select-menu
			data-placement={menuCoords.placement}
			onpointerdown={(e) => e.stopPropagation()}
			onmousedown={(e) => e.stopPropagation()}
			style="{menuCoords.top !== undefined ? `top: ${menuCoords.top}px;` : `bottom: ${menuCoords.bottom}px;`} left: {menuCoords.left}px; min-width: {menuCoords.minWidth}px; max-height: {menuCoords.maxHeight}px;"
			class="glass-float pointer-events-auto fixed z-[200] overflow-y-auto rounded-xl p-1.5 shadow-xl"
		>
			{#if options.length === 0}
				<li class="px-3 py-2.5 text-center text-xs text-muted-foreground">No options available</li>
			{:else}
				{#each options as option, idx (String(option.value))}
					{@const isSelected = String(option.value) === normalizedValue}
					{@const isHighlighted = idx === highlightedIndex}
					<li
						role="option"
						aria-selected={isSelected}
						class={cn(
							'flex cursor-pointer items-center justify-between gap-2 rounded-lg px-3 py-2 text-sm transition-colors duration-100 select-none',
							isSelected
								? 'bg-primary/12 font-medium text-primary'
								: isHighlighted
									? 'bg-muted/80 text-foreground'
									: 'text-foreground/90 hover:bg-muted/65'
						)}
						onmousedown={(e) => {
							e.preventDefault();
							e.stopPropagation();
							selectOption(option.value);
						}}
						onmouseenter={() => (highlightedIndex = idx)}
						onkeydown={(e) => e.key === 'Enter' && selectOption(option.value)}
						tabindex="-1"
					>
						<span class="truncate">{option.label}</span>
						{#if isSelected}
							<Check class="h-3.5 w-3.5 shrink-0 text-primary" />
						{/if}
					</li>
				{/each}
			{/if}
		</ul>
	{/if}
</div>
