/**
 * Shared column-resizing helpers for DataGrid and EntityTable.
 *
 * Design:
 * - Tables start in `table-layout: auto` (zero forced squishing) unless the user
 *   has persisted custom widths.
 * - On first pointer drag (or double-click auto-fit), we snapshot every visible
 *   `<th>`'s exact rendered width into `<colgroup>` before switching to
 *   `table-layout: fixed`, guaranteeing 0px visual jump and preventing neighbor
 *   columns from shifting while dragging.
 */

const STORAGE_PREFIX = 'quantify_grid_widths_v1:';

export function parseMinWidthPx(
	minWidth?: string,
	explicitPx?: number,
	fallback = 72
): number {
	if (typeof explicitPx === 'number' && Number.isFinite(explicitPx) && explicitPx > 0) {
		return Math.max(48, Math.round(explicitPx));
	}
	if (!minWidth) return fallback;
	const trimmed = minWidth.trim().toLowerCase();
	const remMatch = trimmed.match(/^(\d+(?:\.\d+)?)rem$/);
	if (remMatch) return Math.max(48, Math.round(parseFloat(remMatch[1]) * 16));
	const pxMatch = trimmed.match(/^(\d+(?:\.\d+)?)px$/);
	if (pxMatch) return Math.max(48, Math.round(parseFloat(pxMatch[1])));
	return fallback;
}

export function buildGridStorageKey(
	explicitKey: string | undefined,
	caption: string,
	columnKeys: string[]
): string {
	if (explicitKey && explicitKey.trim()) {
		return `${STORAGE_PREFIX}${explicitKey.trim()}`;
	}
	const slug = (caption || 'grid')
		.toLowerCase()
		.replace(/[^a-z0-9]+/g, '-')
		.replace(/^-+|-+$/g, '')
		.slice(0, 48);
	return `${STORAGE_PREFIX}${slug}:${columnKeys.join(',')}`;
}

export function loadColumnWidths(
	storageKey: string,
	validKeys: Set<string>
): Record<string, number> {
	if (typeof window === 'undefined') return {};
	try {
		const raw = window.localStorage.getItem(storageKey);
		if (!raw) return {};
		const parsed = JSON.parse(raw) as Record<string, unknown>;
		if (!parsed || typeof parsed !== 'object') return {};
		const out: Record<string, number> = {};
		for (const [k, v] of Object.entries(parsed)) {
			if (validKeys.has(k) && typeof v === 'number' && Number.isFinite(v) && v >= 48 && v <= 1200) {
				out[k] = Math.round(v);
			}
		}
		return out;
	} catch {
		return {};
	}
}

export function saveColumnWidths(storageKey: string, widths: Record<string, number>): void {
	if (typeof window === 'undefined') return;
	try {
		if (Object.keys(widths).length === 0) {
			window.localStorage.removeItem(storageKey);
		} else {
			window.localStorage.setItem(storageKey, JSON.stringify(widths));
		}
	} catch {
		// Ignore quota / private-mode storage failures gracefully.
	}
}

export function clearColumnWidths(storageKey: string): void {
	if (typeof window === 'undefined') return;
	try {
		window.localStorage.removeItem(storageKey);
	} catch {
		// Ignore storage failures.
	}
}

/**
 * Snapshot the live rendered width of every visible column header so switching
 * from `table-layout: auto` to `table-layout: fixed` causes zero layout jump.
 */
export function snapshotRenderedWidths(
	tableEl: HTMLTableElement | null,
	keys: string[],
	leadingFixedCols = 0
): Record<string, number> {
	const out: Record<string, number> = {};
	if (!tableEl) return out;
	const headerCells = tableEl.querySelectorAll<HTMLTableCellElement>('thead tr:first-child > th');
	for (let i = 0; i < keys.length; i++) {
		const th = headerCells[i + leadingFixedCols];
		if (!th) continue;
		const rect = th.getBoundingClientRect();
		if (rect.width > 0) {
			out[keys[i]] = Math.max(48, Math.round(rect.width));
		}
	}
	return out;
}

/**
 * Measure the natural intrinsic width needed for a column (header + visible body cells)
 * so double-clicking a resize handle cleanly auto-fits the column content even when
 * currently truncated under `table-layout: fixed`.
 */
export function measureAutoFitColumnWidth(
	tableEl: HTMLTableElement | null,
	domColIndex: number,
	minWidth: number,
	maxWidth = 560
): number {
	if (!tableEl || typeof document === 'undefined') return minWidth;

	let widest = minWidth;
	const measureEl = document.createElement('span');
	measureEl.style.position = 'fixed';
	measureEl.style.visibility = 'hidden';
	measureEl.style.pointerEvents = 'none';
	measureEl.style.whiteSpace = 'nowrap';
	measureEl.style.top = '-9999px';
	measureEl.style.left = '-9999px';
	document.body.appendChild(measureEl);

	try {
		const rows = tableEl.querySelectorAll<HTMLTableRowElement>('thead tr:first-child, tbody tr');
		const maxSample = Math.min(rows.length, 60);
		for (let r = 0; r < maxSample; r++) {
			const cell = rows[r].children[domColIndex] as HTMLElement | undefined;
			if (!cell || cell.getAttribute('colspan')) continue;
			const cs = window.getComputedStyle(cell);
			const padX =
				(parseFloat(cs.paddingLeft) || 0) + (parseFloat(cs.paddingRight) || 0);

			if (r === 0) {
				// Header cell: measure label + sort/filter icons cleanly
				const text = (cell.textContent ?? '').trim();
				measureEl.style.font = cs.font;
				measureEl.style.letterSpacing = cs.letterSpacing;
				measureEl.style.textTransform = cs.textTransform;
				measureEl.textContent = text;
				// Add room for sort + filter icon buttons (~56px)
				const headerWidth = Math.ceil(measureEl.getBoundingClientRect().width) + padX + 58;
				if (headerWidth > widest) widest = headerWidth;
			} else {
				// Body cell: measure each child element / text node using its OWN computed font
				// (so bold monospace <a>/<span> elements inside a regular <td> are measured accurately).
				const walker = document.createTreeWalker(cell, NodeFilter.SHOW_TEXT);
				let node: Node | null;
				while ((node = walker.nextNode())) {
					const raw = (node.textContent ?? '').trim();
					if (!raw) continue;
					const parentEl = node.parentElement ?? cell;
					const pcs = window.getComputedStyle(parentEl);
					measureEl.style.font = pcs.font;
					measureEl.style.letterSpacing = pcs.letterSpacing;
					measureEl.style.textTransform = pcs.textTransform;
					for (const line of raw.split(/\r?\n/)) {
						const t = line.trim();
						if (!t) continue;
						measureEl.textContent = t;
						// Account for cell padding + any inline icon/badge padding on the parent element
						const extraPad =
							parentEl !== cell
								? (parseFloat(pcs.paddingLeft) || 0) + (parseFloat(pcs.paddingRight) || 0)
								: 0;
						const w = Math.ceil(measureEl.getBoundingClientRect().width) + padX + extraPad + 24;
						if (w > widest) widest = w;
					}
				}
				// Also respect intrinsic child widths (badges, action button rows, icons)
				const intrinsic = Math.ceil(cell.scrollWidth) + 8;
				if (intrinsic > widest && intrinsic <= maxWidth) {
					widest = intrinsic;
				}
			}
		}
	} finally {
		measureEl.remove();
	}

	return Math.max(minWidth, Math.min(maxWidth, Math.round(widest)));
}
