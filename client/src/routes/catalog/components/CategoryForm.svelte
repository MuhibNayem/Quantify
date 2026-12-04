<script lang="ts">
	import { untrack } from 'svelte';
	import { superForm } from 'sveltekit-superforms';
	import { zod4 } from 'sveltekit-superforms/adapters';
	import { categorySchema } from '$lib/schemas/category';
	import { categoriesApi } from '$lib/api/resources';
	import type { Category } from '$lib/types';
	import { toast } from 'svelte-sonner';
	import { t } from '$lib/i18n';
	import { Input } from '$lib/components/ui/input';
	import { Button } from '$lib/components/ui/button';
	import FormDrawer from '$lib/components/ui/form-drawer.svelte';
	import { FolderTree, Loader2 } from 'lucide-svelte';

	let {
		open = $bindable(false),
		editing = null,
		onsaved,
		oncancel
	}: {
		open?: boolean;
		editing: Category | null;
		onsaved: () => void;
		oncancel?: () => void;
	} = $props();

	let saving = $state(false);
	const formId = 'catalog-category-form';

	const { form, errors, enhance, reset } = superForm(
		{ name: '' },
		{
			validators: zod4(categorySchema),
			onSubmit: async ({ cancel }) => {
				cancel();
				const data = $form;
				saving = true;
				try {
					if (editing) {
						await categoriesApi.update(editing.ID, { name: data.name });
					} else {
						await categoriesApi.create({ name: data.name });
					}
					toast.success($t('catalog.toasts.category_saved'));
					reset();
					open = false;
					onsaved();
				} catch (error) {
					const errorMessage = (error as any)?.response?.data?.error || 'Unable to save category';
					toast.error($t('catalog.toasts.category_save_fail'), { description: errorMessage });
				} finally {
					saving = false;
				}
			}
		}
	);

	$effect(() => {
		const current = editing;
		const isOpen = open;
		untrack(() => {
			if (!isOpen) return;
			if (current) {
				$form.name = current.Name;
			} else {
				reset();
			}
		});
	});
</script>

<FormDrawer
	bind:open
	size="sm"
	overline="Catalog · Category"
	title={editing
		? $t('catalog.categories.form.update_title')
		: $t('catalog.categories.form.create_title')}
	subtitle={editing
		? 'Rename this top-level product category.'
		: 'Create a new top-level category to organize your inventory.'}
	icon={FolderTree}
>
	<form id={formId} method="POST" use:enhance class="space-y-4">
		<fieldset class="form-section space-y-3">
			<legend class="form-legend">Category Details</legend>
			<div>
				<label for="cat-name" class="field-label">
					{$t('catalog.categories.form.name')} <span class="text-danger" aria-hidden="true">*</span>
				</label>
				<Input
					id="cat-name"
					name="name"
					required
					class="glass-input h-10 w-full px-3 text-sm"
					placeholder="e.g. Cables & Wiring, Groceries"
					aria-invalid={$errors.name ? 'true' : undefined}
					bind:value={$form.name}
				/>
				<p class="field-hint">Shown across catalog filters, promotions, and POS tabs.</p>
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
					reset();
					open = false;
					oncancel?.();
				}}
			>
				Cancel
			</Button>
			<Button type="submit" form={formId} class="btn-soothe h-10 px-5 text-sm font-semibold" disabled={saving}>
				{#if saving}
					<Loader2 class="mr-2 h-4 w-4 animate-spin" />
				{/if}
				{editing ? $t('catalog.common.update') : $t('catalog.common.create')}
			</Button>
		</div>
	{/snippet}
</FormDrawer>
