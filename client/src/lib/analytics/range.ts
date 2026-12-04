// Report date ranges are picked as calendar days ('YYYY-MM-DD') and sent to
// the API as the exact start/end instants of those days in the business
// timezone, so "today" means the shop's today, not UTC's.

function offsetMinutes(at: Date, tz: string): number {
	const parts = new Intl.DateTimeFormat('en-US', {
		timeZone: tz,
		hourCycle: 'h23',
		year: 'numeric',
		month: '2-digit',
		day: '2-digit',
		hour: '2-digit',
		minute: '2-digit',
		second: '2-digit'
	}).formatToParts(at);
	const v = Object.fromEntries(parts.map((p) => [p.type, p.value]));
	const asUtc = Date.UTC(+v.year, +v.month - 1, +v.day, +v.hour, +v.minute, +v.second);
	return Math.round((asUtc - at.getTime()) / 60000);
}

/** The instant a calendar day starts in `tz`. */
export function dayStart(ymd: string, tz: string): Date {
	const [y, m, d] = ymd.split('-').map(Number);
	const guess = Date.UTC(y, m - 1, d);
	let off = offsetMinutes(new Date(guess), tz);
	// Re-check once around DST changes.
	off = offsetMinutes(new Date(guess - off * 60000), tz);
	return new Date(guess - off * 60000);
}

export function addDays(ymd: string, days: number): string {
	const [y, m, d] = ymd.split('-').map(Number);
	const t = new Date(Date.UTC(y, m - 1, d + days));
	return t.toISOString().slice(0, 10);
}

/** Today's date in `tz` as YYYY-MM-DD. */
export function todayIn(tz: string): string {
	try {
		return new Intl.DateTimeFormat('en-CA', { timeZone: tz, year: 'numeric', month: '2-digit', day: '2-digit' }).format(new Date());
	} catch {
		return new Date().toISOString().slice(0, 10);
	}
}

export function rangeParams(from: string, to: string, tz: string) {
	return {
		startDate: dayStart(from, tz).toISOString(),
		endDate: new Date(dayStart(addDays(to, 1), tz).getTime() - 1).toISOString()
	};
}

export function daysBetween(from: string, to: string): number {
	return Math.round((Date.parse(to) - Date.parse(from)) / 86400000) + 1;
}

/** Every day in the range, for zero-filling chart series. */
export function eachDay(from: string, to: string): string[] {
	const out: string[] = [];
	for (let d = from; d <= to && out.length < 800; d = addDays(d, 1)) out.push(d);
	return out;
}
