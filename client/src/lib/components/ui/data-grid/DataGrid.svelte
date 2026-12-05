<script lang="ts" generics="T extends Record<string, any>">
	import { onDestroy, onMount, tick, untrack, type Snippet } from 'svelte';
	import {
		Check,
		Columns3,
		Download,
		ListFilter,
		RefreshCw,
		RotateCcw,
		Rows3,
		Search,
		X
	} from 'lucide-svelte';
	import Pagination from './Pagination.svelte';
	import { DateInput } from '$lib/components/ui/date-input';
	import {
		buildGridStorageKey,
		clearColumnWidths,
		loadColumnWidths,
		measureAutoFitColumnWidth,
		parseMinWidthPx,
		saveColumnWidths,
		snapshotRenderedWidths
	} from './resize';
	import type { DataGridColumn, DataGridSort, SortDirection } from './types';

	let {
		caption,
		rows = [],
		columns = [],
		getRowKey,
		loading = false,
		emptyTitle = 'No matching records',
		emptyDescription = 'Try adjusting your search query or column filters.',
		searchable = true,
		searchPlaceholder = 'Search table…',
		searchValue = $bindable(''),
		onSearchChange,
		enableHeaderFilters = true,
		enableColumnVisibility = true,
		enableColumnResizing = true,
		storageKey,
		enableDensityToggle = true,
		enableExport = true,
		exportFilename = 'export.csv',
		onRefresh,
		onRowClick,
		rowClass,
		defaultSort = null,
		paginate = true,
		serverSide = false,
		manualPagination = false,
		manualFiltering = false,
		manualSorting = false,
		page = $bindable(1),
		pageSize = $bindable(20),
		pageSizeOptions = [10, 20, 50, 100],
		totalItems,
		onPageChange,
		onPageSizeChange,
		onSortChange,
		onFilterChange,
		itemLabel = 'records',
		showToolbar = true,
		maxHeight = '',
		cell,
		expandedRow,
		isRowExpanded,
		toolbarLeft,
		toolbarRight,
		empty,
		footerSummary
	}: {
		caption: string;
		rows: T[];
		columns: DataGridColumn<T>[];
		getRowKey?: (row: T, index: number) => string | number;
		loading?: boolean;
		emptyTitle?: string;
		emptyDescription?: string;
		searchable?: boolean;
		searchPlaceholder?: string;
		searchValue?: string;
		onSearchChange?: (query: string) => void;
		enableHeaderFilters?: boolean;
		enableColumnVisibility?: boolean;
		enableColumnResizing?: boolean;
		storageKey?: string;
		enableDensityToggle?: boolean;
		enableExport?: boolean;
		exportFilename?: string;
		onRefresh?: () => void;
		onRowClick?: (row: T) => void;
		rowClass?: (row: T) => string;
		defaultSort?: DataGridSort;
		paginate?: boolean;
		/** Shorthand enabling manualPagination + manualFiltering + manualSorting together. */
		serverSide?: boolean;
		manualPagination?: boolean;
		manualFiltering?: boolean;
		manualSorting?: boolean;
		page?: number;
		pageSize?: number;
		pageSizeOptions?: number[];
		totalItems?: number;
		onPageChange?: (page: number) => void;
		onPageSizeChange?: (pageSize: number) => void;
		onSortChange?: (sort: DataGridSort) => void;
		onFilterChange?: (filters: Record<string, string>) => void;
		itemLabel?: string;
		showToolbar?: boolean;
		maxHeight?: string;
		cell?: Snippet<[{ row: T; column: DataGridColumn<T>; value: unknown; index: number }]>;
		expandedRow?: Snippet<[{ row: T }]>;
		isRowExpanded?: (row: T) => boolean;
		toolbarLeft?: Snippet;
		toolbarRight?: Snippet;
		empty?: Snippet;
		footerSummary?: Snippet;
	} = $props();

	const collator = new Intl.Collator(undefined, { numeric: true, sensitivity: 'base' });
	const uid = `dg-${Math.random().toString(36).slice(2, 9)}`;
	const captionId = `${uid}-caption`;

	const isManualPagination = $derived(serverSide || manualPagination);
	const isManualFiltering = $derived(serverSide || manualFiltering || Boolean(onFilterChange));
	const isManualSorting = $derived(serverSide || manualSorting);

	let sortState = $state<DataGridSort>(untrack(() => defaultSort));
	let columnFilters = $state<Record<string, string>>({});
	let density = $state<'comfortable' | 'compact'>('comfortable');
	let columnMenuOpen = $state(false);
	let hiddenKeys = $state<Record<string, boolean>>({});
	let statusAnnouncement = $state('');

	// Column Resizing state (0px jump snapshot -> fixed colgroup + localStorage persistence)
	let tableRef = $state<HTMLTableElement | null>(null);
	let scrollRegionRef = $state<HTMLDivElement | null>(null);
	let columnWidths = $state<Record<string, number>>({});
	let resizingKey = $state<string | null>(null);
	let guideLeft = $state<number | null>(null);
	let lastResizeEndAt = 0;
	let activeDrag: {
		key: string;
		label: string;
		startX: number;
		startWidth: number;
		minW: number;
		maxW: number;
	} | null = null;

	const resolvedStorageKey = $derived(
		buildGridStorageKey(
			storageKey,
			caption,
			columns.map((c) => c.key)
		)
	);
	const hasCustomWidths = $derived(Object.keys(columnWidths).length > 0);
	const totalCustomWidth = $derived.by(() => {
		if (!hasCustomWidths) return 0;
		return visibleColumns.reduce(
			(sum, col) => sum + (columnWidths[col.key] ?? col.width ?? parseMinWidthPx(col.minWidth, col.minWidthPx, 120)),
			0
		);
	});

	onMount(() => {
		if (!enableColumnResizing) return;
		const validKeys = new Set(columns.map((c) => c.key));
		const saved = loadColumnWidths(resolvedStorageKey, validKeys);
		if (Object.keys(saved).length > 0) {
			columnWidths = saved;
		}
	});

	function isColumnResizable(col: DataGridColumn<T>): boolean {
		if (!enableColumnResizing) return false;
		if (col.resizable !== undefined) return col.resizable;
		return true;
	}

	function ensureAllVisibleWidthsSnapshotted(): Record<string, number> {
		const snap = snapshotRenderedWidths(
			tableRef,
			visibleColumns.map((c) => c.key)
		);
		const merged: Record<string, number> = { ...snap, ...columnWidths };
		for (const col of visibleColumns) {
			if (!merged[col.key]) {
				merged[col.key] = col.width ?? parseMinWidthPx(col.minWidth, col.minWidthPx, 120);
			}
		}
		return merged;
	}

	function updateGuidePosition(colKey: string, explicitWidth?: number) {
		if (!tableRef || !scrollRegionRef) return;
		const idx = visibleColumns.findIndex((c) => c.key === colKey);
		if (idx < 0) return;
		const th = tableRef.querySelectorAll<HTMLTableCellElement>('thead tr:first-child > th')[idx];
		if (!th) return;
		const srRect = scrollRegionRef.getBoundingClientRect();
		const thRect = th.getBoundingClientRect();
		const rightEdge =
			explicitWidth !== undefined ? thRect.left + explicitWidth : thRect.right;
		guideLeft = Math.round(rightEdge - srRect.left + scrollRegionRef.scrollLeft);
	}

	function startColumnResize(col: DataGridColumn<T>, event: PointerEvent) {
		if (!isColumnResizable(col) || event.button !== 0) return;
		event.preventDefault();
		event.stopPropagation();

		const base = ensureAllVisibleWidthsSnapshotted();
		columnWidths = base;

		const minW = parseMinWidthPx(col.minWidth, col.minWidthPx, 72);
		const maxW = col.maxWidthPx ?? 720;
		const startWidth = Math.max(minW, base[col.key] ?? 140);

		activeDrag = {
			key: col.key,
			label: col.label,
			startX: event.clientX,
			startWidth,
			minW,
			maxW
		};
		resizingKey = col.key;
		(event.currentTarget as HTMLElement).setPointerCapture(event.pointerId);
		updateGuidePosition(col.key, startWidth);
	}

	function moveColumnResize(event: PointerEvent) {
		if (!activeDrag) return;
		event.preventDefault();
		const delta = event.clientX - activeDrag.startX;
		const nextWidth = Math.max(
			activeDrag.minW,
			Math.min(activeDrag.maxW, Math.round(activeDrag.startWidth + delta))
		);
		if (columnWidths[activeDrag.key] !== nextWidth) {
			columnWidths = { ...columnWidths, [activeDrag.key]: nextWidth };
			updateGuidePosition(activeDrag.key, nextWidth);
		}
	}

	function endColumnResize(event: PointerEvent) {
		if (!activeDrag) return;
		const finished = activeDrag;
		activeDrag = null;
		resizingKey = null;
		guideLeft = null;
		lastResizeEndAt = Date.now();
		try {
			const el = event.currentTarget as HTMLElement;
			if (el.hasPointerCapture(event.pointerId)) {
				el.releasePointerCapture(event.pointerId);
			}
		} catch {
			// Ignore if pointer capture already released.
		}
		saveColumnWidths(resolvedStorageKey, columnWidths);
		statusAnnouncement = `Resized ${finished.label} column to ${columnWidths[finished.key]} pixels`;
	}

	function autoFitColumn(col: DataGridColumn<T>, colIdx: number, event: MouseEvent) {
		if (!isColumnResizable(col)) return;
		event.preventDefault();
		event.stopPropagation();
		window.getSelection()?.removeAllRanges();

		const base = ensureAllVisibleWidthsSnapshotted();
		const minW = parseMinWidthPx(col.minWidth, col.minWidthPx, 72);
		const maxW = Math.min(col.maxWidthPx ?? 720, 560);
		const ideal = measureAutoFitColumnWidth(tableRef, colIdx, minW, maxW);
		columnWidths = { ...base, [col.key]: ideal };
		saveColumnWidths(resolvedStorageKey, columnWidths);
		lastResizeEndAt = Date.now();
		statusAnnouncement = `Auto-fitted ${col.label} column to ${ideal} pixels`;
	}

	function handleResizeKeydown(col: DataGridColumn<T>, colIdx: number, event: KeyboardEvent) {
		if (!isColumnResizable(col)) return;
		if (event.key === 'ArrowLeft' || event.key === 'ArrowRight') {
			event.preventDefault();
			event.stopPropagation();
			const base = ensureAllVisibleWidthsSnapshotted();
			const minW = parseMinWidthPx(col.minWidth, col.minWidthPx, 72);
			const maxW = col.maxWidthPx ?? 720;
			const step = event.shiftKey ? 48 : 16;
			const delta = event.key === 'ArrowRight' ? step : -step;
			const nextW = Math.max(minW, Math.min(maxW, Math.round((base[col.key] ?? 140) + delta)));
			columnWidths = { ...base, [col.key]: nextW };
			saveColumnWidths(resolvedStorageKey, columnWidths);
			statusAnnouncement = `${col.label} column width ${nextW} pixels`;
		} else if (event.key === 'Home') {
			event.preventDefault();
			event.stopPropagation();
			const base = ensureAllVisibleWidthsSnapshotted();
			const minW = parseMinWidthPx(col.minWidth, col.minWidthPx, 72);
			columnWidths = { ...base, [col.key]: minW };
			saveColumnWidths(resolvedStorageKey, columnWidths);
			statusAnnouncement = `${col.label} column set to minimum width ${minW} pixels`;
		} else if (event.key === 'Enter' || event.key === ' ') {
			event.preventDefault();
			event.stopPropagation();
			const base = ensureAllVisibleWidthsSnapshotted();
			const minW = parseMinWidthPx(col.minWidth, col.minWidthPx, 72);
			const maxW = Math.min(col.maxWidthPx ?? 720, 560);
			const ideal = measureAutoFitColumnWidth(tableRef, colIdx, minW, maxW);
			columnWidths = { ...base, [col.key]: ideal };
			saveColumnWidths(resolvedStorageKey, columnWidths);
			statusAnnouncement = `Auto-fitted ${col.label} column to ${ideal} pixels`;
		}
	}

	function resetColumnWidths() {
		columnWidths = {};
		clearColumnWidths(resolvedStorageKey);
		statusAnnouncement = 'Reset all column widths to default';
	}

	// AG Grid-style Column Filter Popover state
	let openFilterKey = $state<string | null>(null);
	let popoverCoords = $state({ top: 0, left: 0 });
	let popoverRef = $state<HTMLDivElement | null>(null);
	let filterInputRef = $state<HTMLInputElement | null>(null);
	let draftText = $state('');
	let draftNumOp = $state<'=' | '>' | '>=' | '<' | '<='>('>=');
	let draftNumVal = $state('');

	let searchTimer: ReturnType<typeof setTimeout> | null = null;

	onDestroy(() => {
		if (searchTimer) clearTimeout(searchTimer);
	});

	function portal(node: HTMLElement) {
		document.body.appendChild(node);
		return {
			destroy() {
				node.remove();
			}
		};
	}

	$effect(() => {
		const initial: Record<string, boolean> = {};
		for (const col of columns) {
			if (col.defaultHidden && !(col.key in hiddenKeys)) {
				initial[col.key] = true;
			}
		}
		if (Object.keys(initial).length > 0) {
			hiddenKeys = { ...hiddenKeys, ...initial };
		}
	});

	function isColumnSortable(col: DataGridColumn<T>): boolean {
		if (col.sortable !== undefined) return col.sortable;
		return col.key !== 'actions';
	}

	function isColumnFilterable(col: DataGridColumn<T>): boolean {
		if (col.filterable !== undefined) return col.filterable;
		return col.key !== 'actions';
	}

	function isColumnHideable(col: DataGridColumn<T>): boolean {
		if (col.hideable !== undefined) return col.hideable;
		return col.key !== 'actions';
	}

	function getColumnAlign(col: DataGridColumn<T>): 'left' | 'right' | 'center' {
		if (col.align) return col.align;
		if (col.type === 'number' || col.type === 'currency') return 'right';
		return 'left';
	}

	function getRawValue(row: T, col: DataGridColumn<T>): unknown {
		if (col.accessor) return col.accessor(row);
		return row[col.key];
	}

	function getFilterComparable(row: T, col: DataGridColumn<T>): string {
		const val = col.filterValue ? col.filterValue(row) : getRawValue(row, col);
		if (val === null || val === undefined) return '';
		return String(val);
	}

	function getSortComparable(row: T, col: DataGridColumn<T>): string | number {
		const raw = col.sortValue ? col.sortValue(row) : getRawValue(row, col);
		if (raw === null || raw === undefined || raw === '') {
			return col.type === 'number' || col.type === 'currency' || col.type === 'date'
				? Number.NEGATIVE_INFINITY
				: '';
		}
		if (col.type === 'date') {
			if (raw instanceof Date) return raw.getTime();
			const ts = Date.parse(String(raw));
			return Number.isNaN(ts) ? Number.NEGATIVE_INFINITY : ts;
		}
		if (col.type === 'number' || col.type === 'currency') {
			const n = typeof raw === 'number' ? raw : Number(raw);
			return Number.isFinite(n) ? n : Number.NEGATIVE_INFINITY;
		}
		return String(raw);
	}

	let visibleColumns = $derived(columns.filter((col) => !hiddenKeys[col.key]));
	let activeFilterEntries = $derived(
		Object.entries(columnFilters)
			.filter(([, v]) => v && v.trim() !== '')
			.map(([key, val]) => ({
				key,
				val,
				label: columns.find((c) => c.key === key)?.label ?? key
			}))
	);
	let activeColumnFilterCount = $derived(activeFilterEntries.length);

	let openFilterCol = $derived(
		openFilterKey ? (columns.find((c) => c.key === openFilterKey) ?? null) : null
	);

	let autoSelectOptions = $derived.by(() => {
		const map: Record<string, Array<{ label: string; value: string }>> = {};
		for (const col of columns) {
			if (col.filterType === 'select') {
				if (col.filterOptions && col.filterOptions.length > 0) {
					map[col.key] = col.filterOptions;
				} else {
					const seen = new Set<string>();
					for (const row of rows) {
						const v = getFilterComparable(row, col).trim();
						if (v) seen.add(v);
					}
					map[col.key] = Array.from(seen)
						.sort((a, b) => collator.compare(a, b))
						.map((v) => ({ label: v, value: v }));
				}
			}
		}
		return map;
	});

	function parseNumberFilterExpr(raw: string): { op: '=' | '>' | '>=' | '<' | '<='; val: string } {
		const s = (raw || '').trim();
		if (s.startsWith('>=')) return { op: '>=', val: s.slice(2).trim() };
		if (s.startsWith('<=')) return { op: '<=', val: s.slice(2).trim() };
		if (s.startsWith('>')) return { op: '>', val: s.slice(1).trim() };
		if (s.startsWith('<')) return { op: '<', val: s.slice(1).trim() };
		if (s.startsWith('=')) return { op: '=', val: s.slice(1).trim() };
		return { op: '>=', val: s };
	}

	async function openFilterPopover(col: DataGridColumn<T>, event: MouseEvent) {
		event.stopPropagation();
		if (openFilterKey === col.key) {
			openFilterKey = null;
			return;
		}
		const btn = event.currentTarget as HTMLElement;
		const rect = btn.getBoundingClientRect();
		const popWidth = 264;
		const margin = 10;
		const vw = window.innerWidth;
		const vh = window.innerHeight;
		const estimatedHeight = col.filterType === 'select' ? 250 : 185;
		const left = Math.max(margin, Math.min(rect.right - popWidth, vw - popWidth - margin));
		const top =
			rect.bottom + 8 + estimatedHeight > vh - margin && rect.top - estimatedHeight - 8 > margin
				? rect.top - estimatedHeight - 8
				: Math.max(margin, Math.min(rect.bottom + 8, vh - estimatedHeight - margin));
		popoverCoords = { top, left };

		const currentVal = columnFilters[col.key] ?? '';
		if (col.filterType === 'number') {
			const parsed = parseNumberFilterExpr(currentVal);
			draftNumOp = parsed.op;
			draftNumVal = parsed.val;
		} else {
			draftText = currentVal;
		}

		openFilterKey = col.key;
		await tick();
		filterInputRef?.focus();
	}

	function applyColumnFilterValue(key: string, value: string) {
		const next = { ...columnFilters };
		if (value.trim() === '') {
			delete next[key];
		} else {
			next[key] = value.trim();
		}
		columnFilters = next;
		page = 1;
		onFilterChange?.(next);
		statusAnnouncement = value.trim() ? `Filtered by ${key}: ${value}` : `Cleared ${key} filter`;
	}

	function commitActivePopover() {
		if (!openFilterCol) return;
		if (openFilterCol.filterType === 'number') {
			const v = String(draftNumVal ?? '').trim();
			const expr = v ? `${draftNumOp}${v}` : '';
			applyColumnFilterValue(openFilterCol.key, expr);
		} else {
			applyColumnFilterValue(openFilterCol.key, String(draftText ?? ''));
		}
		openFilterKey = null;
	}

	function clearActivePopover() {
		if (!openFilterCol) return;
		draftText = '';
		draftNumVal = '';
		applyColumnFilterValue(openFilterCol.key, '');
		openFilterKey = null;
	}

	// Filter rows client-side ONLY when manualFiltering is false
	let filteredRows = $derived.by(() => {
		if (isManualFiltering) return rows;

		const q = !onSearchChange ? searchValue.trim().toLowerCase() : '';
		const activeEntries = Object.entries(columnFilters).filter(([, v]) => v && v.trim() !== '');

		if (!q && activeEntries.length === 0) return rows;

		return rows.filter((row) => {
			if (q) {
				let matchedGlobal = false;
				for (const col of columns) {
					if (col.key === 'actions') continue;
					const text = getFilterComparable(row, col).toLowerCase();
					if (text.includes(q)) {
						matchedGlobal = true;
						break;
					}
				}
				if (!matchedGlobal) return false;
			}

			for (const [key, filterVal] of activeEntries) {
				const col = columns.find((c) => c.key === key);
				if (!col) continue;
				const trimmed = filterVal.trim();
				const cellVal = getFilterComparable(row, col);

				if (col.filterType === 'select') {
					if (cellVal.toLowerCase() !== trimmed.toLowerCase()) return false;
				} else if (col.filterType === 'number') {
					const numCell = Number(cellVal);
					if (trimmed.startsWith('>=')) {
						if (!Number.isFinite(numCell) || numCell < Number(trimmed.slice(2))) return false;
					} else if (trimmed.startsWith('<=')) {
						if (!Number.isFinite(numCell) || numCell > Number(trimmed.slice(2))) return false;
					} else if (trimmed.startsWith('>')) {
						if (!Number.isFinite(numCell) || numCell <= Number(trimmed.slice(1))) return false;
					} else if (trimmed.startsWith('<')) {
						if (!Number.isFinite(numCell) || numCell >= Number(trimmed.slice(1))) return false;
					} else if (trimmed.startsWith('=')) {
						if (!Number.isFinite(numCell) || numCell !== Number(trimmed.slice(1))) return false;
					} else {
						if (!cellVal.toLowerCase().includes(trimmed.toLowerCase())) return false;
					}
				} else {
					if (!cellVal.toLowerCase().includes(trimmed.toLowerCase())) return false;
				}
			}

			return true;
		});
	});

	// Sort rows client-side ONLY when manualSorting is false
	let sortedRows = $derived.by(() => {
		if (isManualSorting || !sortState) return filteredRows;
		const col = columns.find((c) => c.key === sortState?.key);
		if (!col) return filteredRows;

		const factor = sortState.direction === 'ascending' ? 1 : -1;
		const numericType = col.type === 'number' || col.type === 'currency' || col.type === 'date';

		const decorated = filteredRows.map((row, index) => ({
			row,
			index,
			val: getSortComparable(row, col)
		}));

		decorated.sort((a, b) => {
			if (numericType) {
				const diff = Number(a.val) - Number(b.val);
				if (diff !== 0) return diff * factor;
				return a.index - b.index;
			}
			const cmp = collator.compare(String(a.val), String(b.val));
			if (cmp !== 0) return cmp * factor;
			return a.index - b.index;
		});

		return decorated.map((d) => d.row);
	});

	let effectiveTotal = $derived(
		isManualPagination ? (totalItems ?? sortedRows.length) : sortedRows.length
	);
	let effectiveTotalPages = $derived(
		Math.max(1, Math.ceil(effectiveTotal / Math.max(1, pageSize)))
	);

	$effect(() => {
		if (!isManualPagination && paginate && page > effectiveTotalPages) {
			page = effectiveTotalPages;
		}
	});

	let displayRows = $derived.by(() => {
		if (!paginate || isManualPagination) return sortedRows;
		const start = (Math.min(page, effectiveTotalPages) - 1) * pageSize;
		return sortedRows.slice(start, start + pageSize);
	});

	function handleSortClick(col: DataGridColumn<T>) {
		if (!isColumnSortable(col)) return;
		if (Date.now() - lastResizeEndAt < 180) return;
		const nextDirection: SortDirection =
			sortState?.key === col.key && sortState.direction === 'ascending'
				? 'descending'
				: 'ascending';
		sortState = { key: col.key, direction: nextDirection };
		if (isManualSorting) {
			page = 1;
		}
		onSortChange?.(sortState);
		statusAnnouncement = `Sorted by ${col.label}, ${nextDirection}, ${effectiveTotal} ${itemLabel}`;
	}

	function handleSearchInput(event: Event) {
		const next = (event.currentTarget as HTMLInputElement).value;
		searchValue = next;
		page = 1;
		if (onSearchChange) {
			if (searchTimer) clearTimeout(searchTimer);
			searchTimer = setTimeout(() => {
				onSearchChange?.(next);
			}, 260);
		}
	}

	function clearSearch() {
		if (searchTimer) clearTimeout(searchTimer);
		searchValue = '';
		page = 1;
		onSearchChange?.('');
	}

	function clearAllFilters() {
		if (searchTimer) clearTimeout(searchTimer);
		columnFilters = {};
		openFilterKey = null;
		const hadSearch = Boolean(searchValue);
		searchValue = '';
		page = 1;
		onFilterChange?.({});
		if (hadSearch) {
			onSearchChange?.('');
		}
		statusAnnouncement = 'Cleared all filters';
	}

	function toggleColumnVisibility(key: string) {
		const currentlyVisible = visibleColumns.filter((c) => isColumnHideable(c));
		const isHidden = !!hiddenKeys[key];
		if (!isHidden && currentlyVisible.length <= 1) return;
		hiddenKeys = { ...hiddenKeys, [key]: !isHidden };
	}

	function handlePageChangeInternal(nextPage: number) {
		page = nextPage;
		onPageChange?.(nextPage);
	}

	function handlePageSizeChangeInternal(nextSize: number) {
		pageSize = nextSize;
		page = 1;
		onPageSizeChange?.(nextSize);
		if (isManualPagination && !onPageSizeChange) {
			onPageChange?.(1);
		}
	}

	function exportCsv() {
		const exportCols = visibleColumns.filter((c) => c.key !== 'actions');
		const escapeCsv = (val: unknown) => {
			const str = val === null || val === undefined ? '' : String(val);
			if (/[",\n\r]/.test(str)) {
				return `"${str.replace(/"/g, '""')}"`;
			}
			return str;
		};
		const header = exportCols.map((c) => escapeCsv(c.label)).join(',');
		const lines = sortedRows.map((row) =>
			exportCols
				.map((col) => {
					const val = col.exportValue ? col.exportValue(row) : getRawValue(row, col);
					return escapeCsv(val);
				})
				.join(',')
		);
		const csv = [header, ...lines].join('\r\n');
		const blob = new Blob([csv], { type: 'text/csv;charset=utf-8;' });
		const url = URL.createObjectURL(blob);
		const a = document.createElement('a');
		a.href = url;
		a.download = exportFilename.endsWith('.csv') ? exportFilename : `${exportFilename}.csv`;
		document.body.appendChild(a);
		a.click();
		a.remove();
		URL.revokeObjectURL(url);
	}

	function handleWindowClick(event: MouseEvent) {
		const target = event.target as HTMLElement | null;
		if (columnMenuOpen && !target?.closest(`[data-dg-colmenu="${uid}"]`)) {
			columnMenuOpen = false;
		}
		if (
			openFilterKey &&
			popoverRef &&
			!popoverRef.contains(target) &&
			!target?.closest(`[data-dg-filter-btn="${uid}"]`) &&
			// The date filter's calendar renders in a portal outside the popover.
			!target?.closest('.di-pop')
		) {
			openFilterKey = null;
		}
	}

	function handleWindowKeydown(event: KeyboardEvent) {
		if (event.key === 'Escape') {
			columnMenuOpen = false;
			openFilterKey = null;
		}
	}

	function resolveRowKey(row: T, index: number): string | number {
		if (getRowKey) return getRowKey(row, index);
		if (row && typeof row === 'object') {
			if ('ID' in row && row.ID !== undefined) return row.ID as string | number;
			if ('id' in row && row.id !== undefined) return row.id as string | number;
		}
		return index;
	}
</script>

<svelte:window onclick={handleWindowClick} onkeydown={handleWindowKeydown} />

<div
	class="glass-panel flex flex-col overflow-hidden"
	class:dg-is-resizing={resizingKey !== null}
	data-density={density}
>
	<div role="status" class="dg-sr-only">{statusAnnouncement}</div>

	{#if showToolbar && (searchable || enableColumnVisibility || enableDensityToggle || enableExport || onRefresh || toolbarLeft || toolbarRight)}
		<div
			class="flex flex-wrap items-center justify-between gap-2.5 border-b border-border/70 bg-card/45 px-4 py-3"
		>
			<div class="flex min-w-0 flex-1 flex-wrap items-center gap-2">
				{#if searchable}
					<div class="relative min-w-[200px] max-w-xs flex-1">
						<Search
							class="pointer-events-none absolute top-1/2 left-3 h-3.5 w-3.5 -translate-y-1/2 text-muted-foreground"
							aria-hidden="true"
						/>
						<input
							type="search"
							value={searchValue}
							oninput={handleSearchInput}
							placeholder={searchPlaceholder}
							aria-label={searchPlaceholder}
							class="glass-input h-8.5 w-full pr-7 pl-8.5 text-xs"
						/>
						{#if searchValue}
							<button
								type="button"
								onclick={clearSearch}
								aria-label="Clear search"
								class="absolute top-1/2 right-2 -translate-y-1/2 rounded p-0.5 text-muted-foreground transition hover:bg-muted hover:text-foreground"
							>
								<X class="h-3.5 w-3.5" aria-hidden="true" />
							</button>
						{/if}
					</div>
				{/if}

				{#if toolbarLeft}
					{@render toolbarLeft()}
				{/if}
			</div>

			<div class="flex flex-wrap items-center gap-1.5">
				{#if activeColumnFilterCount > 0 || searchValue}
					<button
						type="button"
						onclick={clearAllFilters}
						class="inline-flex h-8.5 items-center gap-1.5 rounded-lg border border-primary/30 bg-primary/8 px-2.5 text-xs font-medium text-primary transition hover:bg-primary/14"
					>
						<X class="h-3.5 w-3.5" aria-hidden="true" />
						<span>Clear{activeColumnFilterCount > 0 ? ` (${activeColumnFilterCount})` : ''}</span>
					</button>
				{/if}

				{#if enableColumnVisibility}
					<div class="relative" data-dg-colmenu={uid}>
						<button
							type="button"
							onclick={() => (columnMenuOpen = !columnMenuOpen)}
							aria-expanded={columnMenuOpen}
							aria-haspopup="menu"
							class="inline-flex h-8.5 items-center gap-1.5 rounded-lg border border-border bg-card px-2.5 text-xs font-medium text-muted-foreground transition hover:border-primary/30 hover:text-foreground"
						>
							<Columns3 class="h-3.5 w-3.5" aria-hidden="true" />
							<span class="hidden sm:inline">Columns</span>
						</button>

						{#if columnMenuOpen}
							<div
								role="menu"
								class="glass-float absolute right-0 z-30 mt-1.5 w-52 rounded-xl p-2 shadow-lg"
							>
								<p
									class="mb-1.5 px-2 text-[10px] font-semibold tracking-wider text-muted-foreground uppercase"
								>
									Visible columns
								</p>
								<div class="max-h-60 space-y-0.5 overflow-y-auto">
									{#each columns.filter((c) => isColumnHideable(c)) as col (col.key)}
										<label
											class="flex cursor-pointer items-center gap-2 rounded-lg px-2 py-1.5 text-xs text-foreground transition hover:bg-muted/70"
										>
											<input
												type="checkbox"
												checked={!hiddenKeys[col.key]}
												onchange={() => toggleColumnVisibility(col.key)}
												class="h-3.5 w-3.5 rounded border-border accent-primary"
											/>
											<span class="truncate">{col.label}</span>
										</label>
									{/each}
								</div>
								{#if enableColumnResizing && hasCustomWidths}
									<div class="mt-2 border-t border-border/70 pt-2">
										<button
											type="button"
											onclick={() => {
												resetColumnWidths();
												columnMenuOpen = false;
											}}
											class="flex w-full items-center gap-1.5 rounded-lg px-2 py-1.5 text-xs font-medium text-muted-foreground transition hover:bg-muted/70 hover:text-foreground"
										>
											<RotateCcw class="h-3.5 w-3.5" aria-hidden="true" />
											<span>Reset column widths</span>
										</button>
									</div>
								{/if}
							</div>
						{/if}
					</div>
				{/if}

				{#if enableColumnResizing && hasCustomWidths && !enableColumnVisibility}
					<button
						type="button"
						onclick={resetColumnWidths}
						title="Reset column widths to default"
						aria-label="Reset column widths"
						class="inline-flex h-8.5 items-center gap-1.5 rounded-lg border border-border bg-card px-2.5 text-xs font-medium text-muted-foreground transition hover:border-primary/30 hover:text-foreground"
					>
						<RotateCcw class="h-3.5 w-3.5" aria-hidden="true" />
						<span class="hidden sm:inline">Reset widths</span>
					</button>
				{/if}

				{#if enableDensityToggle}
					<button
						type="button"
						onclick={() => (density = density === 'comfortable' ? 'compact' : 'comfortable')}
						title={density === 'comfortable' ? 'Switch to compact rows' : 'Switch to comfortable rows'}
						aria-label={density === 'comfortable' ? 'Switch to compact density' : 'Switch to comfortable density'}
						class="inline-flex h-8.5 w-8.5 items-center justify-center rounded-lg border border-border bg-card text-muted-foreground transition hover:border-primary/30 hover:text-foreground {density ===
						'compact'
							? 'border-primary/35 bg-primary/8 text-primary'
							: ''}"
					>
						<Rows3 class="h-3.5 w-3.5" aria-hidden="true" />
					</button>
				{/if}

				{#if enableExport && sortedRows.length > 0}
					<button
						type="button"
						onclick={exportCsv}
						title="Export visible rows to CSV"
						aria-label="Export to CSV"
						class="inline-flex h-8.5 items-center gap-1.5 rounded-lg border border-border bg-card px-2.5 text-xs font-medium text-muted-foreground transition hover:border-primary/30 hover:text-foreground"
					>
						<Download class="h-3.5 w-3.5" aria-hidden="true" />
						<span class="hidden md:inline">CSV</span>
					</button>
				{/if}

				{#if onRefresh}
					<button
						type="button"
						onclick={onRefresh}
						disabled={loading}
						title="Refresh data"
						aria-label="Refresh data"
						class="inline-flex h-8.5 w-8.5 items-center justify-center rounded-lg border border-border bg-card text-muted-foreground transition hover:border-primary/30 hover:text-foreground disabled:opacity-50"
					>
						<RefreshCw class="h-3.5 w-3.5 {loading ? 'animate-spin' : ''}" aria-hidden="true" />
					</button>
				{/if}

				{#if toolbarRight}
					{@render toolbarRight()}
				{/if}
			</div>
		</div>
	{/if}

	<!-- Active Column Filter Chips Strip -->
	{#if activeFilterEntries.length > 0}
		<div
			class="flex flex-wrap items-center gap-1.5 border-b border-border/60 bg-primary/[0.03] px-4 py-2 text-xs"
		>
			<span class="mr-1 text-[11px] font-semibold tracking-wider text-muted-foreground uppercase">
				Filters
			</span>
			{#each activeFilterEntries as chip (chip.key)}
				<span
					class="inline-flex items-center gap-1.5 rounded-full border border-primary/25 bg-card px-2.5 py-0.5 text-xs font-medium text-foreground shadow-2xs"
				>
					<span class="text-muted-foreground">{chip.label}:</span>
					<span class="font-semibold text-primary">{chip.val}</span>
					<button
						type="button"
						aria-label={`Remove ${chip.label} filter`}
						onclick={() => applyColumnFilterValue(chip.key, '')}
						class="-mr-1 inline-flex h-4 w-4 items-center justify-center rounded-full text-muted-foreground transition hover:bg-danger/10 hover:text-danger"
					>
						<X class="h-3 w-3" aria-hidden="true" />
					</button>
				</span>
			{/each}
			<button
				type="button"
				onclick={clearAllFilters}
				class="ml-auto text-[11px] font-medium text-muted-foreground underline-offset-2 transition hover:text-danger hover:underline"
			>
				Clear all
			</button>
		</div>
	{/if}

	<div
		bind:this={scrollRegionRef}
		tabindex="0"
		role="region"
		aria-labelledby={captionId}
		class="dg-scroll-region relative overflow-x-auto outline-none focus-visible:ring-2 focus-visible:ring-inset focus-visible:ring-primary/40"
		style={maxHeight ? `max-block-size: ${maxHeight}; overflow-y: auto;` : undefined}
	>
		{#if resizingKey && guideLeft !== null}
			<div class="dg-resize-guide" style="left: {guideLeft}px;" aria-hidden="true"></div>
		{/if}
		<table
			bind:this={tableRef}
			class="dg-table ledger-table"
			class:dg-table-fixed={hasCustomWidths}
			style={hasCustomWidths ? `width: max(100%, ${totalCustomWidth}px);` : undefined}
		>
			<caption id={captionId} class="dg-sr-only">{caption}</caption>
			{#if hasCustomWidths}
				<colgroup>
					{#each visibleColumns as col (col.key)}
						<col
							style={columnWidths[col.key]
								? `width: ${columnWidths[col.key]}px;`
								: col.width
									? `width: ${col.width}px;`
									: undefined}
						/>
					{/each}
				</colgroup>
			{/if}
			<thead>
				<tr>
					{#each visibleColumns as col, colIdx (col.key)}
						{@const sortable = isColumnSortable(col)}
						{@const filterable = enableHeaderFilters && isColumnFilterable(col)}
						{@const resizable = isColumnResizable(col)}
						{@const align = getColumnAlign(col)}
						{@const isSorted = sortState?.key === col.key}
						{@const hasFilter = Boolean(columnFilters[col.key])}
						<th
							scope="col"
							data-type={col.type ?? 'text'}
							aria-sort={isSorted ? sortState?.direction : undefined}
							style={!hasCustomWidths && col.minWidth ? `min-width: ${col.minWidth};` : undefined}
							class="group/th {align === 'right'
								? 'text-right!'
								: align === 'center'
									? 'text-center!'
									: ''} {col.headerClass ?? ''}"
						>
							<div
								class="dg-th-inner {align === 'right'
									? 'justify-end'
									: align === 'center'
										? 'justify-center'
										: 'justify-between'}"
							>
								{#if sortable}
									<button
										type="button"
										{...{ 'aria-description': 'Sortable' }}
										onclick={() => handleSortClick(col)}
										class="dg-sort-btn {align === 'right'
											? 'justify-end'
											: align === 'center'
												? 'justify-center'
												: 'justify-start'}"
									>
										<span class="truncate">{col.label}</span>
										<svg
											class="dg-sort-icon"
											viewBox="0 0 12 14"
											width="11"
											height="13"
											aria-hidden="true"
											focusable="false"
										>
											<path class="dg-arrow-up" d="M6 1.5L9.5 5.5H2.5L6 1.5Z" fill="currentColor" />
											<path
												class="dg-arrow-down"
												d="M6 12.5L2.5 8.5H9.5L6 12.5Z"
												fill="currentColor"
											/>
										</svg>
									</button>
								{:else}
									<span class="dg-th-label truncate">{col.label}</span>
								{/if}

								{#if filterable}
									<button
										type="button"
										data-dg-filter-btn={uid}
										onclick={(e) => void openFilterPopover(col, e)}
										aria-label={`Filter by ${col.label}`}
										aria-expanded={openFilterKey === col.key}
										aria-haspopup="dialog"
										title={`Filter ${col.label}`}
										class="dg-filter-btn {hasFilter || openFilterKey === col.key
											? 'dg-filter-btn-active'
											: ''}"
									>
										<ListFilter class="h-3.5 w-3.5" aria-hidden="true" />
										{#if hasFilter}
											<span class="dg-filter-dot" aria-hidden="true"></span>
										{/if}
									</button>
								{/if}
							</div>
							{#if resizable}
								<div
									role="separator"
									aria-orientation="vertical"
									aria-label={`Resize ${col.label} column`}
									aria-valuenow={columnWidths[col.key]}
									tabindex="0"
									title="Drag to resize · Double-click to auto-fit"
									class="dg-resizer {resizingKey === col.key ? 'dg-resizer-active' : ''}"
									onpointerdown={(e) => startColumnResize(col, e)}
									onpointermove={moveColumnResize}
									onpointerup={endColumnResize}
									onpointercancel={endColumnResize}
									ondblclick={(e) => autoFitColumn(col, colIdx, e)}
									onclick={(e) => e.stopPropagation()}
									onkeydown={(e) => handleResizeKeydown(col, colIdx, e)}
								></div>
							{/if}
						</th>
					{/each}
				</tr>
			</thead>

			<tbody>
				{#if loading && displayRows.length === 0}
					{#each Array.from({ length: Math.min(pageSize, 6) }) as _, idx (idx)}
						<tr>
							{#each visibleColumns as col (col.key)}
								<td>
									<div class="h-4 w-3/4 animate-pulse rounded bg-muted/80"></div>
								</td>
							{/each}
						</tr>
					{/each}
				{:else if displayRows.length === 0}
					<tr>
						<td colspan={visibleColumns.length} class="py-12 text-center">
							{#if empty}
								{@render empty()}
							{:else}
								<p class="text-sm font-semibold text-foreground">{emptyTitle}</p>
								<p class="mt-1 text-xs text-muted-foreground">{emptyDescription}</p>
								{#if activeColumnFilterCount > 0 || searchValue}
									<button
										type="button"
										onclick={clearAllFilters}
										class="btn-soft mt-3 inline-flex items-center gap-1.5 px-3 py-1.5 text-xs font-medium"
									>
										Reset filters
									</button>
								{/if}
							{/if}
						</td>
					</tr>
				{:else}
					{#each displayRows as row, idx (resolveRowKey(row, idx))}
						<tr
							data-row-key={String(resolveRowKey(row, idx))}
							onclick={onRowClick ? () => onRowClick(row) : undefined}
							class="{onRowClick ? 'cursor-pointer' : ''} {rowClass ? rowClass(row) : ''}"
						>
							{#each visibleColumns as col (col.key)}
								{@const align = getColumnAlign(col)}
								{@const rawVal = getRawValue(row, col)}
								<td
									class="{align === 'right'
										? 'text-right'
										: align === 'center'
											? 'text-center'
											: ''} {col.type === 'number' || col.type === 'currency'
										? 'font-mono tabular-nums'
										: ''} {col.cellClass ?? ''}"
								>
									{#if cell}
										{@render cell({ row, column: col, value: rawVal, index: idx })}
									{:else}
										{rawVal ?? '—'}
									{/if}
								</td>
							{/each}
						</tr>
						{#if expandedRow && isRowExpanded?.(row)}
							<tr class="bg-muted/40">
								<td colspan={visibleColumns.length} class="p-0!">
									{@render expandedRow({ row })}
								</td>
							</tr>
						{/if}
					{/each}
				{/if}
			</tbody>
		</table>
	</div>

	{#if footerSummary}
		<div class="border-t border-border/60 bg-muted/15 px-4 py-2.5 text-xs">
			{@render footerSummary()}
		</div>
	{/if}

	{#if paginate}
		<Pagination
			{page}
			{pageSize}
			totalItems={effectiveTotal}
			{pageSizeOptions}
			{loading}
			{itemLabel}
			onPageChange={handlePageChangeInternal}
			onPageSizeChange={handlePageSizeChangeInternal}
		/>
	{/if}
</div>

<!-- AG Grid-Style Floating Column Header Filter Popover -->
{#if openFilterCol}
	<div
		use:portal
		bind:this={popoverRef}
		role="dialog"
		aria-label={`Filter ${openFilterCol.label}`}
		style="top: {popoverCoords.top}px; left: {popoverCoords.left}px; width: 264px;"
		class="glass-float fixed z-[220] rounded-xl p-3 shadow-xl"
	>
		<div class="mb-2.5 flex items-center justify-between gap-2">
			<span class="text-xs font-semibold text-foreground">Filter {openFilterCol.label}</span>
			<button
				type="button"
				onclick={() => (openFilterKey = null)}
				aria-label="Close filter menu"
				class="inline-flex h-6 w-6 items-center justify-center rounded-md text-muted-foreground transition hover:bg-muted hover:text-foreground"
			>
				<X class="h-3.5 w-3.5" aria-hidden="true" />
			</button>
		</div>

		{#if openFilterCol.filterType === 'select'}
			<div class="max-h-56 space-y-0.5 overflow-y-auto pr-0.5">
				<button
					type="button"
					onclick={() => {
						if (openFilterCol) applyColumnFilterValue(openFilterCol.key, '');
						openFilterKey = null;
					}}
					class="flex w-full items-center justify-between rounded-lg px-2.5 py-2 text-left text-xs font-medium transition {!columnFilters[
						openFilterCol.key
					]
						? 'bg-primary/12 text-primary'
						: 'text-foreground/90 hover:bg-muted/70'}"
				>
					<span>All</span>
					{#if !columnFilters[openFilterCol.key]}
						<Check class="h-3.5 w-3.5 shrink-0 text-primary" aria-hidden="true" />
					{/if}
				</button>
				{#each autoSelectOptions[openFilterCol.key] ?? [] as opt (opt.value)}
					{@const active = columnFilters[openFilterCol.key] === opt.value}
					<button
						type="button"
						onclick={() => {
							if (openFilterCol) applyColumnFilterValue(openFilterCol.key, opt.value);
							openFilterKey = null;
						}}
						class="flex w-full items-center justify-between rounded-lg px-2.5 py-2 text-left text-xs font-medium transition {active
							? 'bg-primary/12 text-primary'
							: 'text-foreground/90 hover:bg-muted/70'}"
					>
						<span class="truncate">{opt.label}</span>
						{#if active}
							<Check class="h-3.5 w-3.5 shrink-0 text-primary" aria-hidden="true" />
						{/if}
					</button>
				{/each}
			</div>
		{:else if openFilterCol.filterType === 'number'}
			<form
				onsubmit={(e) => {
					e.preventDefault();
					commitActivePopover();
				}}
				class="space-y-2.5"
			>
				<div class="grid grid-cols-5 gap-1 rounded-lg border border-border/70 bg-muted/40 p-0.5">
					{#each ['=', '>', '>=', '<', '<='] as const as op (op)}
						<button
							type="button"
							onclick={() => (draftNumOp = op)}
							class="h-7 rounded-md font-mono text-xs font-semibold transition {draftNumOp === op
								? 'bg-card text-primary shadow-2xs'
								: 'text-muted-foreground hover:text-foreground'}"
						>
							{op}
						</button>
					{/each}
				</div>
				<input
					bind:this={filterInputRef}
					type="number"
					step="any"
					bind:value={draftNumVal}
					placeholder="Enter value…"
					aria-label={`Filter value for ${openFilterCol.label}`}
					class="glass-input num-mono h-9 w-full px-3 text-xs"
				/>
				<div class="flex items-center justify-between gap-2 pt-1">
					<button
						type="button"
						onclick={clearActivePopover}
						class="h-8 rounded-lg px-2.5 text-xs font-medium text-muted-foreground transition hover:bg-muted hover:text-foreground"
					>
						Reset
					</button>
					<button
						type="submit"
						class="btn-soothe h-8 px-3.5 text-xs font-semibold"
					>
						Apply
					</button>
				</div>
			</form>
		{:else if openFilterCol.type === 'date'}
			<form
				onsubmit={(e) => {
					e.preventDefault();
					commitActivePopover();
				}}
				class="space-y-2.5"
			>
				<DateInput
					bind:value={draftText}
					size="sm"
					ariaLabel={`Filter date for ${openFilterCol.label}`}
					placeholder="Any date"
				/>
				<div class="flex items-center justify-between gap-2 pt-1">
					<button
						type="button"
						onclick={clearActivePopover}
						class="h-8 rounded-lg px-2.5 text-xs font-medium text-muted-foreground transition hover:bg-muted hover:text-foreground"
					>
						Reset
					</button>
					<button type="submit" class="btn-soothe h-8 px-3.5 text-xs font-semibold">
						Apply
					</button>
				</div>
			</form>
		{:else}
			<form
				onsubmit={(e) => {
					e.preventDefault();
					commitActivePopover();
				}}
				class="space-y-2.5"
			>
				<div class="relative">
					<Search
						class="pointer-events-none absolute top-1/2 left-2.5 h-3.5 w-3.5 -translate-y-1/2 text-muted-foreground"
						aria-hidden="true"
					/>
					<input
						bind:this={filterInputRef}
						type="text"
						bind:value={draftText}
						placeholder={openFilterCol.filterPlaceholder ?? `Contains…`}
						aria-label={`Filter ${openFilterCol.label}`}
						class="glass-input h-9 w-full pr-7 pl-8 text-xs"
					/>
					{#if draftText}
						<button
							type="button"
							onclick={() => (draftText = '')}
							aria-label="Clear input"
							class="absolute top-1/2 right-2 -translate-y-1/2 rounded p-0.5 text-muted-foreground hover:text-foreground"
						>
							<X class="h-3 w-3" aria-hidden="true" />
						</button>
					{/if}
				</div>
				<div class="flex items-center justify-between gap-2 pt-1">
					<button
						type="button"
						onclick={clearActivePopover}
						class="h-8 rounded-lg px-2.5 text-xs font-medium text-muted-foreground transition hover:bg-muted hover:text-foreground"
					>
						Reset
					</button>
					<button type="submit" class="btn-soothe h-8 px-3.5 text-xs font-semibold">
						Apply
					</button>
				</div>
			</form>
		{/if}
	</div>
{/if}

<style>
	.dg-sr-only {
		position: absolute;
		width: 1px;
		height: 1px;
		overflow: hidden;
		clip-path: inset(50%);
		white-space: nowrap;
	}

	.dg-is-resizing {
		user-select: none;
		cursor: col-resize;
	}

	.dg-table-fixed {
		table-layout: fixed;
	}

	.dg-table-fixed tbody td {
		overflow: hidden;
		text-overflow: ellipsis;
	}

	/* When the user explicitly resizes columns, unlock any inner max-w-* clamps so
	   widening a column immediately reveals the full order number / product name / email. */
	.dg-table-fixed :global(tbody td [class*='max-w-']) {
		max-width: 100%;
	}

	.dg-table thead {
		position: sticky;
		inset-block-start: 0;
		z-index: 5;
	}

	.dg-table thead th {
		position: relative;
		padding: 0;
		user-select: none;
		background: hsl(var(--card) / 0.96);
		backdrop-filter: blur(8px);
	}

	.dg-table tbody td {
		padding: 0.65rem 0.55rem;
	}

	.dg-th-inner {
		display: flex;
		align-items: center;
		gap: 0.125rem;
		min-width: 0;
		min-height: 2.3rem;
		padding-inline: 0.25rem 0.45rem;
	}

	.dg-th-label {
		display: inline-flex;
		align-items: center;
		min-width: 0;
		padding: 0.45rem 0.35rem;
		white-space: nowrap;
	}

	.dg-sort-btn {
		display: inline-flex;
		align-items: center;
		gap: 0.25rem;
		min-width: 0;
		overflow: hidden;
		min-height: 2.05rem;
		padding: 0.4rem 0.35rem;
		border-radius: 0.45rem;
		font: inherit;
		letter-spacing: inherit;
		text-transform: inherit;
		color: inherit;
		background: transparent;
		border: 0;
		cursor: pointer;
		transition:
			color 0.14s ease,
			background-color 0.14s ease;
	}

	/* Column Resize Handle (AG Grid / Linear style) — kept inside <th> right edge
	   so adjacent sibling <th> cells never occlude the hit target. */
	.dg-resizer {
		position: absolute;
		top: 0;
		right: 0;
		bottom: 0;
		width: 10px;
		z-index: 10;
		cursor: col-resize;
		touch-action: none;
		user-select: none;
		display: flex;
		align-items: center;
		justify-content: flex-end;
		padding-right: 1px;
	}

	.dg-resizer::after {
		content: '';
		width: 2px;
		height: 52%;
		border-radius: 999px;
		background: hsl(var(--border) / 0.7);
		opacity: 0;
		transition:
			opacity 130ms ease,
			height 130ms ease,
			background-color 130ms ease,
			width 130ms ease;
	}

	.dg-table thead th:hover .dg-resizer::after,
	.dg-resizer:hover::after,
	.dg-resizer:focus-visible::after {
		opacity: 1;
	}

	.dg-resizer:hover::after,
	.dg-resizer:focus-visible::after {
		height: 76%;
		background: hsl(var(--primary) / 0.65);
	}

	.dg-resizer-active::after {
		opacity: 1 !important;
		height: 100% !important;
		width: 2.5px;
		background: hsl(var(--primary)) !important;
	}

	.dg-resizer:focus-visible {
		outline: none;
	}

	.dg-resize-guide {
		position: absolute;
		top: 0;
		bottom: 0;
		width: 2px;
		z-index: 20;
		pointer-events: none;
		background: hsl(var(--primary) / 0.72);
		box-shadow: 0 0 0 1px hsl(var(--primary) / 0.18);
	}

	.dg-sort-btn:hover {
		color: hsl(var(--foreground));
		background: hsl(var(--primary) / 0.06);
	}

	.dg-sort-btn:focus-visible {
		outline: 2px solid hsl(var(--primary));
		outline-offset: -1px;
	}

	.dg-sort-icon {
		flex-shrink: 0;
		opacity: 0.38;
		transition: opacity 0.14s ease;
	}

	.dg-sort-btn:hover .dg-sort-icon {
		opacity: 0.75;
	}

	.dg-table thead th[aria-sort] .dg-sort-btn {
		color: hsl(var(--primary));
	}

	.dg-table thead th[aria-sort] .dg-sort-icon {
		opacity: 1;
	}

	.dg-table thead th[aria-sort='ascending'] .dg-arrow-down {
		opacity: 0.2;
	}

	.dg-table thead th[aria-sort='descending'] .dg-arrow-up {
		opacity: 0.2;
	}

	/* AG Grid-style Column Header Filter Trigger */
	.dg-filter-btn {
		position: relative;
		display: inline-flex;
		align-items: center;
		justify-content: center;
		flex-shrink: 0;
		width: 1.55rem;
		height: 1.55rem;
		border-radius: 0.4rem;
		border: 1px solid transparent;
		background: transparent;
		color: hsl(var(--muted-foreground));
		opacity: 0.52;
		cursor: pointer;
		transition:
			opacity 0.14s ease,
			color 0.14s ease,
			background-color 0.14s ease,
			border-color 0.14s ease;
	}

	.dg-table thead th:hover .dg-filter-btn,
	.dg-filter-btn:focus-visible {
		opacity: 1;
	}

	.dg-filter-btn:hover {
		color: hsl(var(--foreground));
		background: hsl(var(--muted));
		border-color: hsl(var(--border));
	}

	.dg-filter-btn:focus-visible {
		outline: 2px solid hsl(var(--primary));
		outline-offset: 1px;
	}

	.dg-filter-btn-active {
		opacity: 1;
		color: hsl(var(--primary));
		background: hsl(var(--primary) / 0.12);
		border-color: hsl(var(--primary) / 0.28);
	}

	.dg-filter-dot {
		position: absolute;
		top: 2px;
		right: 2px;
		width: 5px;
		height: 5px;
		border-radius: 9999px;
		background: hsl(var(--primary));
	}

	:global([data-density='compact']) .dg-table tbody td {
		padding-top: 0.48rem;
		padding-bottom: 0.48rem;
		font-size: 0.8125rem;
	}
</style>
