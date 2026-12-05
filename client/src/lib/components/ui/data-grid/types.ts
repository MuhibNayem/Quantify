export type DataGridColumnType = 'text' | 'number' | 'date' | 'currency';

export type DataGridFilterType = 'text' | 'select' | 'number';

export type DataGridAlign = 'left' | 'right' | 'center';

export type SortDirection = 'ascending' | 'descending';

export type DataGridSort = {
	key: string;
	direction: SortDirection;
} | null;

export interface DataGridFilterOption {
	label: string;
	value: string;
}

export interface DataGridColumn<T = Record<string, unknown>> {
	key: string;
	label: string;
	/** Data type used for accurate numeric/date/text sorting (declared via data-type). */
	type?: DataGridColumnType;
	/** Raw value accessor used for default rendering, sorting, filtering, and CSV export. */
	accessor?: (row: T) => unknown;
	/** Whether the column header renders a sortable <button>. Defaults to true except for 'actions'. */
	sortable?: boolean;
	/** Optional override returning the raw comparable value (number/timestamp/string) for sorting. */
	sortValue?: (row: T) => string | number | Date | null | undefined;
	/** Whether the column supports an inline header filter. Defaults to true except for 'actions'. */
	filterable?: boolean;
	/** Control rendered in the header filter row. Defaults to 'text'. */
	filterType?: DataGridFilterType;
	/** Explicit select options when filterType === 'select'. Auto-derived from rows if omitted. */
	filterOptions?: DataGridFilterOption[];
	/** Optional override returning the string/number matched against the column header filter. */
	filterValue?: (row: T) => string | number | null | undefined;
	/** Placeholder for the header filter input. */
	filterPlaceholder?: string;
	/** Horizontal alignment of header and cells. Defaults to 'right' for number/currency, 'left' otherwise. */
	align?: DataGridAlign;
	/** Whether the column can be toggled in the Column Visibility menu. Defaults to true except for 'actions'. */
	hideable?: boolean;
	/** Hide the column initially until enabled by the user. */
	defaultHidden?: boolean;
	/** Optional CSS min-width (e.g. '10rem'). */
	minWidth?: string;
	/** Optional initial pixel width when column resizing is active. */
	width?: number;
	/** Optional minimum pixel width while resizing (defaults to parsed minWidth or 72px). */
	minWidthPx?: number;
	/** Optional maximum pixel width while resizing (defaults to 720px). */
	maxWidthPx?: number;
	/** Whether the user can drag-resize this column. Defaults to true. */
	resizable?: boolean;
	/** Optional extra classes for the <th>. */
	headerClass?: string;
	/** Optional extra classes for the <td>. */
	cellClass?: string;
	/** Optional override for CSV export value. */
	exportValue?: (row: T) => string | number | null | undefined;
}
