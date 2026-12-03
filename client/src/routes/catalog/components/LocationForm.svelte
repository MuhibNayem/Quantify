<script lang="ts">
	import { untrack } from 'svelte';
	import { superForm } from 'sveltekit-superforms';
	import { zod4 } from 'sveltekit-superforms/adapters';
	import { locationSchema } from '$lib/schemas/location';
	import { locationsApi } from '$lib/api/resources';
	import type { Location } from '$lib/types';
	import { toast } from 'svelte-sonner';
	import { t } from '$lib/i18n';
	import { Input } from '$lib/components/ui/input';
	import { Button } from '$lib/components/ui/button';
	import FormDrawer from '$lib/components/ui/form-drawer.svelte';
	import { Loader2, MapPin } from 'lucide-svelte';

	let {
		open = $bindable(false),
		editing = null,
		onsaved,
		oncancel
	}: {
		open?: boolean;
		editing: Location | null;
		onsaved: () => void;
		oncancel?: () => void;
	} = $props();

	let saving = $state(false);
	const formId = 'catalog-location-form';

	const { form, errors, enhance, reset } = superForm(
		{ name: '', address: '' },
		{
			validators: zod4(locationSchema),
			onSubmit: async ({ cancel }) => {
				cancel();
				const data = $form;
				saving = true;
				try {
					if (editing) {
						await locationsApi.update(editing.ID, { name: data.name, address: data.address });
					} else {
						await locationsApi.create({ name: data.name, address: data.address });
					}
					toast.success($t('catalog.toasts.location_saved'));
					reset();
					open = false;
					onsaved();
				} catch (error) {
					const errorMessage = (error as any)?.response?.data?.error || 'Unable to save location';
					toast.error($t('catalog.toasts.location_save_fail'), { description: errorMessage });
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
				$form.address = current.Address ?? '';
			} else {
				reset();
			}
		});
	});
</script>

<FormDrawer
	bind:open
	size="md"
	overline="Catalog · Location"
	title={editing
		? $t('catalog.locations.form.update_title')
		: $t('catalog.locations.form.create_title')}
	subtitle={editing
		? 'Update store branch or warehouse details.'
		: 'Add a physical store branch, showroom, or stockroom.'}
	icon={MapPin}
>
	<form id={formId} method="POST" use:enhance class="space-y-4">
		<fieldset class="form-section space-y-4">
			<legend class="form-legend">Location Profile</legend>
			<div>
				<label for="loc-name" class="field-label">
					{$t('catalog.locations.form.name')} <span class="text-danger" aria-hidden="true">*</span>
				</label>
				<Input
					id="loc-name"
					name="name"
					required
					class="glass-input h-10 w-full px-3 text-sm"
					placeholder="e.g. Main Shop, Warehouse B"
					aria-invalid={$errors.name ? 'true' : undefined}
					bind:value={$form.name}
				/>
				{#if $errors.name}
					<p class="mt-1 text-xs font-medium text-danger" role="alert">{$errors.name}</p>
				{/if}
			</div>

			<div>
				<label for="loc-address" class="field-label">{$t('catalog.locations.form.address')}</label>
				<textarea
					id="loc-address"
					name="address"
					rows="3"
					autocomplete="street-address"
					class="glass-textarea w-full px-3 py-2 text-sm"
					placeholder="Street address, floor, or dock notes"
					aria-invalid={$errors.address ? 'true' : undefined}
					bind:value={$form.address}
				></textarea>
				{#if $errors.address}
					<p class="mt-1 text-xs font-medium text-danger" role="alert">{$errors.address}</p>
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
