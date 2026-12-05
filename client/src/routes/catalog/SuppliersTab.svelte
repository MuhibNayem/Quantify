<script lang="ts">
	import { toast } from 'svelte-sonner';
	import { Input } from '$lib/components/ui/input';
	import { Button } from '$lib/components/ui/button';
	import EntityTable from './components/EntityTable.svelte';
	import SupplierForm from './components/SupplierForm.svelte';
	import { suppliersApi } from '$lib/api/resources';
	import type { Supplier } from '$lib/types';
	import type { CatalogTab } from '$lib/catalog/detailSections';
	import { goto } from '$app/navigation';
	import { PanelRightOpen, PlusCircle, Search } from 'lucide-svelte';
	import { supplierHref } from '$lib/products/links';
	import { auth } from '$lib/stores/auth';
	import { t } from '$lib/i18n';

	type Props = {
		refreshToken?: number;
		onViewDetails: (resource: Record<string, any>, type: CatalogTab) => void;
	};

	let { refreshToken = 0, onViewDetails }: Props = $props();

	let loading = $state(false);
	let suppliers = $state<Supplier[]>([]);
	let editingSupplier = $state<Supplier | null>(null);
	let drawerOpen = $state(false);
	let supplierSearchTerm = $state('');

	const inputClass =
		'glass-input h-10 w-full px-3 text-sm text-foreground placeholder:text-muted-foreground';
	const btnPrimary = 'btn-soothe h-10 px-4 text-sm font-semibold';
	const btnSecondary = 'btn-soft h-10 px-4 text-sm font-medium';

	const supplierColumns = $derived([
		{ header: $t('catalog.suppliers.form.name'), accessorKey: 'Name' },
		{ header: $t('catalog.suppliers.columns.contact'), accessorKey: 'ContactPerson' },
		{ header: $t('catalog.common.actions'), accessorKey: 'id', class: 'text-right' }
	]);

	const loadSuppliers = async () => {
		loading = true;
		try {
			const supplierList = await suppliersApi.list();
			suppliers = Array.isArray(supplierList) ? supplierList : [supplierList];
		} catch (error: any) {
			const errorMessage = error.response?.data?.error || 'Unable to load suppliers';
			toast.error('Failed to Load Catalog', { description: errorMessage });
		} finally {
			loading = false;
		}
	};

	const handleSupplierSearch = async () => {
		if (!supplierSearchTerm.trim()) return;
		loading = true;
		try {
			const supplier = await suppliersApi.getByName(supplierSearchTerm.trim());
			if (supplier) {
				goto(supplierHref(supplier.ID));
			} else {
				toast.error('Supplier not found');
			}
		} catch (error: any) {
			const errorMessage = error.response?.data?.error || 'Search failed';
			toast.error('Search Failed', { description: errorMessage });
		} finally {
			loading = false;
		}
	};

	const clearSupplierSearch = () => {
		supplierSearchTerm = '';
		loadSuppliers();
	};

	const deleteSupplier = async (supplier: Supplier) => {
		if (!window.confirm($t('catalog.toasts.confirm_delete', { name: supplier.Name }))) return;
		try {
			await suppliersApi.remove(supplier.ID);
			toast.success($t('catalog.toasts.supplier_removed'));
			await loadSuppliers();
		} catch (error: any) {
			const errorMessage = error.response?.data?.error || 'Unable to delete supplier';
			toast.error($t('catalog.toasts.supplier_remove_fail'), { description: errorMessage });
		}
	};

	$effect(() => {
		if (refreshToken >= 0) loadSuppliers();
	});
</script>

<div class="flex min-w-0 flex-col gap-4">
	<div class="panel p-4">
		<div class="flex flex-col gap-4 lg:flex-row lg:items-center lg:justify-between">
			<div class="min-w-0 space-y-1">
				<h2 class="section-title">{$t('catalog.suppliers.title')}</h2>
				<p class="text-sm text-muted-foreground">{$t('catalog.suppliers.subtitle')}</p>
			</div>
			<div class="flex flex-col gap-3 sm:flex-row sm:items-center">
				<div class="relative min-w-0 sm:w-52">
					<Search
						class="pointer-events-none absolute top-1/2 left-3 h-4 w-4 -translate-y-1/2 text-muted-foreground"
					/>
					<Input
						class="{inputClass} pl-9"
						placeholder={$t('catalog.suppliers.search_placeholder')}
						bind:value={supplierSearchTerm}
						onkeydown={(e) => e.key === 'Enter' && handleSupplierSearch()}
					/>
				</div>
				<div class="flex flex-wrap items-center gap-2">
					<Button variant="secondary" class={btnSecondary} onclick={handleSupplierSearch}>
						{$t('catalog.common.search')}
					</Button>
					{#if supplierSearchTerm}
						<Button
							variant="ghost"
							class="h-10 px-3 text-sm text-muted-foreground hover:bg-muted hover:text-foreground"
							onclick={clearSupplierSearch}
						>
							{$t('catalog.common.clear')}
						</Button>
					{/if}
					{#if auth.hasPermission('suppliers.write')}
						<Button
							class={btnPrimary}
							onclick={() => {
								editingSupplier = null;
								drawerOpen = true;
							}}
						>
							<PlusCircle class="h-4 w-4" />
							{$t('catalog.suppliers.form.create_title')}
						</Button>
					{/if}
				</div>
			</div>
		</div>
	</div>

	<EntityTable
		caption="Suppliers catalog"
		itemLabel="suppliers"
		data={suppliers}
		columns={supplierColumns}
		{loading}
		onRowClick={(supplier) => goto(supplierHref(supplier.ID))}
	>
		{#snippet children(supplier)}
			<td class="font-medium text-foreground">
				<a
					href={supplierHref(supplier.ID)}
					onclick={(e) => e.stopPropagation()}
					class="hover:text-primary hover:underline"
				>
					{supplier.Name}
				</a>
			</td>
			<td>
				<p class="text-sm font-medium text-foreground">{supplier.ContactPerson ?? '—'}</p>
				<p class="text-xs text-muted-foreground">{supplier.Email ?? supplier.Phone ?? ''}</p>
			</td>
			<td class="text-right">
				<div class="flex items-center justify-end gap-1">
					<Button
						size="icon"
						variant="ghost"
						class="h-8 w-8 text-muted-foreground hover:bg-muted hover:text-foreground"
						aria-label={`Quick view ${supplier.Name}`}
						title="Quick view side sheet"
						onclick={(event) => {
							event.stopPropagation();
							onViewDetails(supplier, 'suppliers');
						}}
					>
						<PanelRightOpen class="h-3.5 w-3.5" />
					</Button>
					{#if auth.hasPermission('suppliers.write')}
						<Button
							size="sm"
							variant="ghost"
							class="h-8 px-2.5 text-muted-foreground hover:bg-muted hover:text-foreground"
							onclick={(event) => {
								event.stopPropagation();
								editingSupplier = supplier;
								drawerOpen = true;
							}}
						>
							{$t('catalog.common.edit')}
						</Button>
						<Button
							size="sm"
							variant="ghost"
							class="h-8 px-2.5 text-danger hover:bg-danger/10 hover:text-danger"
							onclick={(event) => {
								event.stopPropagation();
								deleteSupplier(supplier);
							}}
						>
							{$t('catalog.common.delete')}
						</Button>
					{/if}
				</div>
			</td>
		{/snippet}
	</EntityTable>
</div>

{#if auth.hasPermission('suppliers.write')}
	<SupplierForm
		bind:open={drawerOpen}
		editing={editingSupplier}
		onsaved={() => {
			editingSupplier = null;
			loadSuppliers();
		}}
		oncancel={() => (editingSupplier = null)}
	/>
{/if}
