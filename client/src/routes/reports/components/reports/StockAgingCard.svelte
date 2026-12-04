<script lang="ts">
	import * as Tooltip from '$lib/components/ui/tooltip';
	import { Package, HelpCircle } from 'lucide-svelte';
	import { formatCurrency } from '$lib/utils';
	import { t } from '$lib/i18n';
	import { DataGrid, type DataGridColumn } from '$lib/components/ui/data-grid';

	type Props = {
		stockAgingFlat: any[];
	};

	let { stockAgingFlat }: Props = $props();

	const columns = $derived<DataGridColumn<any>[]>([
		{
			key: 'product',
			label: $t('reports.stock_aging.headers.product'),
			type: 'text',
			hideable: false,
			accessor: (item) => `${item.ProductName} ${item.SKU ?? ''}`
		},
		{
			key: 'age',
			label: $t('reports.stock_aging.headers.age'),
			type: 'number',
			filterType: 'number',
			accessor: (item) => item.AgeDays
		},
		{
			key: 'quantity',
			label: $t('reports.stock_aging.headers.quantity'),
			type: 'number',
			filterType: 'number',
			accessor: (item) => item.Quantity
		},
		{
			key: 'value',
			label: $t('reports.stock_aging.headers.value'),
			type: 'currency',
			filterType: 'number',
			accessor: (item) => item.Value
		}
	]);
</script>

<div class="col-span-2 space-y-2">
	<div class="flex items-center justify-between px-1">
		<div class="flex items-start gap-3">
			<span
				class="flex h-9 w-9 shrink-0 items-center justify-center rounded-[calc(var(--radius)_-_4px)] border border-border bg-warning/10 text-warning"
			>
				<Package class="h-4 w-4" />
			</span>
			<div class="min-w-0">
				<h3 class="section-title flex items-center gap-1.5">
					{$t('reports.stock_aging.title')}
					<Tooltip.Root>
						<Tooltip.Trigger>
							<HelpCircle
								class="h-4 w-4 text-muted-foreground transition-colors hover:text-warning"
							/>
						</Tooltip.Trigger>
						<Tooltip.Content>
							<p class="max-w-xs font-normal text-foreground">
								{$t('reports.stock_aging.description')}
							</p>
						</Tooltip.Content>
					</Tooltip.Root>
				</h3>
				<p class="mt-0.5 text-xs text-muted-foreground">
					{$t('reports.stock_aging.subtitle')}
				</p>
			</div>
		</div>
		<span class="badge-neutral num-mono">{stockAgingFlat.length}</span>
	</div>

	<DataGrid
		caption="Stock Aging Report"
		rows={stockAgingFlat}
		{columns}
		getRowKey={(item, i) => `${item.SKU ?? item.ProductName}-${i}`}
		defaultSort={{ key: 'age', direction: 'descending' }}
		pageSize={10}
		searchPlaceholder="Search product or SKU…"
		exportFilename="stock-aging"
		itemLabel="items"
	>
		{#snippet cell({ row: item, column })}
			{#if column.key === 'product'}
				<div class="text-sm font-medium text-foreground">{item.ProductName}</div>
				<div class="badge-neutral num-mono mt-1">{item.SKU}</div>
			{:else if column.key === 'age'}
				<span class="badge-warning num-mono">
					{item.AgeDays}{$t('reports.stock_aging.days_suffix')}
				</span>
			{:else if column.key === 'quantity'}
				<span>{item.Quantity}</span>
			{:else if column.key === 'value'}
				<span>{formatCurrency(item.Value)}</span>
			{/if}
		{/snippet}
	</DataGrid>
</div>
