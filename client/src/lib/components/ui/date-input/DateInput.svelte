<!-- DateInput: premium single-date picker. Drop-in for <input type="date" bind:value>:
     value is a 'YYYY-MM-DD' string ('' when empty). -->
<script lang="ts">
	import { Calendar as CalendarPrimitive, Popover } from 'bits-ui';
	import { today, type DateValue } from '@internationalized/date';
	import { CalendarDays, ChevronLeft, ChevronRight, X } from 'lucide-svelte';
	import { cn } from '$lib/utils';
	import { MONTHS, formatDisplay, relativeHint, toCalendarDate, toIso, tz } from './date-utils';
	import './date-input.css';

	let {
		value = $bindable(''),
		id,
		placeholder = 'Select a date',
		min,
		max,
		disabled = false,
		clearable = true,
		size = 'md',
		class: className = '',
		ariaLabel,
		presets = [],
		onchange
	}: {
		value?: string;
		id?: string;
		placeholder?: string;
		min?: string;
		max?: string;
		disabled?: boolean;
		clearable?: boolean;
		size?: 'sm' | 'md' | 'lg';
		class?: string;
		ariaLabel?: string;
		/** Quick picks shown under the calendar, e.g. { label: '+30 days', days: 30 }. */
		presets?: { label: string; days: number }[];
		onchange?: (value: string) => void;
	} = $props();

	let open = $state(false);
	const selected = $derived(toCalendarDate(value));
	const minValue = $derived(toCalendarDate(min));
	const maxValue = $derived(toCalendarDate(max));
	let placeholderDate = $state<DateValue>(today(tz));
	$effect(() => {
		if (open) placeholderDate = selected ?? today(tz);
	});

	const years = $derived.by(() => {
		const base = placeholderDate.year;
		const from = minValue?.year ?? base - 10;
		const to = maxValue?.year ?? base + 10;
		return Array.from({ length: to - from + 1 }, (_, i) => from + i);
	});

	function commit(next: string) {
		value = next;
		onchange?.(next);
	}
	function pick(d: DateValue | undefined) {
		if (!d) return;
		commit(toIso(d));
		open = false;
	}
	// lg matches the shared <Input> default height (h-12).
	const sizeClass = { sm: 'h-8 text-xs', md: 'h-10 text-sm', lg: 'h-12 text-sm' };
	const hint = $derived(relativeHint(value));
</script>

<Popover.Root bind:open>
	<div class={cn('di-wrap', className)}>
		<Popover.Trigger
			{id}
			{disabled}
			aria-label={ariaLabel}
			class={cn('di-trigger', sizeClass[size], !value && 'di-empty')}
		>
			<CalendarDays class="di-icon h-4 w-4 shrink-0" />
			<span class="min-w-0 flex-1 truncate text-left">{value ? formatDisplay(value) : placeholder}</span>
			{#if hint && size !== 'sm'}<span class="di-hint">{hint}</span>{/if}
		</Popover.Trigger>
		{#if clearable && value && !disabled}
			<button type="button" class="di-clear" aria-label="Clear date" onclick={() => commit('')}>
				<X class="h-3.5 w-3.5" />
			</button>
		{/if}
	</div>
	<Popover.Portal>
		<Popover.Content sideOffset={6} align="start" class="di-pop z-[80]">
			<CalendarPrimitive.Root
				type="single"
				value={selected}
				onValueChange={pick}
				bind:placeholder={placeholderDate}
				{minValue}
				{maxValue}
				fixedWeeks
				weekdayFormat="short"
				class="di-cal"
			>
				{#snippet children({ months, weekdays })}
					<div class="di-head">
						<CalendarPrimitive.PrevButton class="di-nav" aria-label="Previous month">
							<ChevronLeft class="h-4 w-4" />
						</CalendarPrimitive.PrevButton>
						<div class="flex items-center gap-1">
							<select
								class="di-select"
								aria-label="Month"
								value={placeholderDate.month}
								onchange={(e) => (placeholderDate = placeholderDate.set({ month: Number(e.currentTarget.value) }))}
							>
								{#each MONTHS as m, i (m)}<option value={i + 1}>{m}</option>{/each}
							</select>
							<select
								class="di-select"
								aria-label="Year"
								value={placeholderDate.year}
								onchange={(e) => (placeholderDate = placeholderDate.set({ year: Number(e.currentTarget.value) }))}
							>
								{#each years as y (y)}<option value={y}>{y}</option>{/each}
							</select>
						</div>
						<CalendarPrimitive.NextButton class="di-nav" aria-label="Next month">
							<ChevronRight class="h-4 w-4" />
						</CalendarPrimitive.NextButton>
					</div>
					{#each months as month (month.value.toString())}
						<CalendarPrimitive.Grid class="di-grid">
							<CalendarPrimitive.GridHead>
								<CalendarPrimitive.GridRow class="di-row">
									{#each weekdays as wd (wd)}
										<CalendarPrimitive.HeadCell class="di-wd">{wd.slice(0, 2)}</CalendarPrimitive.HeadCell>
									{/each}
								</CalendarPrimitive.GridRow>
							</CalendarPrimitive.GridHead>
							<CalendarPrimitive.GridBody>
								{#each month.weeks as week, wi (wi)}
									<CalendarPrimitive.GridRow class="di-row">
										{#each week as date (date.toString())}
											<CalendarPrimitive.Cell {date} month={month.value} class="di-cell">
												<CalendarPrimitive.Day class="di-day">{date.day}</CalendarPrimitive.Day>
											</CalendarPrimitive.Cell>
										{/each}
									</CalendarPrimitive.GridRow>
								{/each}
							</CalendarPrimitive.GridBody>
						</CalendarPrimitive.Grid>
					{/each}
				{/snippet}
			</CalendarPrimitive.Root>
			<div class="di-foot">
				<div class="flex flex-wrap gap-1">
					<button type="button" class="di-chip" onclick={() => pick(today(tz))}>Today</button>
					{#each presets as p (p.label)}
						<button type="button" class="di-chip" onclick={() => pick(today(tz).add({ days: p.days }))}>{p.label}</button>
					{/each}
				</div>
				{#if clearable && value}
					<button type="button" class="di-chip di-chip-muted" onclick={() => { commit(''); open = false; }}>Clear</button>
				{/if}
			</div>
		</Popover.Content>
	</Popover.Portal>
</Popover.Root>
