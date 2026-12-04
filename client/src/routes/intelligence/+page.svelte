<!-- Analytics → AI Forecasts: demand forecasts, churn risk and AI-driven
     reorder suggestions, with the live status of the configured AI provider. -->
<script lang="ts">
	import { t } from '$lib/i18n';
	import { onMount } from 'svelte';
	import { toast } from 'svelte-sonner';
	import ProductLink from '$lib/components/products/ProductLink.svelte';
	import { supplierHref } from '$lib/products/links';
	import { Button } from '$lib/components/ui/button';
	import { Skeleton } from '$lib/components/ui/skeleton';
	import { DataGrid } from '$lib/components/ui/data-grid';
	import { replenishmentApi } from '$lib/api/resources';
	import { settingsApi } from '$lib/api/settings';
	import type { ReorderSuggestion } from '$lib/types';
	import type { AIConfigResponse } from '$lib/ai-types';
	import WorkspaceHeader from '$lib/components/layout/WorkspaceHeader.svelte';
	import {
		BrainCircuit,
		ShoppingCart,
		RefreshCw,
		ClipboardList,
		AlertTriangle,
		ArrowRight,
		Cpu,
		Cloud,
		Settings2
	} from 'lucide-svelte';
	import { auth } from '$lib/stores/auth';
	import { goto } from '$app/navigation';
	import DemandForecastWidget from '$lib/components/dashboard/DemandForecastWidget.svelte';
	import ChurnRiskWidget from '$lib/components/dashboard/ChurnRiskWidget.svelte';

	const btnSecondary = 'shadow-none';

	$effect(() => {
		if (!auth.hasPermission('reports.view') && !auth.hasPermission('reports.sales')) {
			toast.error($t('intelligence.toasts.access_denied'), {
				description: $t('intelligence.toasts.access_denied_desc')
			});
			goto('/');
		}
	});

	let replenishmentDashboard = $state<any>(null);
	let replenishmentLoading = $state(false);
	let suggestions = $state<ReorderSuggestion[]>([]);
	let suggestionsLoading = $state(false);
	let ai = $state<AIConfigResponse | null>(null);

	async function loadReplenishmentDashboard() {
		replenishmentLoading = true;
		try {
			replenishmentDashboard = await replenishmentApi.getDashboard();
		} catch (e) {
			console.error('Failed to load replenishment dashboard', e);
		} finally {
			replenishmentLoading = false;
		}
	}

	async function loadSuggestions() {
		suggestionsLoading = true;
		try {
			suggestions = await replenishmentApi.listSuggestions();
		} catch (error: any) {
			toast.error($t('intelligence.toasts.load_suggestions_fail'), {
				description: error.response?.data?.error || $t('intelligence.toasts.load_suggestions_fail')
			});
		} finally {
			suggestionsLoading = false;
		}
	}

	onMount(() => {
		loadSuggestions();
		loadReplenishmentDashboard();
		if (auth.hasPermission('settings.view')) {
			settingsApi
				.getAI()
				.then((r) => (ai = r))
				.catch(() => (ai = null));
		}
	});

	async function createPO(suggestionId: number) {
		try {
			const po = await replenishmentApi.createPOFromSuggestion(suggestionId);
			toast.success($t('intelligence.toasts.po_created', { id: po.ID ?? 'created' }));
			await loadSuggestions();
		} catch (error: any) {
			toast.error($t('intelligence.toasts.po_create_fail'), {
				description: error.response?.data?.error || 'Unable to create PO'
			});
		}
	}

	const stat = (k: string) => replenishmentDashboard?.[k] ?? replenishmentDashboard?.[k[0].toUpperCase() + k.slice(1)] ?? 0;
	const primary = $derived(ai?.config.providers.find((p) => p.kind === ai?.config.primary));
	const primaryPreset = $derived(ai?.presets.find((p) => p.kind === ai?.config.primary));
	const fallbackPreset = $derived(ai?.config.fallback ? ai?.presets.find((p) => p.kind === ai?.config.fallback) : null);
	const aiOn = $derived(!!ai?.config.enabled && !!ai?.service.reachable);
</script>

<svelte:head><title>AI Forecasts · Analytics</title></svelte:head>

<div class="mx-auto w-full max-w-7xl space-y-5 px-4 pt-8 pb-16 sm:px-6 lg:px-8 lg:pt-10">
	<WorkspaceHeader
		workspace="Analytics"
		workspaceHref="/reports"
		section="AI Forecasts"
		description="Forecast demand, spot customers at risk of leaving, and turn low stock into purchase orders."
		icon={BrainCircuit}
	/>

	{#if ai}
		<div class="ai-strip" data-on={aiOn}>
			<span class="ai-strip-icon">
				{#if primaryPreset?.category === 'local'}<Cpu class="h-4 w-4" />{:else}<Cloud class="h-4 w-4" />{/if}
			</span>
			<p class="min-w-0 flex-1 text-sm">
				{#if !ai.config.enabled}
					<strong>AI is off.</strong> Forecasts use the statistical model and churn uses built-in rules.
				{:else if !ai.service.reachable}
					<strong>AI service is not reachable.</strong> Results fall back to statistical models.
				{:else}
					<strong>{primaryPreset?.label ?? ai.config.primary}</strong>
					<span class="num-mono text-muted-foreground">({primary?.model})</span>
					is answering{#if fallbackPreset}, with <strong>{fallbackPreset.label}</strong> as fallback{/if}.
				{/if}
			</p>
			{#if auth.hasPermission('settings.view')}
				<a href="/settings?view=ai" class="inline-flex shrink-0 items-center gap-1 text-xs font-medium text-primary hover:underline">
					<Settings2 class="h-3.5 w-3.5" /> AI settings
				</a>
			{/if}
		</div>
	{/if}

	<div class="grid gap-3 sm:grid-cols-3">
		{#each [
			{ key: 'pendingSuggestions', label: 'Reorder suggestions waiting', icon: ClipboardList, href: '#suggestions', tone: 'primary' },
			{ key: 'openPOs', label: 'Open purchase orders', icon: ShoppingCart, href: '/purchase-orders', tone: 'info' },
			{ key: 'lowStockItems', label: 'Products low on stock', icon: AlertTriangle, href: '/alerts?view=live', tone: 'warning' }
		] as k (k.key)}
			<a href={k.href} class="stat panel" data-tone={k.tone}>
				<span class="stat-icon"><k.icon class="h-4 w-4" /></span>
				<span class="min-w-0 flex-1">
					{#if replenishmentLoading}
						<Skeleton class="h-7 w-12" />
					{:else}
						<span class="num-mono block text-2xl font-semibold">{stat(k.key)}</span>
					{/if}
					<span class="block text-xs text-muted-foreground">{k.label}</span>
				</span>
				<ArrowRight class="h-4 w-4 text-muted-foreground" />
			</a>
		{/each}
	</div>

	<div class="grid gap-5 lg:grid-cols-2">
		<div class="h-full"><DemandForecastWidget /></div>
		<div class="h-full"><ChurnRiskWidget /></div>
	</div>

	<!-- Reorder suggestions -->
	<div class="panel overflow-hidden" id="suggestions">
		<div
			class="panel-header flex-col items-stretch gap-3 sm:flex-row sm:items-center sm:justify-between"
		>
			<div class="min-w-0">
				<h2 class="section-title flex items-center gap-2">
					<ShoppingCart class="h-4 w-4 text-primary" />
					{$t('intelligence.reorder_suggestions.title')}
				</h2>
				<p class="mt-0.5 text-xs text-muted-foreground">
					{$t('intelligence.reorder_suggestions.subtitle')}
				</p>
			</div>
			<Button
				variant="outline"
				class="{btnSecondary} h-9 gap-2 px-3 text-xs font-semibold"
				onclick={async () => {
					suggestionsLoading = true;
					try {
						await replenishmentApi.generateSuggestions();
						await loadSuggestions();
						toast.success($t('intelligence.toasts.suggestions_refreshed'));
					} catch (e) {
						toast.error($t('intelligence.toasts.refresh_fail'));
					} finally {
						suggestionsLoading = false;
					}
				}}
				disabled={suggestionsLoading}
			>
				<RefreshCw class={suggestionsLoading ? 'h-4 w-4 animate-spin' : 'h-4 w-4'} />
				{$t('intelligence.reorder_suggestions.refresh_btn')}
			</Button>
		</div>
		<DataGrid
			caption="Reorder Suggestions"
			rows={suggestions}
			columns={[
				{
					key: 'product',
					label: $t('intelligence.reorder_suggestions.table.product'),
					type: 'text',
					hideable: false,
					accessor: (s: ReorderSuggestion) => s.Product?.Name ?? `Product ${s.ProductID}`
				},
				{
					key: 'supplier',
					label: $t('intelligence.reorder_suggestions.table.supplier'),
					type: 'text',
					accessor: (s: ReorderSuggestion) => s.Supplier?.Name ?? String(s.SupplierID)
				},
				{
					key: 'suggestedQty',
					label: $t('intelligence.reorder_suggestions.table.suggested_qty'),
					type: 'number',
					filterType: 'number',
					accessor: (s: ReorderSuggestion) => s.SuggestedOrderQuantity
				},
				{
					key: 'status',
					label: $t('intelligence.reorder_suggestions.table.status'),
					type: 'text',
					filterType: 'select',
					accessor: (s: ReorderSuggestion) => s.Status
				},
				{
					key: 'actions',
					label: $t('intelligence.reorder_suggestions.table.actions'),
					align: 'right',
					sortable: false,
					filterable: false,
					hideable: false
				}
			]}
			getRowKey={(s: ReorderSuggestion) => s.ID}
			loading={suggestionsLoading}
			pageSize={10}
			searchPlaceholder="Search product or supplier…"
			exportFilename="reorder-suggestions"
			itemLabel="suggestions"
			emptyTitle={$t('intelligence.reorder_suggestions.table.empty')}
		>
			{#snippet cell({ row: suggestion, column })}
				{#if column.key === 'product'}
					<ProductLink product={suggestion.Product} id={suggestion.ProductID} tab="stock" showSku skuBelow />
				{:else if column.key === 'supplier'}
					{#if suggestion.SupplierID}
						<a href={supplierHref(suggestion.SupplierID)} class="text-sm text-muted-foreground hover:text-foreground hover:underline">
							{suggestion.Supplier?.Name ?? `Supplier #${suggestion.SupplierID}`}
						</a>
					{:else}
						<span class="text-sm text-muted-foreground">—</span>
					{/if}
				{:else if column.key === 'suggestedQty'}
					<span>{suggestion.SuggestedOrderQuantity}</span>
				{:else if column.key === 'status'}
					<span class="badge-warning capitalize">{suggestion.Status}</span>
				{:else if column.key === 'actions'}
					<Button
						variant="outline"
						class="{btnSecondary} h-8 gap-1.5 px-2.5 text-xs font-semibold"
						onclick={() => createPO(suggestion.ID)}
					>
						{$t('intelligence.reorder_suggestions.table.create_po')}
					</Button>
				{/if}
			{/snippet}
		</DataGrid>
	</div>

</div>

<style>
	.ai-strip {
		display: flex;
		align-items: center;
		gap: 0.75rem;
		padding: 0.75rem 1rem;
		border-radius: var(--radius-lg);
		background: hsl(var(--muted) / 0.5);
		box-shadow: inset 0 0 0 1px hsl(var(--border));
	}
	.ai-strip[data-on='true'] {
		background: hsl(var(--primary) / 0.05);
		box-shadow: inset 0 0 0 1px hsl(var(--primary) / 0.18);
	}
	.ai-strip-icon {
		display: grid;
		place-items: center;
		width: 2rem;
		height: 2rem;
		flex: none;
		border-radius: var(--radius-md);
		color: hsl(var(--primary));
		background: hsl(var(--primary) / 0.1);
	}
	.stat {
		display: flex;
		align-items: center;
		gap: 0.875rem;
		padding: 1rem 1.125rem;
		transition: box-shadow 150ms ease-out;
	}
	.stat:hover {
		box-shadow:
			var(--shadow-md),
			0 0 0 1px hsl(var(--ring) / 0.3);
	}
	.stat-icon {
		display: grid;
		place-items: center;
		width: 2.25rem;
		height: 2.25rem;
		flex: none;
		border-radius: var(--radius-md);
		color: hsl(var(--primary));
		background: hsl(var(--primary) / 0.1);
	}
	[data-tone='info'] .stat-icon {
		color: hsl(var(--info));
		background: hsl(var(--info) / 0.12);
	}
	[data-tone='warning'] .stat-icon {
		color: hsl(var(--warning));
		background: hsl(var(--warning) / 0.14);
	}
</style>
