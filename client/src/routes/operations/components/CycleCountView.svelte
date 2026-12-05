<script lang="ts">
	import { onMount } from 'svelte';
	import api from '$lib/api';
	import { invalidateCache } from '$lib/cache';
	import { settings } from '$lib/stores/settings';
	import { formatCurrency, cn } from '$lib/utils';
	import type { Location } from '$lib/types';
	import { Button } from '$lib/components/ui/button';
	import { Input } from '$lib/components/ui/input';
	import { Label } from '$lib/components/ui/label';
	import { Select } from '$lib/components/ui/select';
	import EmptyState from '$lib/components/ui/empty-state.svelte';
	import { DataGrid, type DataGridColumn } from '$lib/components/ui/data-grid';
	import { toast } from 'svelte-sonner';
	import {
		ClipboardCheck,
		Eye,
		EyeOff,
		Loader2,
		MapPin,
		Search,
		ShieldAlert,
		XCircle
	} from 'lucide-svelte';
	import { fmtQty, type Stocktake, type StocktakeLine } from './types';

	type Props = {
		locations: Location[];
		initialCountId?: number | null;
		onGotoCatalog: () => void;
	};

	let { locations, initialCountId = null, onGotoCatalog }: Props = $props();

	const countForm = $state({ locationId: '', notes: '' });
	let stocktakes = $state<Stocktake[]>([]);
	let activeCount = $state<Stocktake | null>(null);
	let counts = $state<Record<number, string>>({});
	let countBusy = $state(false);
	let confirmFinalize = $state(false);
	let confirmCancel = $state(false);
	let blindMode = $state(false);
	let lineFilter = $state<'all' | 'variance' | 'uncounted'>('all');
	let lineSearch = $state('');

	const locationOptions = $derived(locations.map((l) => ({ value: String(l.ID), label: l.Name })));
	const countLines = $derived(activeCount?.Lines ?? []);

	const errMsg = (error: unknown, fallback: string) =>
		(error as { response?: { data?: { error?: string } } })?.response?.data?.error || fallback;

	function money(v: number): string {
		void $settings.currency_code;
		void $settings.locale;
		return formatCurrency(v);
	}

	const countVariance = (line: StocktakeLine) =>
		Number(counts[line.ID] ?? line.SystemQuantity) - Number(line.SystemQuantity);

	const varianceLines = $derived(
		countLines.filter((l) => Math.abs(countVariance(l)) > 1e-9).length
	);
	const totalVarianceValue = $derived(
		countLines.reduce((sum, l) => sum + countVariance(l) * (l.UnitCost || 0), 0)
	);
	const countEditable = $derived(
		!!activeCount && activeCount.Status !== 'FINALIZED' && activeCount.Status !== 'CANCELLED'
	);

	const visibleLines = $derived.by(() => {
		const q = lineSearch.trim().toLowerCase();
		return countLines.filter((line) => {
			if (lineFilter === 'variance' && Math.abs(countVariance(line)) <= 1e-9) return false;
			if (lineFilter === 'uncounted' && line.Counted) return false;
			if (!q) return true;
			return (
				(line.ProductName || '').toLowerCase().includes(q) ||
				(line.ProductSKU || '').toLowerCase().includes(q) ||
				(line.BatchNumber || '').toLowerCase().includes(q)
			);
		});
	});

	const statusTone = (status: string) =>
		status === 'FINALIZED'
			? 'badge-success'
			: status === 'CANCELLED'
				? 'badge-neutral'
				: 'badge-warning';

	function applyCount(data: Stocktake, preferCounted: boolean) {
		activeCount = data;
		confirmFinalize = false;
		confirmCancel = false;
		counts = Object.fromEntries(
			(data.Lines || []).map((line) => [
				line.ID,
				String(preferCounted && line.Counted ? line.CountedQuantity : line.SystemQuantity)
			])
		);
	}

	async function loadStocktakes() {
		try {
			const { data } = await api.get<{ stocktakes: Stocktake[] }>('/inventory/stocktakes');
			stocktakes = data.stocktakes || [];
			if (initialCountId && !activeCount) {
				const found = stocktakes.find((s) => s.ID === initialCountId);
				if (found) await openCount(found.ID);
			}
		} catch (error) {
			toast.error('Unable to load cycle counts', { description: errMsg(error, 'Request failed') });
		}
	}

	async function createCount() {
		if (!Number(countForm.locationId)) {
			toast.warning('Choose a location to count');
			return;
		}
		countBusy = true;
		try {
			const { data } = await api.post<Stocktake>('/inventory/stocktakes', {
				locationId: Number(countForm.locationId),
				notes: countForm.notes
			});
			applyCount(data, false);
			countForm.notes = '';
			toast.success('Cycle count started', {
				description: `${data.Reference} · ${data.Lines?.length ?? 0} batches snapshotted`
			});
			await loadStocktakes();
		} catch (error) {
			toast.error('Unable to start cycle count', { description: errMsg(error, 'Request failed') });
		} finally {
			countBusy = false;
		}
	}

	async function openCount(id: number) {
		try {
			const { data } = await api.get<Stocktake>(`/inventory/stocktakes/${id}`);
			applyCount(data, true);
		} catch (error) {
			toast.error('Unable to load count', { description: errMsg(error, 'Request failed') });
		}
	}

	async function saveCounts() {
		if (!activeCount) return;
		countBusy = true;
		try {
			const { data } = await api.put<Stocktake>(`/inventory/stocktakes/${activeCount.ID}/counts`, {
				counts: countLines.map((line) => ({
					lineId: line.ID,
					countedQuantity: Number(counts[line.ID] ?? line.SystemQuantity)
				}))
			});
			applyCount(data, true);
			toast.success('Physical counts saved');
			await loadStocktakes();
		} catch (error) {
			toast.error('Unable to save counts', { description: errMsg(error, 'Request failed') });
		} finally {
			countBusy = false;
		}
	}

	async function cancelCount() {
		if (!activeCount) return;
		if (!confirmCancel) {
			confirmCancel = true;
			setTimeout(() => (confirmCancel = false), 5000);
			return;
		}
		countBusy = true;
		try {
			const { data } = await api.post<Stocktake>(`/inventory/stocktakes/${activeCount.ID}/cancel`);
			applyCount(data, true);
			toast.success(`Cycle count ${data.Reference} cancelled`);
			await loadStocktakes();
		} catch (error) {
			toast.error('Unable to cancel count', { description: errMsg(error, 'Request failed') });
		} finally {
			countBusy = false;
		}
	}

	async function finalizeCount() {
		if (!activeCount) return;
		if (!confirmFinalize) {
			confirmFinalize = true;
			setTimeout(() => (confirmFinalize = false), 5000);
			return;
		}
		countBusy = true;
		try {
			const { data } = await api.post<Stocktake>(
				`/inventory/stocktakes/${activeCount.ID}/finalize`
			);
			applyCount(data, true);
			invalidateCache('products:');
			invalidateCache('dashboard:');
			toast.success('Cycle count finalized', {
				description: 'Variances posted to inventory batches and the general ledger'
			});
			await loadStocktakes();
		} catch (error) {
			toast.error('Unable to finalize count', { description: errMsg(error, 'Request failed') });
		} finally {
			countBusy = false;
		}
	}

	onMount(() => {
		void loadStocktakes();
	});
</script>

<div class="space-y-6">
	<!-- Start New Count Bar -->
	<section class="panel p-5" data-animate="fade-up">
		{#if locations.length === 0}
			<EmptyState
				icon={MapPin}
				title="No locations configured"
				description="Cycle counts snapshot batches per store room or warehouse. Add a location in Catalog first."
				actionLabel="Open Catalog"
				onAction={onGotoCatalog}
			/>
		{:else}
			<div class="grid items-end gap-4 md:grid-cols-[minmax(0,1fr)_minmax(0,1.4fr)_auto]">
				<div>
					<Label class="field-label">Location to Count</Label>
					<Select
						bind:value={countForm.locationId}
						options={locationOptions}
						placeholder="Select location"
						style="h-11"
					/>
				</div>
				<div>
					<Label for="count-notes" class="field-label">
						Count Note <span class="font-normal text-muted-foreground">(optional)</span>
					</Label>
					<Input
						id="count-notes"
						placeholder="e.g. Monthly aisle A audit, pre-restock verification"
						bind:value={countForm.notes}
						class="h-11"
					/>
				</div>
				<Button
					class="btn-soothe h-11 gap-2 px-5"
					disabled={countBusy || !countForm.locationId}
					onclick={() => void createCount()}
				>
					{#if countBusy}
						<Loader2 class="h-4 w-4 animate-spin" />
					{:else}
						<ClipboardCheck class="h-4 w-4" />
					{/if}
					Start New Count
				</Button>
			</div>
		{/if}
	</section>

	<!-- Recent Counts Selector -->
	{#if stocktakes.length > 0}
		<div class="space-y-2" data-animate="fade-up">
			<p class="overline">Recent Stocktakes ({stocktakes.length})</p>
			<div class="flex flex-wrap gap-2">
				{#each stocktakes.slice(0, 10) as item (item.ID)}
					<button
						type="button"
						onclick={() => void openCount(item.ID)}
						class={cn(
							'inline-flex items-center gap-2 rounded-lg border px-3 py-2 text-xs transition-colors',
							activeCount?.ID === item.ID
								? 'border-primary/60 bg-primary/[0.06] text-foreground shadow-xs'
								: 'border-border/70 bg-card/70 text-muted-foreground hover:bg-muted/50 hover:text-foreground'
						)}
					>
						<span class="num-mono font-semibold text-foreground">{item.Reference}</span>
						{#if item.Location?.Name}
							<span class="text-muted-foreground">· {item.Location.Name}</span>
						{/if}
						<span class={statusTone(item.Status)}>{item.Status}</span>
					</button>
				{/each}
			</div>
		</div>
	{/if}

	<!-- Active Stocktake Workspace -->
	{#if activeCount}
		<section class="panel overflow-hidden" data-animate="fade-up">
			<div class="panel-header flex flex-col gap-3 lg:flex-row lg:items-center lg:justify-between">
				<div class="flex flex-wrap items-center gap-2.5">
					<span class="num-mono text-base font-semibold text-foreground">
						{activeCount.Reference}
					</span>
					<span class={statusTone(activeCount.Status)}>{activeCount.Status}</span>
					{#if activeCount.Location?.Name}
						<span class="text-xs text-muted-foreground">· {activeCount.Location.Name}</span>
					{/if}
					<span class="text-xs text-muted-foreground">
						· {countLines.length} lines ·
						<strong class={varianceLines > 0 ? 'text-warning' : 'text-foreground'}>
							{varianceLines} with variance
						</strong>
						{#if !blindMode && Math.abs(totalVarianceValue) > 0.005}
							<span class={totalVarianceValue > 0 ? 'text-success' : 'text-danger'}>
								({totalVarianceValue > 0 ? '+' : ''}{money(totalVarianceValue)})
							</span>
						{/if}
					</span>
				</div>

				<div class="flex flex-wrap items-center gap-2">
					<div class="relative w-44">
						<Search
							class="pointer-events-none absolute top-1/2 left-2.5 h-3.5 w-3.5 -translate-y-1/2 text-muted-foreground"
						/>
						<Input
							bind:value={lineSearch}
							placeholder="Search batch or SKU…"
							class="h-8 pl-8 text-xs"
						/>
					</div>

					<div class="inline-flex rounded-lg border border-border/70 bg-muted/40 p-0.5 text-xs">
						{#each [
							{ id: 'all', label: 'All' },
							{ id: 'variance', label: 'Variance' },
							{ id: 'uncounted', label: 'Uncounted' }
						] as opt (opt.id)}
							<button
								type="button"
								onclick={() => (lineFilter = opt.id as typeof lineFilter)}
								class={cn(
									'rounded-md px-2.5 py-1 font-medium transition-colors',
									lineFilter === opt.id
										? 'bg-card text-foreground shadow-xs'
										: 'text-muted-foreground hover:text-foreground'
								)}
							>
								{opt.label}
							</button>
						{/each}
					</div>

					{#if countEditable}
						<Button
							variant="outline"
							size="sm"
							class="h-8 gap-1.5 text-xs"
							onclick={() => (blindMode = !blindMode)}
							title="Blind count hides expected system stock so counters verify shelves accurately"
						>
							{#if blindMode}
								<Eye class="h-3.5 w-3.5" />
								Reveal System Qty
							{:else}
								<EyeOff class="h-3.5 w-3.5" />
								Blind Count
							{/if}
						</Button>
					{/if}
				</div>
			</div>

			<DataGrid
				caption="Cycle Count Lines"
				rows={visibleLines}
				columns={[
					{
						key: 'product',
						label: 'Product & Batch',
						type: 'text',
						hideable: false,
						accessor: (line: StocktakeLine) =>
							`${line.ProductName || `Product #${line.ProductID}`} ${line.BatchNumber || ''} ${line.ProductSKU || ''}`
					},
					{
						key: 'systemQty',
						label: 'System Qty',
						type: 'number',
						filterType: 'number',
						accessor: (line: StocktakeLine) => line.SystemQuantity
					},
					{
						key: 'physicalCount',
						label: 'Physical Count',
						type: 'number',
						sortable: false,
						filterable: false,
						hideable: false,
						headerClass: 'w-36',
						accessor: (line: StocktakeLine) => Number(counts[line.ID] ?? line.SystemQuantity)
					},
					{
						key: 'variance',
						label: 'Variance',
						type: 'number',
						filterType: 'number',
						accessor: (line: StocktakeLine) => countVariance(line)
					},
					{
						key: 'costImpact',
						label: 'Cost Impact',
						type: 'currency',
						filterType: 'number',
						accessor: (line: StocktakeLine) => countVariance(line) * (line.UnitCost || 0)
					}
				]}
				getRowKey={(line: StocktakeLine) => line.ID}
				pageSize={20}
				searchable={false}
				exportFilename="cycle-count-lines"
				itemLabel="lines"
				emptyTitle="No stocktake lines match your current filter"
			>
				{#snippet cell({ row: line, column })}
					{@const v = countVariance(line)}
					{@const impact = v * (line.UnitCost || 0)}
					{#if column.key === 'product'}
						<div class="flex flex-col">
							<a
								href="/products/{encodeURIComponent(line.ProductSKU || String(line.ProductID))}?tab=stock"
								class="font-medium text-foreground hover:text-primary hover:underline"
							>
								{line.ProductName || `Product #${line.ProductID}`}
							</a>
							<span class="num-mono text-xs text-muted-foreground">
								{line.BatchNumber || 'No batch'}
								{#if line.ProductSKU}· {line.ProductSKU}{/if}
							</span>
						</div>
					{:else if column.key === 'systemQty'}
						<span class="text-muted-foreground">
							{#if blindMode && countEditable}
								<span class="font-sans text-xs italic">Hidden</span>
							{:else}
								{fmtQty(line.SystemQuantity)}
							{/if}
						</span>
					{:else if column.key === 'physicalCount'}
						<input
							type="number"
							min="0"
							step="any"
							aria-label="Counted quantity for {line.ProductName || `product ${line.ProductID}`} ({line.BatchNumber || 'batch'})"
							class="num-mono h-9 w-28 rounded-md border border-input bg-card px-2.5 text-right text-sm font-semibold text-foreground focus:border-primary focus:ring-2 focus:ring-ring/20 focus:outline-none disabled:opacity-60"
							disabled={!countEditable}
							value={counts[line.ID] ?? line.SystemQuantity}
							oninput={(e) => (counts[line.ID] = (e.target as HTMLInputElement).value)}
						/>
					{:else if column.key === 'variance'}
						<span
							class={cn(
								'font-semibold',
								!blindMode && v > 0
									? 'text-success'
									: !blindMode && v < 0
										? 'text-danger'
										: 'text-muted-foreground'
							)}
						>
							{#if blindMode && countEditable}
								—
							{:else}
								{v > 0 ? '+' : ''}{fmtQty(v)}
							{/if}
						</span>
					{:else if column.key === 'costImpact'}
						<span
							class={cn(
								'text-xs font-medium',
								!blindMode && impact > 0
									? 'text-success'
									: !blindMode && impact < 0
										? 'text-danger'
										: 'text-muted-foreground'
							)}
						>
							{#if blindMode && countEditable}
								—
							{:else if Math.abs(impact) > 0.005}
								{impact > 0 ? '+' : ''}{money(impact)}
							{:else}
								—
							{/if}
						</span>
					{/if}
				{/snippet}
			</DataGrid>

			{#if countEditable}
				<div
					class="flex flex-wrap items-center justify-between gap-3 border-t border-border/70 bg-muted/20 px-5 py-3.5"
				>
					<div class="flex items-center gap-2">
						<Button
							variant="ghost"
							size="sm"
							class="h-9 gap-1.5 text-xs text-danger hover:bg-danger/10"
							disabled={countBusy}
							onclick={() => void cancelCount()}
						>
							<XCircle class="h-3.5 w-3.5" />
							{confirmCancel ? 'Confirm Cancel Count' : 'Cancel Count'}
						</Button>
						{#if confirmFinalize}
							<span class="flex items-center gap-1.5 text-xs font-medium text-warning">
								<ShieldAlert class="h-3.5 w-3.5" />
								Finalizing posts {varianceLines} variance line{varianceLines === 1 ? '' : 's'} to stock
								& GL and cannot be undone.
							</span>
						{/if}
					</div>
					<div class="flex items-center gap-2">
						<Button
							variant="outline"
							class="h-10"
							disabled={countBusy}
							onclick={() => void saveCounts()}
						>
							Save Progress
						</Button>
						<Button
							class={confirmFinalize ? 'btn-danger h-10' : 'btn-soothe h-10'}
							disabled={countBusy}
							onclick={() => void finalizeCount()}
						>
							{confirmFinalize ? 'Confirm & Post Variance' : 'Finalize Count'}
						</Button>
					</div>
				</div>
			{/if}
		</section>
	{:else if stocktakes.length === 0 && locations.length > 0}
		<div class="panel">
			<EmptyState
				icon={ClipboardCheck}
				title="No cycle counts yet"
				description="Choose a location above to snapshot current batch quantities and reconcile physical shelf stock."
			/>
		</div>
	{/if}
</div>
