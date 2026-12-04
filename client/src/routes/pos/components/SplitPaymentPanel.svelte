<script lang="ts">
	import { tick } from 'svelte';
	import {
		Banknote,
		CreditCard,
		Smartphone,
		Building2,
		FileText,
		Wallet,
		Check,
		ChevronDown,
		Plus,
		X,
		Divide,
		Sparkles,
		AlertCircle
	} from 'lucide-svelte';
	import { formatCurrency } from '$lib/utils';

	export type SplitMethod = 'cash' | 'card' | 'bkash' | 'bank' | 'credit' | 'advance';

	export interface SplitLeg {
		method: SplitMethod;
		amount: number;
		reference: string;
	}

	interface Props {
		legs: SplitLeg[];
		total: number;
		hasCustomer: boolean;
		customerAdvance: number;
		dueDate: string;
		validation: { ok: boolean; reason: string };
		canComplete: boolean;
		isProcessing: boolean;
		firstAmountRef?: HTMLInputElement | null;
		onChangeLegs: (next: SplitLeg[]) => void;
		onChangeDueDate: (val: string) => void;
		onAttachCustomer?: () => void;
		onSubmit?: () => void;
		onEscape?: () => void;
	}

	let {
		legs,
		total,
		hasCustomer,
		customerAdvance,
		dueDate,
		validation,
		canComplete,
		isProcessing,
		firstAmountRef = $bindable(null),
		onChangeLegs,
		onChangeDueDate,
		onAttachCustomer,
		onSubmit,
		onEscape
	}: Props = $props();

	const METHODS: Array<{
		id: SplitMethod;
		label: string;
		hint: string;
		icon: typeof Banknote;
		tint: string;
		needsRef?: boolean;
		needsCustomer?: boolean;
	}> = [
		{
			id: 'cash',
			label: 'Cash',
			hint: 'Drawer cash',
			icon: Banknote,
			tint: 'bg-emerald-500/12 text-emerald-700 dark:text-emerald-300'
		},
		{
			id: 'bkash',
			label: 'bKash',
			hint: 'Mobile wallet',
			icon: Smartphone,
			tint: 'bg-pink-500/12 text-pink-700 dark:text-pink-300',
			needsRef: true
		},
		{
			id: 'card',
			label: 'Card',
			hint: 'POS terminal',
			icon: CreditCard,
			tint: 'bg-sky-500/12 text-sky-700 dark:text-sky-300',
			needsRef: true
		},
		{
			id: 'bank',
			label: 'Bank',
			hint: 'Transfer / QR',
			icon: Building2,
			tint: 'bg-indigo-500/12 text-indigo-700 dark:text-indigo-300',
			needsRef: true
		},
		{
			id: 'credit',
			label: 'Credit',
			hint: 'Customer due (Baki)',
			icon: FileText,
			tint: 'bg-amber-500/12 text-amber-700 dark:text-amber-300',
			needsCustomer: true
		},
		{
			id: 'advance',
			label: 'Advance',
			hint: 'Store credit',
			icon: Wallet,
			tint: 'bg-violet-500/12 text-violet-700 dark:text-violet-300',
			needsCustomer: true
		}
	];

	function round2(n: number): number {
		return Math.round((n + Number.EPSILON) * 100) / 100;
	}

	function methodMeta(id: SplitMethod) {
		return METHODS.find((m) => m.id === id) ?? METHODS[0];
	}

	const entered = $derived(round2(legs.reduce((sum, l) => sum + (Number(l.amount) || 0), 0)));
	const remaining = $derived(round2(total - entered));
	const isBalanced = $derived(Math.abs(remaining) <= 0.005);
	const hasCreditLeg = $derived(legs.some((l) => l.method === 'credit'));
	const hasAdvanceLeg = $derived(legs.some((l) => l.method === 'advance'));
	const needsCustomer = $derived(hasCreditLeg || hasAdvanceLeg);

	let openMenuIdx = $state<number | null>(null);
	let triggerEls: Record<number, HTMLButtonElement | undefined> = {};
	let amountEls: Record<number, HTMLInputElement | undefined> = {};
	let menuRef = $state<HTMLDivElement | null>(null);
	let menuCoords = $state({
		top: undefined as number | undefined,
		bottom: undefined as number | undefined,
		left: 0,
		width: 212,
		placement: 'bottom' as 'bottom' | 'top'
	});

	$effect(() => {
		firstAmountRef = amountEls[0] ?? null;
	});

	function portal(node: HTMLElement) {
		document.body.appendChild(node);
		return {
			destroy() {
				node.remove();
			}
		};
	}

	function positionMenu(idx: number) {
		const trigger = triggerEls[idx];
		if (!trigger || typeof window === 'undefined') return;
		const rect = trigger.getBoundingClientRect();
		const vw = window.innerWidth;
		const vh = window.innerHeight;
		const margin = 10;
		const gap = 6;
		const width = Math.min(224, vw - margin * 2);
		const spaceBelow = vh - rect.bottom - margin;
		const spaceAbove = rect.top - margin;
		const openAbove = spaceBelow < 245 && spaceAbove > spaceBelow;
		const clampedLeft = Math.max(margin, Math.min(rect.left, vw - width - margin));

		menuCoords = {
			top: openAbove ? undefined : rect.bottom + gap,
			bottom: openAbove ? vh - rect.top + gap : undefined,
			left: clampedLeft,
			width,
			placement: openAbove ? 'top' : 'bottom'
		};
	}

	async function toggleMethodMenu(idx: number, e: MouseEvent) {
		e.stopPropagation();
		if (openMenuIdx === idx) {
			openMenuIdx = null;
			return;
		}
		openMenuIdx = idx;
		await tick();
		positionMenu(idx);
	}

	function selectMethod(idx: number, method: SplitMethod) {
		const next = legs.map((leg, i) => (i === idx ? { ...leg, method } : leg));
		onChangeLegs(next);
		openMenuIdx = null;
	}

	function updateAmount(idx: number, rawVal: string) {
		const parsed = parseFloat(rawVal);
		const val = Number.isFinite(parsed) && parsed >= 0 ? round2(parsed) : 0;
		const next = legs.map((leg, i) => (i === idx ? { ...leg, amount: val } : { ...leg }));

		// Smart auto-balance when editing leg 0 of a 2-leg split so cashiers
		// never need mental subtraction: typing Cash auto-fills bKash/Card!
		if (next.length === 2 && idx === 0 && total > 0 && val <= total) {
			next[1].amount = Math.max(0, round2(total - val));
		}
		onChangeLegs(next);
	}

	function updateRef(idx: number, refVal: string) {
		const next = legs.map((leg, i) => (i === idx ? { ...leg, reference: refVal } : leg));
		onChangeLegs(next);
	}

	function removeLeg(idx: number) {
		if (legs.length <= 1) return;
		const next = legs.filter((_, i) => i !== idx).map((l) => ({ ...l }));
		// If removing a leg leaves only 1 leg, rebalance it to the full total
		if (next.length === 1 && total > 0) {
			next[0].amount = total;
		}
		onChangeLegs(next);
		openMenuIdx = null;
	}

	function nextUnusedMethod(): SplitMethod {
		const used = new Set(legs.map((l) => l.method));
		const order: SplitMethod[] = hasCustomer
			? ['cash', 'bkash', 'card', 'bank', 'credit', 'advance']
			: ['cash', 'bkash', 'card', 'bank'];
		return order.find((m) => !used.has(m)) ?? 'card';
	}

	function addLeg() {
		const method = nextUnusedMethod();
		if (remaining > 0.005) {
			onChangeLegs([...legs, { method, amount: remaining, reference: '' }]);
		} else if (legs.length > 0 && total > 0) {
			// Split the last leg evenly so the newly added leg is immediately valid (> 0)!
			const next = legs.map((l) => ({ ...l }));
			const last = next[next.length - 1];
			const half = round2(last.amount / 2);
			const otherHalf = round2(last.amount - half);
			if (half > 0 && otherHalf > 0) {
				last.amount = half;
				next.push({ method, amount: otherHalf, reference: '' });
			} else {
				next.push({ method, amount: 0, reference: '' });
			}
			onChangeLegs(next);
		} else {
			onChangeLegs([...legs, { method, amount: Math.max(0, total), reference: '' }]);
		}
		const targetIdx = legs.length;
		void tick().then(() => {
			amountEls[targetIdx]?.focus();
			amountEls[targetIdx]?.select();
		});
	}

	function splitEvenly() {
		if (total <= 0) return;
		const count = Math.max(2, legs.length);
		const baseLegs: SplitLeg[] =
			legs.length >= 2
				? legs.map((l) => ({ ...l }))
				: [
						{ method: legs[0]?.method ?? 'cash', amount: 0, reference: legs[0]?.reference ?? '' },
						{ method: nextUnusedMethod(), amount: 0, reference: '' }
					];
		const share = Math.floor((total * 100) / count) / 100;
		let allocated = 0;
		for (let i = baseLegs.length - 1; i >= 1; i--) {
			baseLegs[i].amount = share;
			allocated = round2(allocated + share);
		}
		baseLegs[0].amount = round2(total - allocated);
		onChangeLegs(baseLegs);
	}

	function fillRemainingIntoLast() {
		if (legs.length === 0 || Math.abs(remaining) <= 0.005) return;
		const next = legs.map((l) => ({ ...l }));
		const last = next[next.length - 1];
		last.amount = Math.max(0, round2((Number(last.amount) || 0) + remaining));
		onChangeLegs(next);
	}

	$effect(() => {
		if (openMenuIdx === null || typeof window === 'undefined') return;
		const idx = openMenuIdx;
		const onOutside = (ev: MouseEvent) => {
			const target = ev.target as Node | null;
			const trig = triggerEls[idx];
			if (target && (!trig || !trig.contains(target)) && (!menuRef || !menuRef.contains(target))) {
				openMenuIdx = null;
			}
		};
		const onRepos = () => positionMenu(idx);
		window.addEventListener('mousedown', onOutside);
		window.addEventListener('scroll', onRepos, true);
		window.addEventListener('resize', onRepos);
		return () => {
			window.removeEventListener('mousedown', onOutside);
			window.removeEventListener('scroll', onRepos, true);
			window.removeEventListener('resize', onRepos);
		};
	});
</script>

<div
	data-split-payment-panel
	class="mt-2 space-y-2 rounded-xl border border-teal-500/30 bg-gradient-to-br from-teal-500/[0.06] via-card/75 to-sky-500/[0.05] p-2.5 text-[11px] shadow-2xs backdrop-blur-md"
>
	<!-- Header with Balance Pill & Quick Split Tools -->
	<div class="flex flex-wrap items-center justify-between gap-1.5">
		<div class="flex items-center gap-1.5">
			<span class="text-[10.5px] font-semibold tracking-wider text-foreground uppercase">
				Split Payment
			</span>
			<span
				class="num-mono inline-flex items-center gap-1 rounded-full px-2 py-0.5 text-[10px] font-semibold {isBalanced
					? 'bg-emerald-500/14 text-emerald-700 dark:text-emerald-300'
					: remaining > 0
						? 'bg-amber-500/15 text-amber-700 dark:text-amber-300'
						: 'bg-destructive/12 text-destructive'}"
			>
				{#if isBalanced}
					<Check class="h-2.5 w-2.5" aria-hidden="true" />
					Balanced
				{:else if remaining > 0}
					Left {formatCurrency(remaining)}
				{:else}
					Over {formatCurrency(Math.abs(remaining))}
				{/if}
			</span>
		</div>

		<div class="flex items-center gap-1">
			{#if !isBalanced && legs.length > 0}
				<button
					type="button"
					onclick={fillRemainingIntoLast}
					title="Adjust last leg to match order total"
					class="inline-flex h-5.5 items-center gap-1 rounded-md border border-teal-500/35 bg-card/85 px-1.5 text-[10px] font-semibold text-teal-700 transition hover:bg-teal-500/12 dark:text-teal-300"
				>
					<Sparkles class="h-2.5 w-2.5" aria-hidden="true" />
					Balance
				</button>
			{/if}
			<button
				type="button"
				onclick={splitEvenly}
				title="Split order total equally across legs"
				class="inline-flex h-5.5 items-center gap-1 rounded-md border border-border/80 bg-card/85 px-1.5 text-[10px] font-semibold text-foreground transition hover:border-primary/40 hover:text-primary"
			>
				<Divide class="h-2.5 w-2.5" aria-hidden="true" />
				50/50
			</button>
			<button
				type="button"
				onclick={addLeg}
				data-split-add-leg
				class="inline-flex h-5.5 items-center gap-0.5 rounded-md bg-primary/10 px-1.5 text-[10px] font-semibold text-primary transition hover:bg-primary/18"
			>
				<Plus class="h-2.5 w-2.5" aria-hidden="true" />
				Add
			</button>
		</div>
	</div>

	<!-- Payment Legs -->
	<div class="max-h-36 space-y-1.5 overflow-y-auto pr-0.5">
		{#each legs as leg, i (i)}
			{@const meta = methodMeta(leg.method)}
			{@const Icon = meta.icon}
			{@const isMenuOpen = openMenuIdx === i}
			<div class="space-y-1 rounded-lg border border-border/75 bg-card/85 p-1.5 shadow-2xs">
				<div class="flex items-center gap-1.5">
					<!-- Premium Glass Method Dropdown Trigger (Zero Raw <select>) -->
					<button
						bind:this={triggerEls[i]}
						type="button"
						data-split-method-trigger={i}
						onclick={(e) => void toggleMethodMenu(i, e)}
						aria-haspopup="listbox"
						aria-expanded={isMenuOpen}
						aria-label={`Split leg ${i + 1} payment method: ${meta.label}`}
						class="inline-flex h-7 min-w-[104px] flex-1 items-center justify-between gap-1.5 rounded-lg border px-2 text-xs font-semibold transition-all {isMenuOpen
							? 'border-primary bg-primary/[0.08] text-foreground ring-2 ring-primary/15'
							: 'border-border/80 bg-muted/40 text-foreground hover:border-primary/40 hover:bg-muted/65'}"
					>
						<span class="flex min-w-0 items-center gap-1.5">
							<span class="flex h-4.5 w-4.5 shrink-0 items-center justify-center rounded-md {meta.tint}">
								<Icon class="h-3 w-3" aria-hidden="true" />
							</span>
							<span class="truncate">{meta.label}</span>
						</span>
						<ChevronDown
							class="h-3 w-3 shrink-0 text-muted-foreground transition-transform duration-150 {isMenuOpen
								? 'rotate-180 text-primary'
								: ''}"
							aria-hidden="true"
						/>
					</button>

					<!-- Amount Input -->
					<input
						bind:this={amountEls[i]}
						type="number"
						min="0"
						step="0.01"
						value={leg.amount}
						oninput={(e) => updateAmount(i, e.currentTarget.value)}
						onfocus={(e) => e.currentTarget.select()}
						onkeydown={(e) => {
							if (e.key === 'Enter') {
								e.preventDefault();
								if (validation.ok && canComplete && !isProcessing) {
									onSubmit?.();
								} else if (i + 1 < legs.length) {
									amountEls[i + 1]?.focus();
									amountEls[i + 1]?.select();
								} else if (remaining > 0.005) {
									addLeg();
								}
							} else if (e.key === 'Escape') {
								e.preventDefault();
								onEscape?.();
							}
						}}
						aria-label={`Split leg ${i + 1} amount`}
						data-split-amount={i}
						class="glass-input num-mono h-7 w-24 shrink-0 rounded-lg px-2 text-right text-xs font-semibold text-foreground"
					/>

					<!-- Remove Leg -->
					<button
						type="button"
						disabled={legs.length <= 1}
						onclick={() => removeLeg(i)}
						aria-label={`Remove split leg ${i + 1}`}
						class="inline-flex h-7 w-7 shrink-0 items-center justify-center rounded-lg text-muted-foreground transition hover:bg-destructive/10 hover:text-destructive disabled:opacity-25"
					>
						<X class="h-3.5 w-3.5" aria-hidden="true" />
					</button>
				</div>

				<!-- Optional Reference Input for Digital Methods -->
				{#if meta.needsRef}
					<input
						type="text"
						value={leg.reference}
						oninput={(e) => updateRef(i, e.currentTarget.value)}
						placeholder={leg.method === 'bkash'
							? 'bKash TrxID (optional)'
							: leg.method === 'card'
								? 'Card auth / last 4 (optional)'
								: 'Bank transfer ref (optional)'}
						aria-label={`Split leg ${i + 1} reference`}
						class="h-6 w-full rounded-md border border-border/60 bg-muted/30 px-2 text-[10.5px] text-foreground outline-none placeholder:text-muted-foreground/75 focus:border-primary/50 focus:bg-card"
					/>
				{/if}
			</div>
		{/each}
	</div>

	<!-- Contextual Helpers for Credit / Advance Legs -->
	{#if needsCustomer && !hasCustomer}
		<div class="flex items-center justify-between gap-2 rounded-lg border border-destructive/25 bg-destructive/8 px-2 py-1 text-[10.5px] text-destructive">
			<span class="inline-flex items-center gap-1 font-medium">
				<AlertCircle class="h-3 w-3 shrink-0" aria-hidden="true" />
				Attach a customer for Credit or Advance legs
			</span>
			{#if onAttachCustomer}
				<button
					type="button"
					onclick={onAttachCustomer}
					class="shrink-0 rounded bg-destructive/15 px-1.5 py-0.5 font-semibold hover:bg-destructive/25"
				>
					Find (F3)
				</button>
			{/if}
		</div>
	{:else}
		{#if hasAdvanceLeg}
			<div class="flex items-center justify-between rounded-lg bg-violet-500/8 px-2 py-1 text-[10.5px]">
				<span class="text-muted-foreground">Customer Advance Available</span>
				<span class="num-mono font-semibold text-violet-700 dark:text-violet-300">
					{formatCurrency(customerAdvance)}
				</span>
			</div>
		{/if}
		{#if hasCreditLeg}
			<label class="flex items-center justify-between gap-2 rounded-lg bg-amber-500/8 px-2 py-1 text-[10.5px]">
				<span class="font-medium text-amber-800 dark:text-amber-300">Credit Due Date</span>
				<input
					type="date"
					value={dueDate}
					oninput={(e) => onChangeDueDate(e.currentTarget.value)}
					class="glass-input h-6 rounded-md px-1.5 text-[10.5px]"
				/>
			</label>
		{/if}
	{/if}

	{#if !validation.ok && !(needsCustomer && !hasCustomer)}
		<p class="flex items-center gap-1 text-[10.5px] font-medium text-destructive">
			<AlertCircle class="h-3 w-3 shrink-0" aria-hidden="true" />
			<span>{validation.reason}</span>
		</p>
	{/if}
</div>

<!-- Portaled Frosted Glass Method Menu -->
{#if openMenuIdx !== null}
	{@const activeIdx = openMenuIdx}
	{@const currentMethod = legs[activeIdx]?.method}
	<div
		use:portal
		bind:this={menuRef}
		data-select-menu
		data-split-method-menu
		data-placement={menuCoords.placement}
		role="listbox"
		aria-label="Select payment method"
		onpointerdown={(e) => e.stopPropagation()}
		onmousedown={(e) => e.stopPropagation()}
		style="{menuCoords.top !== undefined ? `top: ${menuCoords.top}px;` : `bottom: ${menuCoords.bottom}px;`} left: {menuCoords.left}px; width: {menuCoords.width}px;"
		class="glass-float pointer-events-auto fixed z-[210] overflow-hidden rounded-xl border border-border/80 p-1.5 shadow-[0_20px_50px_-12px_rgba(15,23,42,0.28)] backdrop-blur-2xl"
	>
		<div class="space-y-0.5">
			{#each METHODS as m (m.id)}
				{@const Icon = m.icon}
				{@const isSelected = currentMethod === m.id}
				<button
					type="button"
					role="option"
					aria-selected={isSelected}
					onmousedown={(e) => {
						e.preventDefault();
						e.stopPropagation();
						selectMethod(activeIdx, m.id);
					}}
					class="flex w-full items-center gap-2.5 rounded-lg px-2 py-1.5 text-left transition-colors {isSelected
						? 'bg-primary/10 text-foreground ring-1 ring-inset ring-primary/25'
						: 'text-foreground/90 hover:bg-muted/70'}"
				>
					<span class="flex h-6 w-6 shrink-0 items-center justify-center rounded-md {m.tint}">
						<Icon class="h-3.5 w-3.5" aria-hidden="true" />
					</span>
					<div class="min-w-0 flex-1">
						<p class="truncate text-xs font-semibold {isSelected ? 'text-primary' : 'text-foreground'}">
							{m.label}
						</p>
						<p class="truncate text-[10px] text-muted-foreground">{m.hint}</p>
					</div>
					{#if isSelected}
						<Check class="h-3.5 w-3.5 shrink-0 text-primary" aria-hidden="true" />
					{/if}
				</button>
			{/each}
		</div>
	</div>
{/if}
