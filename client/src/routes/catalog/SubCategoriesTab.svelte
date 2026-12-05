<script lang="ts">
	import { untrack } from 'svelte';
	import { toast } from 'svelte-sonner';
	import { superForm } from 'sveltekit-superforms';
	import { zod4 } from 'sveltekit-superforms/adapters';
	import { subCategorySchema } from '$lib/schemas/category';
	import { Input } from '$lib/components/ui/input';
	import { Button } from '$lib/components/ui/button';
	import { Select } from '$lib/components/ui/select';
	import FormDrawer from '$lib/components/ui/form-drawer.svelte';
	import EntityTable from './components/EntityTable.svelte';
	import { categoriesApi, subCategoriesApi } from '$lib/api/resources';
	import type { Category, SubCategory } from '$lib/types';
	import type { CatalogTab } from '$lib/catalog/detailSections';
	import { goto } from '$app/navigation';
	import { Layers, Loader2, PanelRightOpen, PlusCircle } from 'lucide-svelte';
	import { subCategoryHref } from '$lib/products/links';
	import { auth } from '$lib/stores/auth';
	import { t } from '$lib/i18n';

	type Props = {
		refreshToken?: number;
		onViewDetails: (resource: Record<string, any>, type: CatalogTab) => void;
	};

	let { refreshToken = 0, onViewDetails }: Props = $props();

	let loading = $state(false);
	let saving = $state(false);
	let categories = $state<Category[]>([]);
	let subCategories = $state<SubCategory[]>([]);
	let selectedCategoryFilter = $state('');
	let editingSubCategory = $state<SubCategory | null>(null);
	let drawerOpen = $state(false);

	const formId = 'catalog-subcategory-form';

	const categoryOptions = $derived(
		categories.map((cat) => ({ value: String(cat.ID), label: cat.Name }))
	);

	const { form, errors, enhance, reset } = superForm(
		{ name: '', categoryId: '' },
		{
			validators: zod4(subCategorySchema),
			onSubmit: async ({ cancel }) => {
				cancel();
				const data = $form;
				saving = true;
				try {
					const payload = { name: data.name };
					if (editingSubCategory) {
						await subCategoriesApi.update(editingSubCategory.ID, payload);
					} else {
						await subCategoriesApi.create(payload, Number(data.categoryId));
					}
					toast.success($t('catalog.toasts.sub_category_saved'));
					selectedCategoryFilter = String(data.categoryId);
					$form.name = '';
					editingSubCategory = null;
					drawerOpen = false;
					await loadSubCategories(Number(data.categoryId));
				} catch (error) {
					const errorMessage =
						(error as any)?.response?.data?.error || 'Unable to save sub-category';
					toast.error($t('catalog.toasts.sub_category_save_fail'), { description: errorMessage });
				} finally {
					saving = false;
				}
			}
		}
	);

	const subCategoryColumns = $derived([
		{ header: $t('catalog.sub_categories.form.name'), accessorKey: 'Name' },
		{ header: $t('catalog.common.actions'), accessorKey: 'id', class: 'text-right' }
	]);

	const loadCategories = async () => {
		loading = true;
		try {
			const categoryList = await categoriesApi.list();
			categories = Array.isArray(categoryList) ? categoryList : [categoryList];
		} catch (error: any) {
			const errorMessage = error.response?.data?.error || 'Unable to load categories';
			toast.error('Failed to Load Catalog', { description: errorMessage });
		} finally {
			loading = false;
		}
	};

	const loadSubCategories = async (categoryId: number) => {
		if (!categoryId) {
			subCategories = [];
			return;
		}
		loading = true;
		try {
			const list = await subCategoriesApi.list(categoryId);
			subCategories = Array.isArray(list)
				? list.filter((sc): sc is SubCategory => Boolean(sc && typeof sc === 'object' && sc.ID))
				: [];
		} catch (error) {
			const status = (error as { response?: { status?: number } })?.response?.status;
			if (status === 404) {
				subCategories = [];
				return;
			}
			const errorMessage = (error as any)?.response?.data?.error || 'Unable to load sub-categories';
			toast.error('Failed to Load Sub-Categories', { description: errorMessage });
		} finally {
			loading = false;
		}
	};

	const deleteSubCategory = async (subCategory: SubCategory) => {
		if (!window.confirm($t('catalog.toasts.confirm_delete', { name: subCategory.Name }))) return;
		try {
			await subCategoriesApi.remove(subCategory.ID);
			toast.success($t('catalog.toasts.sub_category_removed'));
			await loadSubCategories(Number(selectedCategoryFilter));
		} catch (error: any) {
			const errorMessage = error.response?.data?.error || 'Unable to delete sub-category';
			toast.error($t('catalog.toasts.sub_category_remove_fail'), { description: errorMessage });
		}
	};

	const openCreateDrawer = () => {
		editingSubCategory = null;
		reset({ data: { name: '', categoryId: selectedCategoryFilter || '' } });
		drawerOpen = true;
	};

	const openEditDrawer = (subCategory: SubCategory) => {
		editingSubCategory = subCategory;
		reset({
			data: {
				name: subCategory.Name,
				categoryId: String(subCategory.CategoryID)
			}
		});
		drawerOpen = true;
	};

	$effect(() => {
		const token = refreshToken;
		if (token >= 0) {
			untrack(() => {
				void loadCategories();
				if (selectedCategoryFilter) {
					void loadSubCategories(Number(selectedCategoryFilter));
				}
			});
		}
	});
</script>

<div class="flex min-w-0 flex-col gap-4">
	<div class="panel p-4">
		<div class="flex flex-col gap-4 sm:flex-row sm:items-center sm:justify-between">
			<div class="min-w-0 space-y-1">
				<h2 class="section-title">{$t('catalog.sub_categories.title')}</h2>
				<p class="text-sm text-muted-foreground">{$t('catalog.sub_categories.subtitle')}</p>
			</div>
			<div class="flex flex-col gap-3 sm:flex-row sm:items-center">
				<div class="w-full sm:w-64">
					<Select
						bind:value={selectedCategoryFilter}
						options={categoryOptions}
						placeholder={$t('catalog.sub_categories.select_category')}
						style="h-10"
						onchange={(val) => loadSubCategories(Number(val))}
					/>
				</div>
				{#if auth.hasPermission('categories.write')}
					<Button class="btn-soothe h-10 px-4 text-sm font-semibold" onclick={openCreateDrawer}>
						<PlusCircle class="h-4 w-4" />
						{$t('catalog.sub_categories.form.create_title')}
					</Button>
				{/if}
			</div>
		</div>
	</div>

	{#if !selectedCategoryFilter}
		<div class="panel flex flex-col items-center justify-center gap-2 px-6 py-14 text-center">
			<div
				class="mb-1 flex h-14 w-14 items-center justify-center rounded-2xl bg-muted text-muted-foreground"
			>
				<Layers class="h-7 w-7" strokeWidth={1.5} />
			</div>
			<p class="text-base font-medium text-foreground">
				{$t('catalog.sub_categories.empty_state')}
			</p>
			<p class="max-w-sm text-sm text-muted-foreground">
				{$t('catalog.sub_categories.empty_subtitle')}
			</p>
		</div>
	{:else}
		<EntityTable
			caption="Sub-categories catalog"
			itemLabel="sub-categories"
			data={subCategories.filter((sc) => sc.CategoryID === Number(selectedCategoryFilter))}
			columns={subCategoryColumns}
			{loading}
			onRowClick={(subCategory) => goto(subCategoryHref(subCategory.ID))}
		>
			{#snippet children(subCategory)}
				<td class="font-medium text-foreground">
					<a
						href={subCategoryHref(subCategory.ID)}
						onclick={(e) => e.stopPropagation()}
						class="hover:text-primary hover:underline"
					>
						{subCategory.Name}
					</a>
				</td>
				<td class="text-right">
					<div class="flex items-center justify-end gap-1">
						<Button
							size="icon"
							variant="ghost"
							class="h-8 w-8 text-muted-foreground hover:bg-muted hover:text-foreground"
							aria-label={`Quick view ${subCategory.Name}`}
							title="Quick view side sheet"
							onclick={(event) => {
								event.stopPropagation();
								onViewDetails(subCategory, 'sub-categories');
							}}
						>
							<PanelRightOpen class="h-3.5 w-3.5" />
						</Button>
						{#if auth.hasPermission('categories.write')}
							<Button
								size="sm"
								variant="ghost"
								class="h-8 px-2.5 text-muted-foreground hover:bg-muted hover:text-foreground"
								onclick={(event) => {
									event.stopPropagation();
									openEditDrawer(subCategory);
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
									deleteSubCategory(subCategory);
								}}
							>
								{$t('catalog.common.delete')}
							</Button>
						{/if}
					</div>
				</td>
			{/snippet}
		</EntityTable>
	{/if}
</div>

{#if auth.hasPermission('categories.write')}
	<FormDrawer
		bind:open={drawerOpen}
		size="sm"
		overline="Catalog · Sub-Category"
		title={editingSubCategory
			? $t('catalog.sub_categories.form.update_title')
			: $t('catalog.sub_categories.form.create_title')}
		subtitle={editingSubCategory
			? 'Update the sub-category label.'
			: 'Nest a sub-category inside a parent product category.'}
		icon={Layers}
	>
		<form id={formId} method="POST" use:enhance class="space-y-4">
			<fieldset class="form-section space-y-4">
				<legend class="form-legend">Sub-Category Details</legend>
				<div>
					<label for="subcat-parent" class="field-label">
						Parent Category <span class="text-danger" aria-hidden="true">*</span>
					</label>
					<Select
						bind:value={$form.categoryId}
						options={categoryOptions}
						disabled={Boolean(editingSubCategory)}
						placeholder={$t('catalog.sub_categories.form.select_category')}
						style="h-10"
					/>
					{#if $errors.categoryId}
						<p class="mt-1 text-xs font-medium text-danger" role="alert">{$errors.categoryId}</p>
					{/if}
				</div>

				<div>
					<label for="subcat-name" class="field-label">
						{$t('catalog.sub_categories.form.name')} <span class="text-danger" aria-hidden="true">*</span>
					</label>
					<Input
						id="subcat-name"
						name="name"
						required
						class="glass-input h-10 w-full px-3 text-sm"
						placeholder="e.g. Copper Wires, Basmati Rice"
						aria-invalid={$errors.name ? 'true' : undefined}
						bind:value={$form.name}
					/>
					{#if $errors.name}
						<p class="mt-1 text-xs font-medium text-danger" role="alert">{$errors.name}</p>
					{/if}
				</div>
			</fieldset>
		</form>

		{#snippet footer()}
			<div class="flex items-center justify-between gap-3">
				<Button
					type="button"
					variant="ghost"
					onclick={() => {
						editingSubCategory = null;
						drawerOpen = false;
					}}
				>
					Cancel
				</Button>
				<Button
					type="submit"
					form={formId}
					class="btn-soothe h-10 px-5 text-sm font-semibold"
					disabled={saving}
				>
					{#if saving}
						<Loader2 class="mr-2 h-4 w-4 animate-spin" />
					{/if}
					{editingSubCategory ? $t('catalog.common.update') : $t('catalog.common.create')}
				</Button>
			</div>
		{/snippet}
	</FormDrawer>
{/if}
