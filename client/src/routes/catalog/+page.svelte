<script lang="ts">
	import { page } from '$app/stores';
	import { goto } from '$app/navigation';
	import { toast } from 'svelte-sonner';
	import { Button } from '$lib/components/ui/button';
	import GlassTabs from '$lib/components/ui/glass-tabs.svelte';
	import DetailsModal from '$lib/components/DetailsModal.svelte';
	import ProductsTab from './ProductsTab.svelte';
	import CategoriesTab from './CategoriesTab.svelte';
	import SubCategoriesTab from './SubCategoriesTab.svelte';
	import SuppliersTab from './SuppliersTab.svelte';
	import LocationsTab from './LocationsTab.svelte';
	import CategoryMappingsTab from './CategoryMappingsTab.svelte';
	import { getDetailConfig, type CatalogTab, type DetailConfig } from '$lib/catalog/detailSections';
	import { PlusCircle, RefreshCcw, Zap } from 'lucide-svelte';
	import { auth } from '$lib/stores/auth';
	import { invalidateCache } from '$lib/cache';
	import { t } from '$lib/i18n';

	const TABS: CatalogTab[] = [
		'products',
		'categories',
		'sub-categories',
		'suppliers',
		'locations',
		'mappings'
	];

	const canViewMappings = $derived(auth.hasPermission('categories.read'));

	// Active tab lives in ?tab= so breadcrumbs, deep links, and Back/Forward stay in sync.
	const activeTab = $derived.by<CatalogTab>(() => {
		const raw = $page.url.searchParams.get('tab') as CatalogTab | null;
		if (raw && TABS.includes(raw)) {
			if (raw === 'mappings' && !canViewMappings) return 'products';
			return raw;
		}
		return 'products';
	});

	function setTab(tab: CatalogTab) {
		if (tab === activeTab) return;
		const url = new URL($page.url);
		if (tab === 'products') {
			url.searchParams.delete('tab');
		} else {
			url.searchParams.set('tab', tab);
		}
		url.searchParams.delete('new');
		goto(url, { replaceState: false, noScroll: true, keepFocus: true });
	}

	const headerMeta = $derived.by(() => {
		switch (activeTab) {
			case 'categories':
				return {
					overline: 'Catalog · Categories',
					title: $t('catalog.tabs.categories'),
					description: $t('catalog.categories.subtitle')
				};
			case 'sub-categories':
				return {
					overline: 'Catalog · Sub-Categories',
					title: $t('catalog.tabs.sub_categories'),
					description: $t('catalog.sub_categories.subtitle')
				};
			case 'suppliers':
				return {
					overline: 'Catalog · Suppliers',
					title: $t('catalog.tabs.suppliers'),
					description: $t('catalog.suppliers.subtitle')
				};
			case 'locations':
				return {
					overline: 'Catalog · Locations',
					title: $t('catalog.tabs.locations'),
					description: $t('catalog.locations.subtitle')
				};
			case 'mappings':
				return {
					overline: 'Catalog · Barcode Categories',
					title: 'Barcode Categories',
					description: 'Map global barcode taxonomies onto your local store categories.'
				};
			default:
				return {
					overline: $t('catalog.hero.subtitle'),
					title: $t('catalog.tabs.products'),
					description: $t('catalog.products.subtitle')
				};
		}
	});

	let refreshToken = $state(0);

	function syncCatalog() {
		invalidateCache('products:');
		invalidateCache('categories:');
		invalidateCache('subcategories:');
		invalidateCache('suppliers:');
		invalidateCache('locations:');
		refreshToken++;
		toast.success('Catalog refreshed');
	}

	let selectedResourceId = $state<number | null>(null);
	let isModalOpen = $state(false);
	let modalConfig = $state<DetailConfig | null>(null);

	const btnPrimary = 'btn-soothe h-10 px-5 text-sm font-semibold';
	const btnSecondary = 'btn-soft h-10 px-5 text-sm font-medium';
	const tabsClass = 'mb-6 overflow-x-auto rounded-xl';

	$effect(() => {
		if (!auth.hasPermission('products.read')) {
			toast.error($t('catalog.toasts.access_denied'), {
				description: $t('catalog.toasts.access_denied_desc')
			});
			goto('/');
		}
	});

	// Side sheet (Quick View) stays available alongside full entity pages.
	const viewDetails = (resource: Record<string, any>, type: CatalogTab) => {
		selectedResourceId = resource.ID;
		modalConfig = getDetailConfig(type, resource);
		isModalOpen = true;
	};
</script>

{#if modalConfig}
	<DetailsModal
		bind:open={isModalOpen}
		resourceId={selectedResourceId}
		endpoint={modalConfig.endpoint}
		title={modalConfig.title}
		subtitle={modalConfig.subtitle}
		headerLinks={modalConfig.headerLinks}
		extraFetchers={modalConfig.extraFetchers}
		buildSections={modalConfig.buildSections}
	/>
{/if}

<!-- ===== HEADER ===== -->
<section class="w-full">
	<div class="mx-auto max-w-7xl px-4 pt-6 pb-4 sm:px-6 sm:pt-8 lg:px-8">
		<div class="page-header" data-animate="fade-up">
			<div class="min-w-0 space-y-1.5">
				<p class="flex items-center gap-2 overline">
					<span class="inline-flex rounded-md bg-primary/10 p-1.5 text-primary">
						<Zap class="h-4 w-4" />
					</span>
					{headerMeta.overline}
				</p>
				<h1 class="page-title">{headerMeta.title}</h1>
				<p class="page-sub">{headerMeta.description}</p>
			</div>

			<div class="flex flex-col gap-3 sm:flex-row sm:items-center">
				<Button onclick={syncCatalog} class={btnPrimary}>
					<RefreshCcw class="h-4 w-4" />
					{$t('catalog.hero.sync_data')}
				</Button>
				<Button href="/bulk" variant="secondary" class={btnSecondary}>
					<PlusCircle class="h-4 w-4" />
					{$t('catalog.hero.bulk_import')}
				</Button>
			</div>
		</div>
	</div>
</section>

<!-- ===== TABS ===== -->
<div class="mx-auto mt-1 max-w-7xl px-4 sm:px-6 lg:px-8">
	<GlassTabs
		value={activeTab}
		onChange={(next) => setTab(next as CatalogTab)}
		tabs={[
			{ value: 'products', label: $t('catalog.tabs.products') },
			{ value: 'categories', label: $t('catalog.tabs.categories') },
			{ value: 'sub-categories', label: $t('catalog.tabs.sub_categories') },
			{ value: 'suppliers', label: $t('catalog.tabs.suppliers') },
			{ value: 'locations', label: $t('catalog.tabs.locations') },
			...(canViewMappings ? [{ value: 'mappings', label: 'Barcode categories' }] : [])
		]}
		class={tabsClass}
	/>

	<section class="space-y-8">
		{#key activeTab}
			{#if activeTab === 'products'}
				<ProductsTab
					{refreshToken}
					onViewDetails={viewDetails}
					onNavigate={setTab}
				/>
			{:else if activeTab === 'categories'}
				<CategoriesTab {refreshToken} onViewDetails={viewDetails} />
			{:else if activeTab === 'sub-categories'}
				<SubCategoriesTab {refreshToken} onViewDetails={viewDetails} />
			{:else if activeTab === 'suppliers'}
				<SuppliersTab {refreshToken} onViewDetails={viewDetails} />
			{:else if activeTab === 'locations'}
				<LocationsTab {refreshToken} onViewDetails={viewDetails} />
			{:else if activeTab === 'mappings'}
				<CategoryMappingsTab {refreshToken} />
			{/if}
		{/key}
	</section>
</div>
