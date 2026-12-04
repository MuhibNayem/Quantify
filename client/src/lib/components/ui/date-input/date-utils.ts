// Helpers shared by DateInput and DateRangeInput. Values are plain
// 'YYYY-MM-DD' strings so the components drop in for <input type="date">.
import {
	CalendarDate,
	getLocalTimeZone,
	parseDate,
	startOfMonth,
	endOfMonth,
	startOfYear,
	today,
	type DateValue
} from '@internationalized/date';

export const tz = getLocalTimeZone();

export function toCalendarDate(value?: string | null): CalendarDate | undefined {
	if (!value) return undefined;
	try {
		return parseDate(value.slice(0, 10));
	} catch {
		return undefined;
	}
}

export const toIso = (d: DateValue) => d.toString().slice(0, 10);

export function formatDisplay(value?: string | null, withYear = true): string {
	const d = toCalendarDate(value);
	if (!d) return '';
	return d.toDate(tz).toLocaleDateString(undefined, {
		day: 'numeric',
		month: 'short',
		...(withYear ? { year: 'numeric' } : {})
	});
}

/** "Today", "in 3 days", "2 days ago" for dates within two months; empty otherwise. */
export function relativeHint(value?: string | null): string {
	const d = toCalendarDate(value);
	if (!d) return '';
	const days = d.compare(today(tz));
	if (days === 0) return 'Today';
	if (days === 1) return 'Tomorrow';
	if (days === -1) return 'Yesterday';
	if (Math.abs(days) > 60) return '';
	return days > 0 ? `in ${days} days` : `${-days} days ago`;
}

export const MONTHS = Array.from({ length: 12 }, (_, i) =>
	new Date(2000, i, 1).toLocaleDateString(undefined, { month: 'short' })
);

export type RangePreset = { label: string; range: () => [string, string] | ['', ''] };

export function defaultRangePresets(): RangePreset[] {
	const now = today(tz);
	const lastMonth = now.subtract({ months: 1 });
	const quarterStart = new CalendarDate(now.year, Math.floor((now.month - 1) / 3) * 3 + 1, 1);
	return [
		{ label: 'Today', range: () => [toIso(now), toIso(now)] },
		{ label: 'Last 7 days', range: () => [toIso(now.subtract({ days: 6 })), toIso(now)] },
		{ label: 'Last 30 days', range: () => [toIso(now.subtract({ days: 29 })), toIso(now)] },
		{ label: 'This month', range: () => [toIso(startOfMonth(now)), toIso(now)] },
		{ label: 'Last month', range: () => [toIso(startOfMonth(lastMonth)), toIso(endOfMonth(lastMonth))] },
		{ label: 'This quarter', range: () => [toIso(quarterStart), toIso(now)] },
		{ label: 'This year', range: () => [toIso(startOfYear(now)), toIso(now)] },
		{ label: 'All time', range: () => ['', ''] }
	];
}

/** Today's date as 'YYYY-MM-DD' in the user's own timezone. */
export const todayIso = () => toIso(today(tz));
