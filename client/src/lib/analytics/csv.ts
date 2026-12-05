/** Download rows as a CSV file (Excel-friendly UTF-8 with BOM). */
export function downloadCsv(filename: string, rows: Record<string, unknown>[]) {
	if (!rows.length) return;
	const headers = Object.keys(rows[0]);
	const esc = (v: unknown) => {
		const s = v === null || v === undefined ? '' : String(v);
		// Guard against spreadsheet formula injection.
		const safe = typeof v !== 'number' && /^[=+\-@\t\r]/.test(s) ? `'${s}` : s;
		return /[",\n]/.test(safe) ? `"${safe.replace(/"/g, '""')}"` : safe;
	};
	const body = [headers.join(','), ...rows.map((r) => headers.map((h) => esc(r[h])).join(','))].join('\r\n');
	const blob = new Blob(['﻿' + body], { type: 'text/csv;charset=utf-8' });
	const url = URL.createObjectURL(blob);
	const a = document.createElement('a');
	a.href = url;
	a.download = filename.endsWith('.csv') ? filename : `${filename}.csv`;
	a.click();
	setTimeout(() => URL.revokeObjectURL(url), 1000);
}
