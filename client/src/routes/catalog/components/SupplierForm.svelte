<script lang="ts">
	import { untrack } from 'svelte';
	import { superForm } from 'sveltekit-superforms';
	import { zod4 } from 'sveltekit-superforms/adapters';
	import { supplierSchema } from '$lib/schemas/supplier';
	import { suppliersApi } from '$lib/api/resources';
	import type { Supplier } from '$lib/types';
	import { toast } from 'svelte-sonner';
	import { t } from '$lib/i18n';
	import { Input } from '$lib/components/ui/input';
	import { Button } from '$lib/components/ui/button';
	import FormDrawer from '$lib/components/ui/form-drawer.svelte';
	import { Loader2, Truck } from 'lucide-svelte';

	let {
		open = $bindable(false),
		editing = null,
		onsaved,
		oncancel
	}: {
		open?: boolean;
		editing: Supplier | null;
		onsaved: () => void;
		oncancel?: () => void;
	} = $props();

	let saving = $state(false);
	const formId = 'catalog-supplier-form';

	const { form, errors, enhance, reset } = superForm(
		{ name: '', contactPerson: '', email: '', phone: '', address: '' },
		{
			validators: zod4(supplierSchema),
			onSubmit: async ({ cancel }) => {
				cancel();
				const data = $form;
				saving = true;
				try {
					const payload = {
						name: data.name,
						contactPerson: data.contactPerson,
						email: data.email,
						phone: data.phone,
						address: data.address
					};
					if (editing) {
						await suppliersApi.update(editing.ID, payload);
					} else {
						await suppliersApi.create(payload);
					}
					toast.success($t('catalog.toasts.supplier_saved'));
					reset();
					open = false;
					onsaved();
				} catch (error) {
					const errorMessage = (error as any)?.response?.data?.error || 'Unable to save supplier';
					toast.error($t('catalog.toasts.supplier_save_fail'), { description: errorMessage });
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
				$form.contactPerson = current.ContactPerson ?? '';
				$form.email = current.Email ?? '';
				$form.phone = current.Phone ?? '';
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
	overline="Catalog · Supplier"
	title={editing
		? $t('catalog.suppliers.form.update_title')
		: $t('catalog.suppliers.form.create_title')}
	subtitle={editing
		? 'Update supplier contact and procurement details.'
		: 'Register a vendor for purchase orders, stock receipts, and returns.'}
	icon={Truck}
>
	<form id={formId} method="POST" use:enhance class="space-y-4">
		<fieldset class="form-section space-y-4">
			<legend class="form-legend">Company & Contact</legend>
			<div>
				<label for="sup-name" class="field-label">
					{$t('catalog.suppliers.form.name')} <span class="text-danger" aria-hidden="true">*</span>
				</label>
				<Input
					id="sup-name"
					name="organization"
					autocomplete="organization"
					required
					class="glass-input h-10 w-full px-3 text-sm"
					placeholder="e.g. Dhaka Cable Industries"
					aria-invalid={$errors.name ? 'true' : undefined}
					bind:value={$form.name}
				/>
				{#if $errors.name}
					<p class="mt-1 text-xs font-medium text-danger" role="alert">{$errors.name}</p>
				{/if}
			</div>

			<div>
				<label for="sup-contact" class="field-label">
					{$t('catalog.suppliers.form.contact_person')}
				</label>
				<Input
					id="sup-contact"
					name="contactPerson"
					autocomplete="name"
					class="glass-input h-10 w-full px-3 text-sm"
					placeholder="Primary account representative"
					bind:value={$form.contactPerson}
				/>
			</div>
		</fieldset>

		<fieldset class="form-section space-y-4">
			<legend class="form-legend">Communication & Address</legend>
			<div class="grid grid-cols-1 gap-4 sm:grid-cols-2">
				<div>
					<label for="sup-email" class="field-label">{$t('catalog.suppliers.form.email')}</label>
					<Input
						id="sup-email"
						name="email"
						type="email"
						autocomplete="email"
						autocorrect="off"
						autocapitalize="none"
						spellcheck="false"
						class="glass-input h-10 w-full px-3 text-sm"
						placeholder="orders@supplier.com"
						aria-invalid={$errors.email ? 'true' : undefined}
						bind:value={$form.email}
					/>
					{#if $errors.email}
						<p class="mt-1 text-xs font-medium text-danger" role="alert">{$errors.email}</p>
					{/if}
				</div>

				<div>
					<label for="sup-phone" class="field-label">{$t('catalog.suppliers.form.phone')}</label>
					<Input
						id="sup-phone"
						name="tel"
						type="tel"
						autocomplete="tel"
						class="glass-input num-mono h-10 w-full px-3 text-sm"
						placeholder="+880 1700-000000"
						bind:value={$form.phone}
					/>
				</div>
			</div>

			<div>
				<label for="sup-address" class="field-label">{$t('catalog.suppliers.form.address')}</label>
				<textarea
					id="sup-address"
					name="address"
					rows="3"
					autocomplete="street-address"
					class="glass-textarea w-full px-3 py-2 text-sm"
					placeholder="Warehouse or billing street address"
					bind:value={$form.address}
				></textarea>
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
