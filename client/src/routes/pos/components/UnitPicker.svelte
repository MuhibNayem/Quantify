<script lang="ts">
	import { tick } from 'svelte';
	import { Check, ChevronDown, Layers, Ruler } from 'lucide-svelte';
	import { formatCurrency } from '$lib/utils';
	import type { ProductUnit } from '$lib/types';

	interface UnitOption {
		unitId: number | undefined;
		shortLabel: string;
		name: string;
		subtitle: string;
		price: number;
		isBase: boolean;
		isDerived: boolean;
	}

	interface Props {
		productName: string;
		selectedUnitId?: number;
		baseUnitSymbol?: string;
		basePrice: number;
		units: ProductUnit[];
		computeUnitPrice: (factor: number, explicitUnitPrice?: number) => number;
		onSelect: (unitId: number | undefined) => void;
		onAddAnotherUnit?: () => void;
		onCloseReturnFocus?: () => void;
	}

	let {
		productName,
		selectedUnitId,
		baseUnitSymbol = 'ea',
		basePrice,
		units,
		computeUnitPrice,
		onSelect,
		onAddAnotherUnit,
		onCloseReturnFocus
	}: Props = $props();

	let isOpen = $state(false);
	let highlightedIdx = $state(0);
	let triggerRef = $state<HTMLButtonElement | null>(null);
	let menuRef = $state<HTMLDivElement | null>(null);

	let coords = $state({
		top: undefined as number | undefined,
		bottom: undefined as number | undefined,
		left: 0,
		minWidth: 248,
		maxHeight: 280,
		placement: 'bottom' as 'bottom' | 'top'
	});

	function formatFactor(v: number): string {
		if (!Number.isFinite(v)) return '1';
		return Number(v.toFixed(6)).toString();
	}

	const options = $derived.by<UnitOption[]>(() => {
		const sym = (baseUnitSymbol || 'ea').trim();
		const baseOpt: UnitOption = {
			unitId: undefined,
			shortLabel: sym,
			name: sym === 'm' ? 'Meter' : sym === 'kg' ? 'Kilogram' : sym === 'L' ? 'Liter' : `Base (${sym})`,
			subtitle: `Base stock unit · 1 ${sym}`,
			price: basePrice,
			isBase: true,
			isDerived: false
		};

		const altOpts: UnitOption[] = units.map((u) => {
			const factor = u.Factor > 0 ? u.Factor : 1;
			const shortSym = u.Unit?.Symbol || u.Unit?.Name || String(u.UnitID);
			const fullName = u.Unit?.Name || shortSym;
			const explicit = u.Price > 0 ? u.Price : undefined;
			return {
				unitId: u.UnitID,
				shortLabel: shortSym,
				name: fullName,
				subtitle: `1 ${shortSym} = ${formatFactor(factor)} ${sym}`,
				price: computeUnitPrice(factor, explicit),
				isBase: false,
				isDerived: Boolean(u.Derived)
			};
		});

		return [baseOpt, ...altOpts];
	});

	const activeOption = $derived(
		options.find((o) => o.unitId === selectedUnitId) ?? options[0]
	);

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
		const margin = 10;
		const gap = 6;

		const spaceBelow = Math.max(0, vh - rect.bottom - margin);
		const spaceAbove = Math.max(0, rect.top - margin);
		const openAbove = spaceBelow < 220 && spaceAbove > spaceBelow;
		const availHeight = openAbove ? spaceAbove - gap : spaceBelow - gap;
		const maxHeight = Math.max(150, Math.min(300, availHeight));

		const minWidth = Math.min(264, vw - margin * 2);
		const clampedLeft = Math.max(margin, Math.min(rect.left, vw - minWidth - margin));

		coords = {
			top: openAbove ? undefined : rect.bottom + gap,
			bottom: openAbove ? vh - rect.top + gap : undefined,
			left: clampedLeft,
			minWidth,
			maxHeight,
			placement: openAbove ? 'top' : 'bottom'
		};
	}

	async function openMenu() {
		isOpen = true;
		const idx = options.findIndex((o) => o.unitId === selectedUnitId);
		highlightedIdx = idx >= 0 ? idx : 0;
		await tick();
		updatePosition();
	}

	function closeMenu(returnFocus = false) {
		isOpen = false;
		if (returnFocus) {
			onCloseReturnFocus?.();
		}
	}

	function toggle(e: MouseEvent) {
		e.stopPropagation();
		if (isOpen) {
			closeMenu(false);
		} else {
			void openMenu();
		}
	}

	function pick(unitId: number | undefined) {
		onSelect(unitId);
		closeMenu(true);
	}

	function handleKeydown(e: KeyboardEvent) {
		if (!isOpen) {
			if (e.key === 'Enter' || e.key === ' ' || e.key === 'ArrowDown') {
				e.preventDefault();
				e.stopPropagation();
				void openMenu();
			}
			return;
		}
		if (e.key === 'Escape') {
			e.preventDefault();
			e.stopPropagation();
			closeMenu(true);
		} else if (e.key === 'ArrowDown') {
			e.preventDefault();
			e.stopPropagation();
			highlightedIdx = (highlightedIdx + 1) % options.length;
		} else if (e.key === 'ArrowUp') {
			e.preventDefault();
			e.stopPropagation();
			highlightedIdx = (highlightedIdx - 1 + options.length) % options.length;
		} else if (e.key === 'Enter' || e.key === ' ') {
			e.preventDefault();
			e.stopPropagation();
			const target = options[highlightedIdx];
			if (target) pick(target.unitId);
		} else if (e.key === 'Tab') {
			closeMenu(false);
		}
	}

	$effect(() => {
		if (!isOpen || typeof window === 'undefined') return;
		const onOutside = (ev: MouseEvent) => {
			const target = ev.target as Node | null;
			if (
				target &&
				(!triggerRef || !triggerRef.contains(target)) &&
				(!menuRef || !menuRef.contains(target))
			) {
				closeMenu(false);
			}
		};
		const onReposition = () => updatePosition();
		window.addEventListener('mousedown', onOutside);
		window.addEventListener('scroll', onReposition, true);
		window.addEventListener('resize', onReposition);
		return () => {
			window.removeEventListener('mousedown', onOutside);
			window.removeEventListener('scroll', onReposition, true);
			window.removeEventListener('resize', onReposition);
		};
	});
</script>

<button
	bind:this={triggerRef}
	type="button"
	tabindex="-1"
	onclick={toggle}
	onkeydown={handleKeydown}
	aria-haspopup="listbox"
	aria-expanded={isOpen}
	aria-label={`Selling unit for ${productName}: ${activeOption?.name ?? baseUnitSymbol}`}
	title="Change selling unit (U to cycle)"
	data-unit-picker-trigger
	class="group inline-flex h-[22px] shrink-0 items-center gap-1 rounded-md border px-1.5 text-[11px] font-semibold leading-none transition-all duration-150 {isOpen
		? 'border-primary bg-primary/12 text-primary ring-2 ring-primary/20'
		: selectedUnitId != null
			? 'border-primary/30 bg-primary/[0.08] text-primary hover:border-primary/50 hover:bg-primary/[0.13]'
			: 'border-border/80 bg-muted/65 text-foreground hover:border-primary/40 hover:bg-primary/[0.06] hover:text-primary'}"
>
	<span class="text-muted-foreground/70 font-normal">/</span>
	<span class="max-w-[76px] truncate">{activeOption?.shortLabel ?? baseUnitSymbol}</span>
	<ChevronDown
		class="h-3 w-3 shrink-0 opacity-70 transition-transform duration-150 {isOpen
			? 'rotate-180 text-primary opacity-100'
			: 'group-hover:opacity-100'}"
		aria-hidden="true"
	/>
</button>

{#if isOpen}
	<div
		use:portal
		bind:this={menuRef}
		data-select-menu
		data-unit-picker-menu
		data-placement={coords.placement}
		role="listbox"
		aria-label={`Select selling unit for ${productName}`}
		onpointerdown={(e) => e.stopPropagation()}
		onmousedown={(e) => e.stopPropagation()}
		style="{coords.top !== undefined ? `top: ${coords.top}px;` : `bottom: ${coords.bottom}px;`} left: {coords.left}px; width: {coords.minWidth}px;"
		class="glass-float pointer-events-auto fixed z-[210] overflow-hidden rounded-xl border border-border/80 shadow-[0_20px_50px_-12px_rgba(15,23,42,0.28)] backdrop-blur-2xl"
	>
		<!-- Header -->
		<div class="flex items-center justify-between border-b border-border/65 bg-muted/35 px-3 py-1.5">
			<span class="inline-flex items-center gap-1.5 text-[10px] font-semibold tracking-[0.12em] text-muted-foreground uppercase">
				<Ruler class="h-3 w-3 text-primary" aria-hidden="true" />
				Selling Unit
			</span>
			<span class="inline-flex items-center gap-1 text-[10px] text-muted-foreground">
				<kbd class="rounded border border-border bg-card px-1 py-0 font-mono text-[9.5px] font-semibold text-foreground">U</kbd>
				cycle
			</span>
		</div>

		<!-- Unit Options -->
		<div class="custom-scrollbar overflow-y-auto p-1.5" style="max-height: {coords.maxHeight}px;">
			<div class="space-y-0.5">
				{#each options as opt, idx (opt.unitId ?? 'base')}
					{@const isSelected = opt.unitId === selectedUnitId}
					{@const isHighlighted = idx === highlightedIdx}
					<button
						type="button"
						role="option"
						aria-selected={isSelected}
						onmouseenter={() => (highlightedIdx = idx)}
						onmousedown={(e) => {
							e.preventDefault();
							e.stopPropagation();
							pick(opt.unitId);
						}}
						class="flex w-full items-center justify-between gap-2.5 rounded-lg px-2.5 py-2 text-left transition-colors duration-100 {isSelected
							? 'bg-primary/[0.1] text-foreground ring-1 ring-inset ring-primary/25'
							: isHighlighted
								? 'bg-muted/80 text-foreground'
								: 'text-foreground/90 hover:bg-muted/60'}"
					>
						<div class="min-w-0 flex-1">
							<div class="flex items-center gap-1.5">
								<span class="truncate text-xs font-semibold {isSelected ? 'text-primary' : 'text-foreground'}">
									{opt.name}
								</span>
								{#if opt.isBase}
									<span class="rounded bg-emerald-500/12 px-1 py-0 text-[9px] font-semibold tracking-wide text-emerald-700 uppercase dark:text-emerald-300">
										Base
									</span>
								{:else if opt.isDerived}
									<span class="rounded bg-sky-500/12 px-1 py-0 text-[9px] font-semibold tracking-wide text-sky-700 uppercase dark:text-sky-300">
										Auto
									</span>
								{/if}
							</div>
							<p class="mt-0.5 truncate font-mono text-[10px] text-muted-foreground">
								{opt.subtitle}
							</p>
						</div>

						<div class="flex shrink-0 items-center gap-1.5">
							<span class="num-mono text-xs font-semibold {isSelected ? 'text-primary' : 'text-foreground'}">
								{formatCurrency(opt.price)}
							</span>
							<span class="flex h-4 w-4 items-center justify-center">
								{#if isSelected}
									<Check class="h-3.5 w-3.5 text-primary" aria-hidden="true" />
								{/if}
							</span>
						</div>
					</button>
				{/each}
			</div>
		</div>

		<!-- Footer: Split into separate line with another unit -->
		{#if onAddAnotherUnit}
			<div class="border-t border-border/65 bg-muted/25 p-1.5">
				<button
					type="button"
					onmousedown={(e) => {
						e.preventDefault();
						e.stopPropagation();
						closeMenu(false);
						onAddAnotherUnit();
					}}
					class="flex w-full items-center gap-2 rounded-lg px-2.5 py-1.5 text-left text-[11px] font-semibold text-primary transition-colors hover:bg-primary/10"
				>
					<Layers class="h-3.5 w-3.5 shrink-0" aria-hidden="true" />
					<span>Add another unit as separate line</span>
				</button>
			</div>
		{/if}
	</div>
{/if}
