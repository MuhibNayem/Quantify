<script lang="ts">
	import { DateRangeInput } from '$lib/components/ui/date-input';
	import { onMount } from 'svelte';
	import { goto } from '$app/navigation';
	import { auditApi } from '$lib/api/resources';
	import { auth } from '$lib/stores/auth';
	import { cn, formatDate } from '$lib/utils';
	import { Button } from '$lib/components/ui/button';
	import { Input } from '$lib/components/ui/input';
	import TimeAgo from '$lib/components/ui/time-ago.svelte';
	import EmptyState from '$lib/components/ui/empty-state.svelte';
	import { DataGrid, type DataGridColumn, type DataGridSort } from '$lib/components/ui/data-grid';
	import {
		ShieldCheck,
		ChevronDown,
		Download,
		ArrowRight
	} from 'lucide-svelte';
	import { toast } from 'svelte-sonner';
	import type { AuditLog } from '$lib/types';

	let logs = $state<AuditLog[]>([]);
	let loading = $state(true);
	let total = $state(0);
	let page = $state(1);
	let limit = $state(20);

	let searchQuery = $state('');
	let start = $state('');
	let end = $state('');
	let columnFilters = $state<Record<string, string>>({});
	let sortState = $state<DataGridSort>({ key: 'timestamp', direction: 'descending' });

	let expandedId = $state<number | null>(null);

	const actionOptions = [
		{ value: 'CREATE', label: 'Create' },
		{ value: 'UPDATE', label: 'Update' },
		{ value: 'DELETE', label: 'Delete' },
		{ value: 'VOID', label: 'Void' },
		{ value: 'DISCOUNT', label: 'Discount' },
		{ value: 'SETTING_UPDATED', label: 'Setting Updated' },
		{ value: 'ROLE_PERMISSIONS_UPDATED', label: 'Role Permissions Updated' }
	];

	const entityOptions = [
		{ value: 'Product', label: 'Product' },
		{ value: 'Order', label: 'Order' },
		{ value: 'User', label: 'User' },
		{ value: 'Settings', label: 'Settings' },
		{ value: 'Role', label: 'Role' }
	];

	const columns: DataGridColumn<AuditLog>[] = [
		{
			key: 'expand',
			label: '',
			sortable: false,
			filterable: false,
			hideable: false,
			headerClass: 'w-8'
		},
		{
			key: 'timestamp',
			label: 'Timestamp',
			type: 'date',
			filterable: false,
			accessor: (l) => l.Timestamp
		},
		{
			key: 'user',
			label: 'User',
			type: 'text',
			align: 'left',
			filterPlaceholder: 'Username, email, or ID…',
			accessor: (l) => l.User?.Username || `User #${l.UserID}`
		},
		{
			key: 'action',
			label: 'Action',
			type: 'text',
			filterType: 'select',
			filterOptions: actionOptions,
			accessor: (l) => l.Action
		},
		{
			key: 'entity',
			label: 'Entity',
			type: 'text',
			filterType: 'select',
			filterOptions: entityOptions,
			accessor: (l) => l.Entity
		},
		{
			key: 'entityId',
			label: 'Entity ID',
			type: 'text',
			accessor: (l) => l.EntityID
		},
		{
			key: 'changes',
			label: 'Changes',
			type: 'text',
			sortable: false,
			filterable: false,
			accessor: (l) => `${parseChanges(l.Changes).length} fields`
		},
		{
			key: 'ip',
			label: 'IP Address',
			type: 'text',
			sortable: false,
			filterable: false,
			accessor: (l) => l.IPAddress || '—'
		}
	];

	$effect(() => {
		if (!auth.hasPermission('reports.financial')) {
			toast.error('Access Denied', {
				description: 'You do not have permission to view the audit trail.'
			});
			goto('/');
		}
	});

	onMount(() => {
		void loadLogs();
	});

	async function loadLogs() {
		loading = true;
		try {
			const params: {
				action?: string;
				entity?: string;
				entityId?: string;
				q?: string;
				user?: string;
				start?: string;
				end?: string;
				sortBy?: string;
				sortDir?: string;
				page?: number;
				limit?: number;
			} = { page, limit };

			if (searchQuery.trim()) params.q = searchQuery.trim();
			if (columnFilters.action?.trim()) params.action = columnFilters.action.trim();
			if (columnFilters.entity?.trim()) params.entity = columnFilters.entity.trim();
			if (columnFilters.entityId?.trim()) params.entityId = columnFilters.entityId.trim();
			if (columnFilters.user?.trim()) params.user = columnFilters.user.trim();
			if (start) params.start = new Date(`${start}T00:00:00Z`).toISOString();
			if (end) params.end = new Date(`${end}T23:59:59Z`).toISOString();
			if (sortState) {
				params.sortBy = sortState.key;
				params.sortDir = sortState.direction === 'ascending' ? 'asc' : 'desc';
			}

			const res = await auditApi.list(params);
			logs = res.data || res.items || [];
			total = Number(res.total ?? logs.length);
		} catch (e: any) {
			console.error(e);
			toast.error('Failed to load audit logs', {
				description: e?.response?.data?.error || e.message
			});
		} finally {
			loading = false;
		}
	}

	function toggleExpand(id: number) {
		expandedId = expandedId === id ? null : id;
	}

	function getActionColor(action: string) {
		switch (action) {
			case 'CREATE':
				return 'badge-success';
			case 'UPDATE':
			case 'SETTING_UPDATED':
			case 'ROLE_PERMISSIONS_UPDATED':
				return 'badge-info';
			case 'DELETE':
				return 'badge-danger';
			case 'VOID':
			case 'DISCOUNT':
				return 'badge-warning';
			default:
				return 'badge-neutral';
		}
	}

	function parseChanges(json: string): { key: string; from?: unknown; to?: unknown }[] {
		if (!json) return [];
		try {
			const obj = JSON.parse(json);
			if (obj && typeof obj === 'object' && obj.old && obj.new) {
				return Object.keys(obj.new).map((key) => ({
					key,
					from: obj.old[key],
					to: obj.new[key]
				}));
			}
			return Object.entries(obj).map(([key, to]) => ({ key, to }));
		} catch {
			return [];
		}
	}

	function formatValue(value: unknown): string {
		if (value === null || value === undefined) return '—';
		if (typeof value === 'object') return JSON.stringify(value);
		return String(value);
	}

	function exportCsv() {
		if (logs.length === 0) {
			toast.error('Nothing to export');
			return;
		}
		const headers = [
			'ID',
			'Timestamp',
			'Action',
			'Entity',
			'EntityID',
			'User',
			'Email',
			'IPAddress',
			'UserAgent',
			'Changes'
		];
		const escape = (val: unknown) => {
			const s = val === null || val === undefined ? '' : String(val);
			return `"${s.replace(/"/g, '""')}"`;
		};
		const rows = logs.map((log) =>
			[
				log.ID,
				log.Timestamp,
				log.Action,
				log.Entity,
				log.EntityID,
				log.User?.Username || '',
				log.User?.Email || '',
				log.IPAddress,
				log.UserAgent,
				log.Changes
			]
				.map(escape)
				.join(',')
		);
		const csv = [headers.map(escape).join(','), ...rows].join('\n');
		const blob = new Blob([csv], { type: 'text/csv;charset=utf-8;' });
		const url = URL.createObjectURL(blob);
		const a = document.createElement('a');
		a.href = url;
		a.download = `audit-logs-${new Date().toISOString().slice(0, 10)}.csv`;
		a.click();
		URL.revokeObjectURL(url);
		toast.success('Audit logs exported');
	}
</script>

<div class="w-full py-2">
	<div class="mx-auto max-w-7xl space-y-6">
		<header class="page-header">
			<div class="min-w-0">
				<h1 class="page-title">Audit Trail</h1>
				<p class="page-sub">Track every action and change across the system with server-side filtering</p>
			</div>
			<Button
				variant="outline"
				class="h-10 gap-2 px-4 text-sm shadow-none"
				onclick={exportCsv}
				disabled={loading || logs.length === 0}
			>
				<Download class="h-4 w-4" />
				Export Full CSV
			</Button>
		</header>

		<DataGrid
			caption="Audit Trail"
			rows={logs}
			{columns}
			getRowKey={(l) => l.ID}
			{loading}
			serverSide
			bind:page={page}
			bind:pageSize={limit}
			totalItems={total}
			bind:searchValue={searchQuery}
			searchPlaceholder="Search action, entity, user, IP…"
			defaultSort={{ key: 'timestamp', direction: 'descending' }}
			enableExport={false}
			itemLabel="events"
			onPageChange={(p) => {
				page = p;
				void loadLogs();
			}}
			onPageSizeChange={(s) => {
				limit = s;
				page = 1;
				void loadLogs();
			}}
			onSearchChange={(q) => {
				searchQuery = q;
				page = 1;
				void loadLogs();
			}}
			onFilterChange={(f) => {
				columnFilters = f;
				page = 1;
				void loadLogs();
			}}
			onSortChange={(s) => {
				sortState = s;
				page = 1;
				void loadLogs();
			}}
			onRefresh={() => void loadLogs()}
			onRowClick={(log) => toggleExpand(log.ID)}
			isRowExpanded={(log) => expandedId === log.ID}
		>
			{#snippet toolbarLeft()}
				<div class="flex flex-wrap items-center gap-1.5 text-xs">
					<DateRangeInput
						bind:from={start}
						bind:to={end}
						size="sm"
						class="w-60"
						ariaLabel="Activity period"
						onchange={() => {
							page = 1;
							void loadLogs();
						}}
					/>
				</div>
			{/snippet}

			{#snippet cell({ row: log, column })}
				{@const changes = parseChanges(log.Changes)}
				{#if column.key === 'expand'}
					<ChevronDown
						class={cn(
							'h-4 w-4 text-muted-foreground transition-transform',
							expandedId === log.ID && 'rotate-180'
						)}
					/>
				{:else if column.key === 'timestamp'}
					<span class="num-mono whitespace-nowrap text-xs text-muted-foreground">
						<TimeAgo date={log.Timestamp} />
					</span>
				{:else if column.key === 'user'}
					<div class="flex flex-col font-sans">
						<span class="font-semibold text-foreground">
							{log.User?.Username || `User #${log.UserID}`}
						</span>
						{#if log.User?.Email}
							<span class="text-xs text-muted-foreground">{log.User.Email}</span>
						{/if}
					</div>
				{:else if column.key === 'action'}
					<span class={cn(getActionColor(log.Action), 'tracking-wide uppercase')}>
						{log.Action}
					</span>
				{:else if column.key === 'entity'}
					<span class="font-medium text-foreground">{log.Entity}</span>
				{:else if column.key === 'entityId'}
					<span class="num-mono text-xs text-muted-foreground">#{log.EntityID}</span>
				{:else if column.key === 'changes'}
					{#if changes.length > 0}
						<span class="text-xs font-medium text-muted-foreground">
							{changes.length} field{changes.length === 1 ? '' : 's'} changed
						</span>
					{:else}
						<span class="text-xs text-muted-foreground">—</span>
					{/if}
				{:else if column.key === 'ip'}
					<span class="num-mono text-xs text-muted-foreground">{log.IPAddress || '—'}</span>
				{/if}
			{/snippet}

			{#snippet expandedRow({ row: log })}
				{@const changes = parseChanges(log.Changes)}
				<div class="space-y-4 px-6 py-4">
					{#if changes.length > 0}
						<div class="space-y-2">
							<p class="overline">Changes</p>
							<div class="grid gap-2 sm:grid-cols-2 lg:grid-cols-3">
								{#each changes as change (change.key)}
									<div class="rounded-md border border-border bg-card px-3 py-2">
										<p class="num-mono text-xs font-semibold text-muted-foreground">
											{change.key}
										</p>
										<div class="mt-1 flex flex-wrap items-center gap-2 text-sm">
											{#if change.from !== undefined}
												<span
													class="num-mono rounded bg-danger/10 px-1.5 py-0.5 text-xs text-danger line-through"
												>
													{formatValue(change.from)}
												</span>
												<ArrowRight class="h-3 w-3 text-muted-foreground" />
											{/if}
											<span class="num-mono rounded bg-success/10 px-1.5 py-0.5 text-xs text-success">
												{formatValue(change.to)}
											</span>
										</div>
									</div>
								{/each}
							</div>
						</div>
					{:else}
						<p class="text-sm text-muted-foreground">No structured changes recorded.</p>
					{/if}

					<div class="grid gap-3 text-xs text-muted-foreground sm:grid-cols-2">
						<div>
							<span class="font-semibold text-foreground">Full timestamp:</span>
							{formatDate(log.Timestamp)}
						</div>
						{#if log.UserAgent}
							<div class="truncate">
								<span class="font-semibold text-foreground">User agent:</span>
								{log.UserAgent}
							</div>
						{/if}
					</div>
				</div>
			{/snippet}

			{#snippet empty()}
				<EmptyState
					icon={ShieldCheck}
					title="No audit logs found"
					description="Try adjusting your date range, search query, or column header filters."
					actionLabel="Reset Filters"
					onAction={() => {
						searchQuery = '';
						start = '';
						end = '';
						columnFilters = {};
						page = 1;
						void loadLogs();
					}}
				/>
			{/snippet}
		</DataGrid>
	</div>
</div>
