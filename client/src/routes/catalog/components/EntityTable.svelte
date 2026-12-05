<script lang="ts" generics="T extends Record<string, any>">
	import { onDestroy, onMount, tick, type Snippet } from 'svelte';
	import { Checkbox } from '$lib/components/ui/checkbox';
	import {
		Pagination,
		buildGridStorageKey,
		clearColumnWidths,
		loadColumnWidths,
		measureAutoFitColumnWidth,
		saveColumnWidths,
		snapshotRenderedWidths,
		type DataGridSort
	} from '$lib/components/ui/data-grid';
	import { Check, ListFilter, RotateCcw, Rows3, Search, X } from 'lucide-svelte';

	type Column = {
		accessorKey?: keyof T | string;
		header: string;
		sortable?: boolean;
		filterable?: boolean;
		filterType?: 'text' | 'select' | 'number';
		filterOptions?: string[];
		type?: 'text' | 'number' | 'date' | 'currency';
		class?: string;
	};

	type Props = {
		data: T[];
		columns: Column[];
		caption?: string;
		itemLabel?: string;
		loading?: boolean;
		totalItems?: number;
		pageSize?: number;
		currentPage?: number;
		serverSide?: boolean;
		onPageChange?: (page: number) => void;
		onPageSizeChange?: (pageSize: number) => void;
		onSortChange?: (sort: DataGridSort) => void;
		onFilterChange?: (filters: Record<string, string>) => void;
		onSearchChange?: (query: string) => void;
		onRowClick?: (row: T) => void;
		children?: Snippet<[T]>;
		selectable?: boolean;
		allSelected?: boolean;
		someSelected?: boolean;
		onSelectAll?: () => void;
	};

	let {
		data,
		columns,
		caption = 'Catalog records',
		itemLabel = 'records',
		loading = false,
		totalItems,
		pageSize = 20,
		currentPage = 1,
		serverSide = false,
		onPageChange,
		onPageSizeChange,
		onSortChange,
		onFilterChange,
		onSearchChange,
		onRowClick,
		children,
		selectable = false,
		allSelected = false,
		someSelected = false,
		onSelectAll
	}: Props = $props();

	const collator = new Intl.Collator(undefined, { numeric: true, sensitivity: 'base' });
	const uid = `et-${Math.random().toString(36).slice(2, 9)}`;
	const captionId = `${uid}-caption`;

	let sortState = $state<{ key: string; direction: 'ascending' | 'descending' } | null>(null);
	let columnFilters = $state<Record<string, string>>({});
	let quickFilter = $state('');
	let density = $state<'comfortable' | 'compact'>('comfortable');
	let statusAnnouncement = $state('');

	// Resizable columns (shared helper with DataGrid)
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
	} | null = null;

	const allColKeys = $derived(columns.map((c, idx) => String(c.accessorKey ?? c.header ?? idx)));
	const resolvedStorageKey = $derived(buildGridStorageKey(undefined, caption, allColKeys));
	const hasCustomWidths = $derived(Object.keys(columnWidths).length > 0);
	const totalCustomWidth = $derived.by(() => {
		if (!hasCustomWidths) return 0;
		return (
			(selectable ? 48 : 0) +
			allColKeys.reduce((sum, key) => sum + (columnWidths[key] ?? 140), 0)
		);
	});

	onMount(() => {
		const saved = loadColumnWidths(resolvedStorageKey, new Set(allColKeys));
		if (Object.keys(saved).length > 0) {
			columnWidths = saved;
		}
	});

	function ensureSnapshottedWidths(): Record<string, number> {
		const snap = snapshotRenderedWidths(tableRef, allColKeys, selectable ? 1 : 0);
		const merged: Record<string, number> = { ...snap, ...columnWidths };
		for (const k of allColKeys) {
			if (!merged[k]) merged[k] = 140;
		}
		return merged;
	}

	function updateGuidePosition(colIdx: number, explicitWidth?: number) {
		if (!tableRef || !scrollRegionRef) return;
		const domIdx = colIdx + (selectable ? 1 : 0);
		const th = tableRef.querySelectorAll<HTMLTableCellElement>('thead tr:first-child > th')[domIdx];
		if (!th) return;
		const srRect = scrollRegionRef.getBoundingClientRect();
		const thRect = th.getBoundingClientRect();
		const rightEdge =
			explicitWidth !== undefined ? thRect.left + explicitWidth : thRect.right;
		guideLeft = Math.round(rightEdge - srRect.left + scrollRegionRef.scrollLeft);
	}

	function startColumnResize(col: Column, idx: number, event: PointerEvent) {
		if (event.button !== 0) return;
		event.preventDefault();
		event.stopPropagation();
		const key = colKey(col, idx);
		const base = ensureSnapshottedWidths();
		columnWidths = base;
		const startWidth = Math.max(72, base[key] ?? 140);
		activeDrag = {
			key,
			label: col.header,
			startX: event.clientX,
			startWidth
		};
		resizingKey = key;
		(event.currentTarget as HTMLElement).setPointerCapture(event.pointerId);
		updateGuidePosition(idx, startWidth);
	}

	function moveColumnResize(idx: number, event: PointerEvent) {
		if (!activeDrag) return;
		event.preventDefault();
		const nextW = Math.max(72, Math.min(720, Math.round(activeDrag.startWidth + (event.clientX - activeDrag.startX))));
		if (columnWidths[activeDrag.key] !== nextW) {
			columnWidths = { ...columnWidths, [activeDrag.key]: nextW };
			updateGuidePosition(idx, nextW);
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
			if (el.hasPointerCapture(event.pointerId)) el.releasePointerCapture(event.pointerId);
		} catch {
			// ignore
		}
		saveColumnWidths(resolvedStorageKey, columnWidths);
		statusAnnouncement = `Resized ${finished.label} column to ${columnWidths[finished.key]} pixels`;
	}

	function autoFitColumn(col: Column, idx: number, event: MouseEvent) {
		event.preventDefault();
		event.stopPropagation();
		window.getSelection()?.removeAllRanges();
		const key = colKey(col, idx);
		const base = ensureSnapshottedWidths();
		const ideal = measureAutoFitColumnWidth(tableRef, idx + (selectable ? 1 : 0), 72, 560);
		columnWidths = { ...base, [key]: ideal };
		saveColumnWidths(resolvedStorageKey, columnWidths);
		lastResizeEndAt = Date.now();
		statusAnnouncement = `Auto-fitted ${col.header} column to ${ideal} pixels`;
	}

	function handleResizeKeydown(col: Column, idx: number, event: KeyboardEvent) {
		const key = colKey(col, idx);
		if (event.key === 'ArrowLeft' || event.key === 'ArrowRight') {
			event.preventDefault();
			event.stopPropagation();
			const base = ensureSnapshottedWidths();
			const step = event.shiftKey ? 48 : 16;
			const delta = event.key === 'ArrowRight' ? step : -step;
			const nextW = Math.max(72, Math.min(720, Math.round((base[key] ?? 140) + delta)));
			columnWidths = { ...base, [key]: nextW };
			saveColumnWidths(resolvedStorageKey, columnWidths);
			statusAnnouncement = `${col.header} column width ${nextW} pixels`;
		} else if (event.key === 'Enter' || event.key === ' ') {
			event.preventDefault();
			event.stopPropagation();
			const base = ensureSnapshottedWidths();
			const ideal = measureAutoFitColumnWidth(tableRef, idx + (selectable ? 1 : 0), 72, 560);
			columnWidths = { ...base, [key]: ideal };
			saveColumnWidths(resolvedStorageKey, columnWidths);
			statusAnnouncement = `Auto-fitted ${col.header} column to ${ideal} pixels`;
		}
	}

	function resetColumnWidths() {
		columnWidths = {};
		clearColumnWidths(resolvedStorageKey);
		statusAnnouncement = 'Reset all column widths to default';
	}

	// AG Grid-style column header filter popover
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

	let clientPage = $state(1);
	let clientPageSize = $state(20);

	const isServerPaginated = $derived(serverSide || Boolean(onPageChange));
	const isManualFiltering = $derived(serverSide || Boolean(onFilterChange));
	const isManualSorting = $derived(serverSide || Boolean(onSortChange));
	const effectivePage = $derived(isServerPaginated ? currentPage : clientPage);
	const effectivePageSize = $derived(isServerPaginated ? pageSize : clientPageSize);

	function colKey(col: Column, idx: number): string {
		return col.accessorKey ? String(col.accessorKey) : `col-${idx}`;
	}

	function isActionCol(col: Column): boolean {
		const k = String(col.accessorKey ?? '').toLowerCase();
		return k === 'id' || k === 'actions' || col.header.toLowerCase() === 'actions';
	}

	function isSortable(col: Column): boolean {
		if (col.sortable !== undefined) return col.sortable;
		return Boolean(col.accessorKey) && !isActionCol(col);
	}

	function isFilterable(col: Column): boolean {
		if (col.filterable !== undefined) return col.filterable;
		return Boolean(col.accessorKey) && !isActionCol(col);
	}

	function getCellVal(row: T, col: Column): unknown {
		if (!col.accessorKey) return '';
		return row[col.accessorKey as keyof T];
	}

	const activeFilterEntries = $derived(
		Object.entries(columnFilters)
			.filter(([, v]) => v && v.trim() !== '')
			.map(([key, val]) => {
				const idx = columns.findIndex((c, i) => colKey(c, i) === key);
				return { key, val, label: idx >= 0 ? columns[idx].header : key };
			})
	);
	const activeFilterCount = $derived(activeFilterEntries.length);

	const openFilterCol = $derived.by(() => {
		if (!openFilterKey) return null;
		const idx = columns.findIndex((c, i) => colKey(c, i) === openFilterKey);
		return idx >= 0 ? { col: columns[idx], key: openFilterKey } : null;
	});

	const autoSelectOptions = $derived.by(() => {
		const map: Record<string, string[]> = {};
		columns.forEach((col, idx) => {
			if (col.filterType === 'select') {
				const key = colKey(col, idx);
				if (col.filterOptions && col.filterOptions.length > 0) {
					map[key] = col.filterOptions;
				} else if (col.accessorKey) {
					const set = new Set<string>();
					for (const row of data) {
						const val = getCellVal(row, col);
						if (val !== null && val !== undefined && String(val).trim() !== '') {
							set.add(String(val));
						}
					}
					map[key] = Array.from(set).sort((a, b) => collator.compare(a, b));
				}
			}
		});
		return map;
	});

	function parseNumberExpr(raw: string): { op: '=' | '>' | '>=' | '<' | '<='; val: string } {
		const s = (raw || '').trim();
		if (s.startsWith('>=')) return { op: '>=', val: s.slice(2).trim() };
		if (s.startsWith('<=')) return { op: '<=', val: s.slice(2).trim() };
		if (s.startsWith('>')) return { op: '>', val: s.slice(1).trim() };
		if (s.startsWith('<')) return { op: '<', val: s.slice(1).trim() };
		if (s.startsWith('=')) return { op: '=', val: s.slice(1).trim() };
		return { op: '>=', val: s };
	}

	async function openFilterPopover(col: Column, key: string, event: MouseEvent) {
		event.stopPropagation();
		if (openFilterKey === key) {
			openFilterKey = null;
			return;
		}
		const btn = event.currentTarget as HTMLElement;
		const rect = btn.getBoundingClientRect();
		const popWidth = 264;
		const margin = 10;
		const vh = window.innerHeight;
		const estimatedHeight = col.filterType === 'select' ? 250 : 185;
		const left = Math.max(margin, Math.min(rect.right - popWidth, window.innerWidth - popWidth - margin));
		const top =
			rect.bottom + 8 + estimatedHeight > vh - margin && rect.top - estimatedHeight - 8 > margin
				? rect.top - estimatedHeight - 8
				: Math.max(margin, Math.min(rect.bottom + 8, vh - estimatedHeight - margin));
		popoverCoords = { top, left };

		const currentVal = columnFilters[key] ?? '';
		if (col.filterType === 'number') {
			const parsed = parseNumberExpr(currentVal);
			draftNumOp = parsed.op;
			draftNumVal = parsed.val;
		} else {
			draftText = currentVal;
		}
		openFilterKey = key;
		await tick();
		filterInputRef?.focus();
	}

	function applyColFilter(key: string, val: string) {
		const next = { ...columnFilters };
		if (val.trim() === '') delete next[key];
		else next[key] = val.trim();
		columnFilters = next;
		if (!isServerPaginated) clientPage = 1;
		onFilterChange?.(next);
	}

	function commitPopover() {
		if (!openFilterCol) return;
		if (openFilterCol.col.filterType === 'number') {
			const v = String(draftNumVal ?? '').trim();
			applyColFilter(openFilterCol.key, v ? `${draftNumOp}${v}` : '');
		} else {
			applyColFilter(openFilterCol.key, String(draftText ?? ''));
		}
		openFilterKey = null;
	}

	const filteredData = $derived.by(() => {
		if (isManualFiltering) return data;

		const q = !onSearchChange ? quickFilter.trim().toLowerCase() : '';
		const activeEntries = Object.entries(columnFilters).filter(([, v]) => v && v.trim() !== '');
		if (!q && activeEntries.length === 0) return data;

		return data.filter((row) => {
			if (q) {
				let match = false;
				for (const col of columns) {
					if (isActionCol(col) || !col.accessorKey) continue;
					const val = String(getCellVal(row, col) ?? '').toLowerCase();
					if (val.includes(q)) {
						match = true;
						break;
					}
				}
				if (!match) return false;
			}

			for (const [key, filterVal] of activeEntries) {
				const colIdx = columns.findIndex((c, i) => colKey(c, i) === key);
				if (colIdx === -1) continue;
				const col = columns[colIdx];
				const cellStr = String(getCellVal(row, col) ?? '');
				const trimmed = filterVal.trim();
				if (col.filterType === 'select') {
					if (cellStr.toLowerCase() !== trimmed.toLowerCase()) return false;
				} else if (col.filterType === 'number') {
					const n = Number(cellStr);
					if (trimmed.startsWith('>=')) {
						if (!Number.isFinite(n) || n < Number(trimmed.slice(2))) return false;
					} else if (trimmed.startsWith('<=')) {
						if (!Number.isFinite(n) || n > Number(trimmed.slice(2))) return false;
					} else if (trimmed.startsWith('>')) {
						if (!Number.isFinite(n) || n <= Number(trimmed.slice(1))) return false;
					} else if (trimmed.startsWith('<')) {
						if (!Number.isFinite(n) || n >= Number(trimmed.slice(1))) return false;
					} else if (trimmed.startsWith('=')) {
						if (!Number.isFinite(n) || n !== Number(trimmed.slice(1))) return false;
					} else if (!cellStr.toLowerCase().includes(trimmed.toLowerCase())) {
						return false;
					}
				} else {
					if (!cellStr.toLowerCase().includes(trimmed.toLowerCase())) return false;
				}
			}
			return true;
		});
	});

	const sortedData = $derived.by(() => {
		if (isManualSorting || !sortState) return filteredData;
		const col = columns.find((c, i) => colKey(c, i) === sortState?.key);
		if (!col) return filteredData;

		const factor = sortState.direction === 'ascending' ? 1 : -1;
		const isNum = col.type === 'number' || col.type === 'currency' || col.type === 'date';

		const decorated = filteredData.map((row, idx) => {
			const raw = getCellVal(row, col);
			let val: string | number = '';
			if (col.type === 'date') {
				const ts = raw ? Date.parse(String(raw)) : Number.NEGATIVE_INFINITY;
				val = Number.isNaN(ts) ? Number.NEGATIVE_INFINITY : ts;
			} else if (isNum) {
				const n = Number(raw);
				val = Number.isFinite(n) ? n : Number.NEGATIVE_INFINITY;
			} else {
				val = String(raw ?? '');
			}
			return { row, idx, val };
		});

		decorated.sort((a, b) => {
			if (isNum) {
				const diff = Number(a.val) - Number(b.val);
				return diff !== 0 ? diff * factor : a.idx - b.idx;
			}
			const cmp = collator.compare(String(a.val), String(b.val));
			return cmp !== 0 ? cmp * factor : a.idx - b.idx;
		});

		return decorated.map((d) => d.row);
	});

	const effectiveTotal = $derived(
		isServerPaginated ? (totalItems ?? sortedData.length) : sortedData.length
	);
	const totalPages = $derived(
		Math.max(1, Math.ceil(effectiveTotal / Math.max(1, effectivePageSize)))
	);

	$effect(() => {
		if (!isServerPaginated && clientPage > totalPages) {
			clientPage = totalPages;
		}
	});

	const displayRows = $derived.by(() => {
		if (isServerPaginated) return sortedData;
		const start = (Math.min(clientPage, totalPages) - 1) * clientPageSize;
		return sortedData.slice(start, start + clientPageSize);
	});

	function toggleSort(col: Column, idx: number) {
		if (!isSortable(col)) return;
		if (Date.now() - lastResizeEndAt < 180) return;
		const key = colKey(col, idx);
		const nextDir =
			sortState?.key === key && sortState.direction === 'ascending' ? 'descending' : 'ascending';
		sortState = { key, direction: nextDir };
		onSortChange?.(sortState);
		statusAnnouncement = `Sorted by ${col.header}, ${nextDir}, ${effectiveTotal} ${itemLabel}`;
	}

	function handleQuickSearch(val: string) {
		quickFilter = val;
		if (!isServerPaginated) clientPage = 1;
		if (onSearchChange) {
			if (searchTimer) clearTimeout(searchTimer);
			searchTimer = setTimeout(() => onSearchChange?.(val), 260);
		}
	}

	function clearFilters() {
		if (searchTimer) clearTimeout(searchTimer);
		columnFilters = {};
		openFilterKey = null;
		const hadSearch = Boolean(quickFilter);
		quickFilter = '';
		if (!isServerPaginated) clientPage = 1;
		onFilterChange?.({});
		if (hadSearch) onSearchChange?.('');
	}

	function handlePageChange(next: number) {
		if (isServerPaginated) onPageChange?.(next);
		else clientPage = next;
	}

	function handlePageSizeChange(next: number) {
		if (isServerPaginated) onPageSizeChange?.(next);
		else {
			clientPageSize = next;
			clientPage = 1;
		}
	}

	function handleWindowClick(event: MouseEvent) {
		const target = event.target as HTMLElement | null;
		if (
			openFilterKey &&
			popoverRef &&
			!popoverRef.contains(target) &&
			!target?.closest(`[data-et-filter-btn="${uid}"]`)
		) {
			openFilterKey = null;
		}
	}

	function handleWindowKeydown(event: KeyboardEvent) {
		if (event.key === 'Escape') openFilterKey = null;
	}
</script>

<svelte:window onclick={handleWindowClick} onkeydown={handleWindowKeydown} />

<div
	class="glass-panel flex w-full flex-col overflow-hidden"
	class:et-is-resizing={resizingKey !== null}
	data-density={density}
>
	<div role="status" class="et-sr-only">{statusAnnouncement}</div>

	<div class="flex flex-wrap items-center justify-between gap-2 border-b border-border/70 bg-card/45 px-4 py-2.5">
		<div class="relative min-w-[200px] max-w-xs flex-1">
			<Search
				class="pointer-events-none absolute top-1/2 left-2.5 h-3.5 w-3.5 -translate-y-1/2 text-muted-foreground"
				aria-hidden="true"
			/>
			<input
				type="search"
				value={quickFilter}
				oninput={(e) => handleQuickSearch((e.currentTarget as HTMLInputElement).value)}
				placeholder={onSearchChange ? 'Search by name, SKU, barcode…' : 'Quick filter rows…'}
				aria-label="Filter table rows"
				class="glass-input h-8.5 w-full pr-7 pl-8 text-xs"
			/>
			{#if quickFilter}
				<button
					type="button"
					onclick={() => handleQuickSearch('')}
					aria-label="Clear search"
					class="absolute top-1/2 right-1.5 -translate-y-1/2 rounded p-0.5 text-muted-foreground hover:bg-muted hover:text-foreground"
				>
					<X class="h-3 w-3" aria-hidden="true" />
				</button>
			{/if}
		</div>

		<div class="flex items-center gap-1.5">
			{#if activeFilterCount > 0 || quickFilter}
				<button
					type="button"
					onclick={clearFilters}
					class="inline-flex h-8.5 items-center gap-1 rounded-lg border border-primary/30 bg-primary/8 px-2.5 text-xs font-medium text-primary hover:bg-primary/14"
				>
					<X class="h-3 w-3" aria-hidden="true" />
					Clear{activeFilterCount > 0 ? ` (${activeFilterCount})` : ''}
				</button>
			{/if}

			{#if hasCustomWidths}
				<button
					type="button"
					onclick={resetColumnWidths}
					title="Reset column widths to default"
					aria-label="Reset column widths"
					class="inline-flex h-8.5 items-center gap-1 rounded-lg border border-border bg-card px-2.5 text-xs font-medium text-muted-foreground transition hover:border-primary/30 hover:text-foreground"
				>
					<RotateCcw class="h-3.5 w-3.5" aria-hidden="true" />
					<span class="hidden sm:inline">Reset widths</span>
				</button>
			{/if}

			<button
				type="button"
				onclick={() => (density = density === 'comfortable' ? 'compact' : 'comfortable')}
				title={density === 'comfortable' ? 'Switch to compact rows' : 'Switch to comfortable rows'}
				aria-label={density === 'comfortable' ? 'Compact density' : 'Comfortable density'}
				class="inline-flex h-8.5 w-8.5 items-center justify-center rounded-lg border border-border bg-card text-muted-foreground transition hover:border-primary/30 hover:text-foreground {density ===
				'compact'
					? 'border-primary/35 bg-primary/8 text-primary'
					: ''}"
			>
				<Rows3 class="h-3.5 w-3.5" aria-hidden="true" />
			</button>
		</div>
	</div>

	{#if activeFilterEntries.length > 0}
		<div class="flex flex-wrap items-center gap-1.5 border-b border-border/60 bg-primary/[0.03] px-4 py-2 text-xs">
			<span class="mr-1 text-[11px] font-semibold tracking-wider text-muted-foreground uppercase">Filters</span>
			{#each activeFilterEntries as chip (chip.key)}
				<span class="inline-flex items-center gap-1.5 rounded-full border border-primary/25 bg-card px-2.5 py-0.5 text-xs font-medium text-foreground shadow-2xs">
					<span class="text-muted-foreground">{chip.label}:</span>
					<span class="font-semibold text-primary">{chip.val}</span>
					<button
						type="button"
						aria-label={`Remove ${chip.label} filter`}
						onclick={() => applyColFilter(chip.key, '')}
						class="-mr-1 inline-flex h-4 w-4 items-center justify-center rounded-full text-muted-foreground hover:bg-danger/10 hover:text-danger"
					>
						<X class="h-3 w-3" aria-hidden="true" />
					</button>
				</span>
			{/each}
			<button
				type="button"
				onclick={clearFilters}
				class="ml-auto text-[11px] font-medium text-muted-foreground hover:text-danger hover:underline"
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
		class="custom-scrollbar relative overflow-x-auto outline-none focus-visible:ring-2 focus-visible:ring-inset focus-visible:ring-primary/40"
	>
		{#if resizingKey && guideLeft !== null}
			<div class="et-resize-guide" style="left: {guideLeft}px;" aria-hidden="true"></div>
		{/if}
		<table
			bind:this={tableRef}
			class="et-table glass-table min-w-[36rem]"
			class:et-table-fixed={hasCustomWidths}
			style={hasCustomWidths ? `width: max(100%, ${totalCustomWidth}px);` : undefined}
		>
			<caption id={captionId} class="et-sr-only">{caption}</caption>
			{#if hasCustomWidths}
				<colgroup>
					{#if selectable}
						<col style="width: 48px;" />
					{/if}
					{#each columns as col, idx (colKey(col, idx))}
						{@const key = colKey(col, idx)}
						<col style={columnWidths[key] ? `width: ${columnWidths[key]}px;` : undefined} />
					{/each}
				</colgroup>
			{/if}
			<thead>
				<tr>
					{#if selectable}
						<th scope="col" class="w-12 px-3!">
							<Checkbox
								checked={allSelected}
								indeterminate={someSelected && !allSelected}
								onCheckedChange={() => onSelectAll?.()}
							/>
						</th>
					{/if}
					{#each columns as col, idx (colKey(col, idx))}
						{@const key = colKey(col, idx)}
						{@const sortable = isSortable(col)}
						{@const filterable = isFilterable(col)}
						{@const isSorted = sortState?.key === key}
						{@const isRight = col.class?.includes('text-right')}
						{@const hasFilter = Boolean(columnFilters[key])}
						<th
							scope="col"
							data-type={col.type ?? 'text'}
							aria-sort={isSorted ? sortState?.direction : undefined}
							class={col.class ?? ''}
						>
							<div class="et-th-inner {isRight ? 'justify-end' : 'justify-between'}">
								{#if sortable}
									<button
										type="button"
										{...{ 'aria-description': 'Sortable' }}
										onclick={() => toggleSort(col, idx)}
										class="et-sort-btn {isRight ? 'justify-end' : 'justify-start'}"
									>
										<span class="truncate">{col.header}</span>
										<svg
											class="et-sort-icon"
											viewBox="0 0 12 14"
											width="11"
											height="13"
											aria-hidden="true"
											focusable="false"
										>
											<path class="et-arrow-up" d="M6 1.5L9.5 5.5H2.5L6 1.5Z" fill="currentColor" />
											<path
												class="et-arrow-down"
												d="M6 12.5L2.5 8.5H9.5L6 12.5Z"
												fill="currentColor"
											/>
										</svg>
									</button>
								{:else}
									<span class="et-th-label truncate">{col.header}</span>
								{/if}

								{#if filterable}
									<button
										type="button"
										data-et-filter-btn={uid}
										onclick={(e) => void openFilterPopover(col, key, e)}
										aria-label={`Filter by ${col.header}`}
										aria-expanded={openFilterKey === key}
										aria-haspopup="dialog"
										title={`Filter ${col.header}`}
										class="et-filter-btn {hasFilter || openFilterKey === key ? 'et-filter-btn-active' : ''}"
									>
										<ListFilter class="h-3.5 w-3.5" aria-hidden="true" />
										{#if hasFilter}
											<span class="et-filter-dot" aria-hidden="true"></span>
										{/if}
									</button>
								{/if}
							</div>
							<div
								role="separator"
								aria-orientation="vertical"
								aria-label={`Resize ${col.header} column`}
								aria-valuenow={columnWidths[key]}
								tabindex="0"
								title="Drag to resize · Double-click to auto-fit"
								class="et-resizer {resizingKey === key ? 'et-resizer-active' : ''}"
								onpointerdown={(e) => startColumnResize(col, idx, e)}
								onpointermove={(e) => moveColumnResize(idx, e)}
								onpointerup={endColumnResize}
								onpointercancel={endColumnResize}
								ondblclick={(e) => autoFitColumn(col, idx, e)}
								onclick={(e) => e.stopPropagation()}
								onkeydown={(e) => handleResizeKeydown(col, idx, e)}
							></div>
						</th>
					{/each}
				</tr>
			</thead>
			<tbody>
				{#if loading}
					{#each Array(Math.min(effectivePageSize, 6)) as _, i (i)}
						<tr>
							{#if selectable}
								<td></td>
							{/if}
							{#each columns as _, ci (ci)}
								<td>
									<div
										class="h-3.5 w-full animate-pulse rounded-md bg-muted"
										style="animation-delay: {i * 60}ms"
									></div>
								</td>
							{/each}
						</tr>
					{/each}
				{:else if displayRows.length === 0}
					<tr>
						<td
							colspan={columns.length + (selectable ? 1 : 0)}
							class="px-4 py-12 text-center text-sm text-muted-foreground"
						>
							<p class="font-medium text-foreground">No matching records</p>
							{#if activeFilterCount > 0 || quickFilter}
								<button
									type="button"
									onclick={clearFilters}
									class="btn-soft mt-2 inline-flex items-center px-3 py-1 text-xs"
								>
									Reset filters
								</button>
							{/if}
						</td>
					</tr>
				{:else}
					{#each displayRows as row, i (row?.ID ?? i)}
						<tr
							data-row-key={String(row?.ID ?? i)}
							data-sku={(row as any)?.SKU || undefined}
							class={onRowClick ? 'cursor-pointer' : ''}
							onclick={() => onRowClick?.(row)}
						>
							{#if children}
								{@render children(row)}
							{:else}
								{#each columns as col, ci (ci)}
									<td class={col.class ?? ''}>
										{#if col.accessorKey}
											{row[col.accessorKey as keyof T]}
										{/if}
									</td>
								{/each}
							{/if}
						</tr>
					{/each}
				{/if}
			</tbody>
		</table>
	</div>

	<Pagination
		page={effectivePage}
		pageSize={effectivePageSize}
		totalItems={effectiveTotal}
		{loading}
		{itemLabel}
		onPageChange={handlePageChange}
		onPageSizeChange={!isServerPaginated || onPageSizeChange ? handlePageSizeChange : undefined}
	/>
</div>

{#if openFilterCol}
	<div
		use:portal
		bind:this={popoverRef}
		role="dialog"
		aria-label={`Filter ${openFilterCol.col.header}`}
		style="top: {popoverCoords.top}px; left: {popoverCoords.left}px; width: 264px;"
		class="glass-float fixed z-[220] rounded-xl p-3 shadow-xl"
	>
		<div class="mb-2.5 flex items-center justify-between gap-2">
			<span class="text-xs font-semibold text-foreground">Filter {openFilterCol.col.header}</span>
			<button
				type="button"
				onclick={() => (openFilterKey = null)}
				aria-label="Close filter menu"
				class="inline-flex h-6 w-6 items-center justify-center rounded-md text-muted-foreground hover:bg-muted hover:text-foreground"
			>
				<X class="h-3.5 w-3.5" aria-hidden="true" />
			</button>
		</div>

		{#if openFilterCol.col.filterType === 'select'}
			<div class="max-h-56 space-y-0.5 overflow-y-auto pr-0.5">
				<button
					type="button"
					onclick={() => {
						if (openFilterCol) applyColFilter(openFilterCol.key, '');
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
				{#each autoSelectOptions[openFilterCol.key] ?? [] as opt (opt)}
					{@const active = columnFilters[openFilterCol.key] === opt}
					<button
						type="button"
						onclick={() => {
							if (openFilterCol) applyColFilter(openFilterCol.key, opt);
							openFilterKey = null;
						}}
						class="flex w-full items-center justify-between rounded-lg px-2.5 py-2 text-left text-xs font-medium transition {active
							? 'bg-primary/12 text-primary'
							: 'text-foreground/90 hover:bg-muted/70'}"
					>
						<span class="truncate">{opt}</span>
						{#if active}
							<Check class="h-3.5 w-3.5 shrink-0 text-primary" aria-hidden="true" />
						{/if}
					</button>
				{/each}
			</div>
		{:else if openFilterCol.col.filterType === 'number'}
			<form
				onsubmit={(e) => {
					e.preventDefault();
					commitPopover();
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
					aria-label={`Filter value for ${openFilterCol.col.header}`}
					class="glass-input num-mono h-9 w-full px-3 text-xs"
				/>
				<div class="flex items-center justify-between gap-2 pt-1">
					<button
						type="button"
						onclick={() => {
							if (openFilterCol) applyColFilter(openFilterCol.key, '');
							openFilterKey = null;
						}}
						class="h-8 rounded-lg px-2.5 text-xs font-medium text-muted-foreground hover:bg-muted hover:text-foreground"
					>
						Reset
					</button>
					<button type="submit" class="btn-soothe h-8 px-3.5 text-xs font-semibold">Apply</button>
				</div>
			</form>
		{:else}
			<form
				onsubmit={(e) => {
					e.preventDefault();
					commitPopover();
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
						placeholder="Contains…"
						aria-label={`Filter ${openFilterCol.col.header}`}
						class="glass-input h-9 w-full pr-7 pl-8 text-xs"
					/>
				</div>
				<div class="flex items-center justify-between gap-2 pt-1">
					<button
						type="button"
						onclick={() => {
							if (openFilterCol) applyColFilter(openFilterCol.key, '');
							openFilterKey = null;
						}}
						class="h-8 rounded-lg px-2.5 text-xs font-medium text-muted-foreground hover:bg-muted hover:text-foreground"
					>
						Reset
					</button>
					<button type="submit" class="btn-soothe h-8 px-3.5 text-xs font-semibold">Apply</button>
				</div>
			</form>
		{/if}
	</div>
{/if}

<style>
	.et-sr-only {
		position: absolute;
		width: 1px;
		height: 1px;
		overflow: hidden;
		clip-path: inset(50%);
		white-space: nowrap;
	}

	.et-is-resizing {
		user-select: none;
		cursor: col-resize;
	}

	.et-table-fixed {
		table-layout: fixed;
	}

	.et-table-fixed tbody td {
		overflow: hidden;
		text-overflow: ellipsis;
	}

	.et-table-fixed :global(tbody td [class*='max-w-']) {
		max-width: 100%;
	}

	.et-table thead {
		position: sticky;
		inset-block-start: 0;
		z-index: 5;
	}

	.et-table thead th {
		position: relative;
		padding: 0;
		user-select: none;
		background: hsl(var(--card) / 0.96);
		backdrop-filter: blur(8px);
	}

	.et-th-inner {
		display: flex;
		align-items: center;
		gap: 0.25rem;
		min-width: 0;
		min-height: 2.35rem;
		padding-inline: 0.25rem 0.45rem;
	}

	.et-th-label {
		display: inline-flex;
		align-items: center;
		min-width: 0;
		padding: 0.55rem 0.5rem;
		white-space: nowrap;
	}

	.et-sort-btn {
		display: inline-flex;
		align-items: center;
		gap: 0.3rem;
		min-width: 0;
		overflow: hidden;
		min-height: 2.15rem;
		padding: 0.45rem 0.5rem;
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

	.et-resizer {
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

	.et-resizer::after {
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

	.et-table thead th:hover .et-resizer::after,
	.et-resizer:hover::after,
	.et-resizer:focus-visible::after {
		opacity: 1;
	}

	.et-resizer:hover::after,
	.et-resizer:focus-visible::after {
		height: 76%;
		background: hsl(var(--primary) / 0.65);
	}

	.et-resizer-active::after {
		opacity: 1 !important;
		height: 100% !important;
		width: 2.5px;
		background: hsl(var(--primary)) !important;
	}

	.et-resizer:focus-visible {
		outline: none;
	}

	.et-resize-guide {
		position: absolute;
		top: 0;
		bottom: 0;
		width: 2px;
		z-index: 20;
		pointer-events: none;
		background: hsl(var(--primary) / 0.72);
		box-shadow: 0 0 0 1px hsl(var(--primary) / 0.18);
	}

	.et-sort-btn:hover {
		color: hsl(var(--foreground));
		background: hsl(var(--primary) / 0.06);
	}

	.et-sort-btn:focus-visible {
		outline: 2px solid hsl(var(--primary));
		outline-offset: -1px;
	}

	.et-sort-icon {
		flex-shrink: 0;
		opacity: 0.38;
	}

	.et-table thead th[aria-sort] .et-sort-btn {
		color: hsl(var(--primary));
	}

	.et-table thead th[aria-sort] .et-sort-icon {
		opacity: 1;
	}

	.et-table thead th[aria-sort='ascending'] .et-arrow-down {
		opacity: 0.2;
	}

	.et-table thead th[aria-sort='descending'] .et-arrow-up {
		opacity: 0.2;
	}

	.et-filter-btn {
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

	.et-table thead th:hover .et-filter-btn,
	.et-filter-btn:focus-visible {
		opacity: 1;
	}

	.et-filter-btn:hover {
		color: hsl(var(--foreground));
		background: hsl(var(--muted));
		border-color: hsl(var(--border));
	}

	.et-filter-btn-active {
		opacity: 1;
		color: hsl(var(--primary));
		background: hsl(var(--primary) / 0.12);
		border-color: hsl(var(--primary) / 0.28);
	}

	.et-filter-dot {
		position: absolute;
		top: 2px;
		right: 2px;
		width: 5px;
		height: 5px;
		border-radius: 9999px;
		background: hsl(var(--primary));
	}

	:global([data-density='compact']) .et-table tbody td {
		padding-top: 0.48rem;
		padding-bottom: 0.48rem;
		font-size: 0.8125rem;
	}
</style>
