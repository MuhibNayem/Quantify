<!-- DateRangeInput: premium from/to picker with presets. from and to are
     'YYYY-MM-DD' strings ('' = open-ended). onchange fires once a full range
     (or a preset, including "All time") is chosen. -->
<script lang="ts">
	import { Popover, RangeCalendar } from 'bits-ui';
	import { today, type DateValue } from '@internationalized/date';
	import { CalendarRange, ChevronLeft, ChevronRight, X } from 'lucide-svelte';
	import { cn } from '$lib/utils';
	import './date-input.css';
	import { defaultRangePresets, formatDisplay, toCalendarDate, toIso, tz, type RangePreset } from './date-utils';

	let {
		from = $bindable(''),
		to = $bindable(''),
		placeholder = 'All time',
		size = 'md',
		class: className = '',
		ariaLabel = 'Date range',
		presets = defaultRangePresets(),
		onchange
	}: {
		from?: string;
		to?: string;
		placeholder?: string;
		size?: 'sm' | 'md' | 'lg';
		class?: string;
		ariaLabel?: string;
		presets?: RangePreset[];
		onchange?: (from: string, to: string) => void;
	} = $props();

	let open = $state(false);
	let draft = $state<{ start: DateValue | undefined; end: DateValue | undefined }>({ start: undefined, end: undefined });
	let placeholderDate = $state<DateValue>(today(tz));

	$effect(() => {
		if (open) {
			// Read only from/to here: reading draft back would re-trigger this effect.
			const start = toCalendarDate(from);
			const end = toCalendarDate(to);
			draft = { start, end };
			placeholderDate = (end ?? today(tz)).subtract({ months: 1 });
		}
	});

	function apply(nextFrom: string, nextTo: string) {
		from = nextFrom;
		to = nextTo;
		onchange?.(nextFrom, nextTo);
		open = false;
	}
	function onRange(v: { start: DateValue | undefined; end: DateValue | undefined }) {
		draft = v;
		if (v.start && v.end) apply(toIso(v.start), toIso(v.end));
	}
	const activePreset = $derived(presets.find((p) => {
		const [a, b] = p.range();
		return a === (from || '') && b === (to || '');
	})?.label);
	const label = $derived.by(() => {
		if (!from && !to) return placeholder;
		if (activePreset && activePreset !== 'All time') return activePreset;
		const sameYear = from && to && from.slice(0, 4) === to.slice(0, 4);
		const a = from ? formatDisplay(from, !sameYear) : 'Beginning';
		const b = to ? formatDisplay(to) : 'Today';
		return `${a} – ${b}`;
	});
	// lg matches the shared <Input> default height (h-12).
	const sizeClass = { sm: 'h-8 text-xs', md: 'h-10 text-sm', lg: 'h-12 text-sm' };
</script>

<Popover.Root bind:open>
	<div class={cn('di-wrap', className)}>
		<Popover.Trigger aria-label={ariaLabel} class={cn('di-trigger', sizeClass[size], !from && !to && 'di-empty')}>
			<CalendarRange class="di-icon h-4 w-4 shrink-0" />
			<span class="min-w-0 flex-1 truncate text-left">{label}</span>
		</Popover.Trigger>
		{#if from || to}
			<button type="button" class="di-clear" aria-label="Clear date range" onclick={() => apply('', '')}>
				<X class="h-3.5 w-3.5" />
			</button>
		{/if}
	</div>
	<Popover.Portal>
		<Popover.Content sideOffset={6} align="start" class="di-pop z-[80]">
			<div class="dr-layout">
				<ul class="dr-presets" aria-label="Quick ranges">
					{#each presets as p (p.label)}
						<li>
							<button
								type="button"
								class="dr-preset"
								class:dr-preset-on={activePreset === p.label}
								onclick={() => {
									const [a, b] = p.range();
									apply(a, b);
								}}
							>
								{p.label}
							</button>
						</li>
					{/each}
				</ul>
				<RangeCalendar.Root
					value={draft}
					onValueChange={onRange}
					bind:placeholder={placeholderDate}
					numberOfMonths={2}
					pagedNavigation
					fixedWeeks
					weekdayFormat="short"
					class="di-cal-range"
				>
					{#snippet children({ months, weekdays })}
						<div class="di-head">
							<RangeCalendar.PrevButton class="di-nav" aria-label="Previous month"><ChevronLeft class="h-4 w-4" /></RangeCalendar.PrevButton>
							<p class="text-sm font-semibold text-foreground">
								{months[0]?.value.toDate(tz).toLocaleDateString(undefined, { month: 'long', year: 'numeric' })}
								–
								{months[months.length - 1]?.value.toDate(tz).toLocaleDateString(undefined, { month: 'long', year: 'numeric' })}
							</p>
							<RangeCalendar.NextButton class="di-nav" aria-label="Next month"><ChevronRight class="h-4 w-4" /></RangeCalendar.NextButton>
						</div>
						<div class="dr-months">
							{#each months as month (month.value.toString())}
								<div>
									<p class="dr-month-label">{month.value.toDate(tz).toLocaleDateString(undefined, { month: 'long' })}</p>
									<RangeCalendar.Grid class="di-grid">
										<RangeCalendar.GridHead>
											<RangeCalendar.GridRow class="di-row">
												{#each weekdays as wd (wd)}<RangeCalendar.HeadCell class="di-wd">{wd.slice(0, 2)}</RangeCalendar.HeadCell>{/each}
											</RangeCalendar.GridRow>
										</RangeCalendar.GridHead>
										<RangeCalendar.GridBody>
											{#each month.weeks as week, wi (wi)}
												<RangeCalendar.GridRow class="di-row">
													{#each week as date (date.toString())}
														<RangeCalendar.Cell {date} month={month.value} class="di-cell">
															<RangeCalendar.Day class="di-day">{date.day}</RangeCalendar.Day>
														</RangeCalendar.Cell>
													{/each}
												</RangeCalendar.GridRow>
											{/each}
										</RangeCalendar.GridBody>
									</RangeCalendar.Grid>
								</div>
							{/each}
						</div>
					{/snippet}
				</RangeCalendar.Root>
			</div>
			<p class="dr-tip">
				{#if draft.start && !draft.end}
					Now pick the end date.
				{:else}
					Pick a start and end date, or choose a quick range.
				{/if}
			</p>
		</Popover.Content>
	</Popover.Portal>
</Popover.Root>

<style>
	.dr-layout {
		display: flex;
		gap: 0.75rem;
	}
	.dr-presets {
		display: flex;
		flex-direction: column;
		gap: 0.125rem;
		min-width: 8.5rem;
		padding-right: 0.75rem;
		border-right: 1px solid hsl(var(--border) / 0.7);
	}
	.dr-preset {
		width: 100%;
		padding: 0.4rem 0.625rem;
		border-radius: var(--radius-sm);
		font-size: 0.8125rem;
		text-align: left;
		color: hsl(var(--foreground));
	}
	.dr-preset:hover {
		background: hsl(var(--muted));
	}
	.dr-preset-on {
		background: hsl(var(--primary) / 0.1);
		color: hsl(var(--primary));
		font-weight: 600;
	}
	.dr-months {
		display: flex;
		gap: 1.25rem;
	}
	.dr-month-label {
		margin-bottom: 0.25rem;
		font-size: 0.75rem;
		font-weight: 600;
		color: hsl(var(--muted-foreground));
		text-align: center;
	}
	.dr-tip {
		margin-top: 0.625rem;
		padding-top: 0.625rem;
		border-top: 1px solid hsl(var(--border) / 0.7);
		font-size: 0.75rem;
		color: hsl(var(--muted-foreground));
	}
	:global(.di-cal-range .di-day[data-selected]:not([data-selection-start]):not([data-selection-end])) {
		background: hsl(var(--primary) / 0.12);
		color: hsl(var(--foreground));
		font-weight: 500;
	}
	:global(.di-cal-range .di-day[data-highlighted]) {
		background: hsl(var(--primary) / 0.12);
	}
	@media (max-width: 720px) {
		.dr-layout {
			flex-direction: column;
		}
		.dr-presets {
			flex-direction: row;
			flex-wrap: wrap;
			padding: 0 0 0.75rem;
			border-right: none;
			border-bottom: 1px solid hsl(var(--border) / 0.7);
		}
		.dr-preset {
			width: auto;
		}
		.dr-months > div:last-child {
			display: none;
		}
	}
</style>
