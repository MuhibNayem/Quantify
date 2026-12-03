<script lang="ts">
	import { onMount } from 'svelte';
	import { toast } from 'svelte-sonner';
	import { fly } from 'svelte/transition';
	import { Input } from '$lib/components/ui/input';
	import { Button } from '$lib/components/ui/button';
	import { Select } from '$lib/components/ui/select';
	import FormDrawer from '$lib/components/ui/form-drawer.svelte';
	import { Label } from '$lib/components/ui/label';
	import { Switch } from '$lib/components/ui/switch';
	import HelpTip from '$lib/components/ui/help-tip.svelte';
	import { formatDateTime, formatCurrency } from '$lib/utils';
	import { cn } from '$lib/utils';
	import { settings } from '$lib/stores/settings';
	import { promotionsApi, productsApi, categoriesApi, subCategoriesApi } from '$lib/api/resources';
	import type { Promotion, Product, Category, SubCategory } from '$lib/types';
	import {
		Plus,
		Pencil,
		Trash2,
		Search,
		Tag,
		CalendarRange,
		Percent,
		AlertCircle,
		Layers,
		CheckCircle2
	} from 'lucide-svelte';
	import { superForm } from 'sveltekit-superforms';
	import { zod4 } from 'sveltekit-superforms/adapters';
	import { promotionSchema } from '$lib/schemas/promotion';

	const inputClass =
		'glass-input h-11 w-full px-3 text-sm text-foreground placeholder:text-muted-foreground';
	const selectClass = 'glass-input h-11 w-full rounded-md px-3 text-sm text-foreground';

	let promotions = $state<Promotion[]>([]);
	let loading = $state(false);
	let isDialogOpen = $state(false);
	let editingId = $state<number | null>(null);

	// Selection Data
	let products = $state<Product[]>([]);
	let categories = $state<Category[]>([]);
	let subCategories = $state<SubCategory[]>([]);
	let productSearch = $state('');

	const defaultPromotion = () => ({
		name: '',
		description: '',
		discountType: 'PERCENTAGE' as 'PERCENTAGE' | 'FIXED_AMOUNT',
		discountValue: 0,
		startDate: new Date().toISOString().slice(0, 16),
		endDate: new Date(Date.now() + 7 * 24 * 60 * 60 * 1000).toISOString().slice(0, 16),
		priority: 0,
		isActive: true,
		targetType: 'CATEGORY' as 'PRODUCT' | 'CATEGORY' | 'SUBCATEGORY',
		productId: null as number | null,
		categoryId: null as number | null,
		subCategoryId: null as number | null
	});

	const { form, errors, enhance, reset } = superForm(defaultPromotion(), {
		validators: zod4(promotionSchema),
		onSubmit: async ({ cancel }) => {
			cancel();
			const data = $form;
			try {
				const payload: any = {
					name: data.name,
					description: data.description,
					discountType: data.discountType,
					discountValue: Number(data.discountValue),
					startDate: new Date(data.startDate).toISOString(),
					endDate: new Date(data.endDate).toISOString(),
					priority: Number(data.priority),
					isActive: data.isActive
				};

				if (data.targetType === 'PRODUCT') {
					if (!data.productId) {
						toast.error('Please select a product');
						return;
					}
					payload.productId = Number(data.productId);
				} else if (data.targetType === 'SUBCATEGORY') {
					if (!data.subCategoryId) {
						toast.error('Please select a sub-category');
						return;
					}
					payload.subCategoryId = Number(data.subCategoryId);
					payload.categoryId = Number(data.categoryId);
				} else {
					if (!data.categoryId) {
						toast.error('Please select a category');
						return;
					}
					payload.categoryId = Number(data.categoryId);
				}

				if (editingId) {
					await promotionsApi.update(editingId, payload);
					toast.success('Promotion updated');
				} else {
					await promotionsApi.create(payload);
					toast.success('Promotion created');
				}
				isDialogOpen = false;
				loadPromotions();
			} catch (error: any) {
				const msg = error.response?.data?.error || 'Operation failed';
				toast.error(msg);
			}
		}
	});

	// Derived Options for Select Components
	const categoryOptions = $derived(categories.map((c) => ({ value: String(c.ID), label: c.Name })));
	const subCategoryOptions = $derived(
		subCategories.map((s) => ({ value: String(s.ID), label: s.Name }))
	);
	const discountTypeOptions = $derived([
		{ value: 'PERCENTAGE', label: 'Percentage (%)' },
		{ value: 'FIXED_AMOUNT', label: `Fixed Amount (${$settings.currency_symbol})` }
	]);

	onMount(async () => {
		await loadPromotions();
		await loadCategories();
	});

	async function loadPromotions() {
		loading = true;
		try {
			promotions = await promotionsApi.list();
		} catch (error) {
			toast.error('Failed to load promotions');
		} finally {
			loading = false;
		}
	}

	async function loadCategories() {
		try {
			categories = await categoriesApi.list();
		} catch (e) {
			console.error(e);
		}
	}

	async function handleCategorySelect(catIdStr: string) {
		const catId = Number(catIdStr);
		$form.categoryId = catId;
		$form.subCategoryId = null; // Reset subcat

		if (catId) {
			try {
				const subs = await subCategoriesApi.list(catId);
				subCategories = Array.isArray(subs) ? subs.filter(Boolean) : [];
			} catch {
				subCategories = [];
			}
		} else {
			subCategories = [];
		}
	}

	async function searchProducts(term: string) {
		if (term.length < 2) return;
		try {
			const res = await productsApi.list(1, 20, term);
			products = res.products;
		} catch (e) {
			console.error(e);
		}
	}

	function resetForm() {
		editingId = null;
		reset({ data: defaultPromotion() });
		subCategories = [];
		products = [];
		productSearch = '';
	}

	function openCreateDialog() {
		resetForm();
		isDialogOpen = true;
	}

	function openEditDialog(promo: Promotion) {
		editingId = promo.ID;
		if (promo.CategoryID) {
			subCategoriesApi
				.list(promo.CategoryID)
				.then((subs) => {
					subCategories = Array.isArray(subs) ? subs.filter(Boolean) : [];
				})
				.catch(() => {
					subCategories = [];
				});
		} else {
			subCategories = [];
		}

		reset({
			data: {
				name: promo.Name,
				description: promo.Description || '',
				discountType: promo.DiscountType,
				discountValue: promo.DiscountValue,
				startDate: promo.StartDate ? promo.StartDate.slice(0, 16) : '',
				endDate: promo.EndDate ? promo.EndDate.slice(0, 16) : '',
				priority: promo.Priority,
				isActive: promo.IsActive,
				targetType: promo.ProductID ? 'PRODUCT' : promo.SubCategoryID ? 'SUBCATEGORY' : 'CATEGORY',
				productId: promo.ProductID || null,
				categoryId: promo.CategoryID || null,
				subCategoryId: promo.SubCategoryID || null
			}
		});

		if (promo.Product) {
			products = [promo.Product];
			productSearch = promo.Product.Name;
		} else {
			products = [];
			productSearch = '';
		}

		isDialogOpen = true;
	}

	async function handleDelete(id: number) {
		if (!confirm('Are you sure you want to delete this promotion?')) return;
		try {
			await promotionsApi.delete(id);
			promotions = promotions.filter((p) => p.ID !== id);
			toast.success('Promotion deleted');
		} catch (error) {
			toast.error('Failed to delete promotion');
		}
	}

	function getTargetLabel(p: Promotion) {
		if (p.Product) return { type: 'Product', name: p.Product.Name };
		if (p.SubCategory) return { type: 'Sub-Category', name: p.SubCategory.Name };
		if (p.Category) return { type: 'Category', name: p.Category.Name };
		return { type: 'Global', name: 'All Items' };
	}

	function onCategoryChange(val: string) {
		handleCategorySelect(val);
	}

	function onSubCategoryChange(val: string) {
		$form.subCategoryId = val ? Number(val) : null;
	}

	function onDiscountTypeChange(val: string) {
		$form.discountType = val as 'PERCENTAGE' | 'FIXED_AMOUNT';
	}
</script>

<div class="relative min-h-screen p-6 lg:p-10">
	<div class="mx-auto max-w-7xl space-y-8">
		<!-- Header -->
		<div class="page-header" data-animate="fade-up">
			<div class="min-w-0 space-y-2">
				<p class="overline">Pricing · Campaigns</p>
				<h1 class="page-title">Promotions & Discounts</h1>
				<p class="page-sub">Manage dynamic pricing rules, sales events, and granular discounts.</p>
			</div>

			<div class="flex flex-wrap items-center gap-2">
				<Button onclick={openCreateDialog} class="btn-soothe h-10 px-5 text-sm font-semibold">
					<Plus class="h-4 w-4" /> New Promotion
				</Button>
			</div>
		</div>

		{#if loading}
			<div class="grid gap-5 md:grid-cols-2 xl:grid-cols-3">
				{#each Array(6) as _}
					<div class="h-48 animate-pulse rounded-xl bg-muted/70"></div>
				{/each}
			</div>
		{:else}
			<div
				class="grid gap-5 md:grid-cols-2 xl:grid-cols-3"
				in:fly={{ y: 20, duration: 400, delay: 0 }}
			>
				{#each promotions as promo (promo.ID)}
					{@const target = getTargetLabel(promo)}
					<div class="glass-hoverable group relative flex flex-col overflow-hidden">
						<!-- Active Indicator -->
						<div class="absolute top-4 right-4 flex items-center gap-2 p-1">
							{#if promo.IsActive}
								<span class="live-dot" aria-hidden="true"></span>
							{:else}
								<span class="h-2 w-2 rounded-full bg-border" aria-hidden="true"></span>
							{/if}
						</div>

						<!-- Card Header -->
						<div class="border-b border-border/80 p-5">
							<div class="min-w-0 pr-6">
								<h3 class="line-clamp-1 text-base font-semibold text-foreground">
									{promo.Name}
								</h3>
								<p
									class="mt-1 line-clamp-2 min-h-[1.5em] text-xs font-medium text-muted-foreground"
								>
									{promo.Description || 'No description provided'}
								</p>
							</div>

							<div class="mt-4 flex flex-wrap items-center gap-2">
								<span class="badge-info">
									<Layers class="h-3 w-3" />
									{target.type}
								</span>
								<span class="badge-neutral">{target.name}</span>
							</div>
						</div>

						<!-- Card Content -->
						<div class="flex-1 space-y-4 p-5">
							<div class="flex items-center justify-between rounded-lg bg-muted/70 px-3 py-2.5">
								<span class="overline">Discount</span>
								<span class="num-mono text-lg font-semibold text-primary">
									{#if promo.DiscountType === 'PERCENTAGE'}
										{promo.DiscountValue}% OFF
									{:else}
										-{formatCurrency(promo.DiscountValue)}
									{/if}
								</span>
							</div>

							<div class="space-y-2 text-sm">
								<div class="flex items-center justify-between gap-3">
									<span class="flex items-center text-xs font-medium text-muted-foreground">
										<CalendarRange class="mr-2 h-3.5 w-3.5" /> Period
									</span>
									<span class="num-mono text-xs font-medium text-foreground">
										{formatDateTime(promo.StartDate).split(',')[0]} - {formatDateTime(
											promo.EndDate
										).split(',')[0]}
									</span>
								</div>
								<div class="flex items-center justify-between gap-3">
									<span class="flex items-center text-xs font-medium text-muted-foreground">
										<AlertCircle class="mr-2 h-3.5 w-3.5" /> Priority
									</span>
									<span class="badge-neutral num-mono">{promo.Priority}</span>
								</div>
							</div>
						</div>

						<!-- Card Footer -->
						<div
							class="mt-auto flex items-center justify-between border-t border-border/80 bg-muted/40 px-4 py-2.5"
						>
							<span
								class={cn('overline', promo.IsActive ? 'text-success' : 'text-muted-foreground')}
							>
								{promo.IsActive ? 'Active Now' : 'Inactive'}
							</span>
							<div class="flex items-center gap-1">
								<Button
									variant="ghost"
									size="icon"
									class="h-8 w-8 rounded-md text-muted-foreground hover:bg-muted hover:text-primary"
									onclick={() => openEditDialog(promo)}
								>
									<Pencil class="h-4 w-4" />
								</Button>
								<Button
									variant="ghost"
									size="icon"
									class="h-8 w-8 rounded-md text-muted-foreground hover:bg-danger/10 hover:text-danger"
									onclick={() => handleDelete(promo.ID)}
								>
									<Trash2 class="h-4 w-4" />
								</Button>
							</div>
						</div>
					</div>
				{:else}
					<div
						class="panel col-span-full flex flex-col items-center justify-center gap-2 px-6 py-16 text-center"
					>
						<div
							class="bg-muted text-muted-foreground mb-1 flex h-16 w-16 items-center justify-center rounded-2xl"
						>
							<Tag class="h-8 w-8" strokeWidth={1.5} />
						</div>
						<h3 class="text-foreground text-lg font-semibold">No Promotions Found</h3>
						<p class="text-muted-foreground text-sm">Create your first promotion to boost sales.</p>
						<Button
							onclick={openCreateDialog}
							variant="secondary"
							class="btn-soft mt-3 h-10 px-4 text-sm"
						>
							Create Promotion
						</Button>
					</div>
				{/each}
			</div>
		{/if}
	</div>

	<!-- Create/Edit Slide-Over Drawer -->
	<FormDrawer
		bind:open={isDialogOpen}
		size="lg"
		overline="Marketing · Promotion"
		title={editingId ? 'Edit Promotion' : 'Create Promotion'}
		subtitle="Configure discount rules and targeting. Higher priority rules override overlapping ones."
		icon={Tag}
	>
		<form method="POST" use:enhance id="promotion-form" class="space-y-5">
			<fieldset class="form-section space-y-4">
				<legend class="form-legend">Campaign Identity</legend>
				<div class="grid grid-cols-1 gap-4 sm:grid-cols-2">
					<div>
						<label for="promo-name" class="field-label">
							Name <span class="text-danger" aria-hidden="true">*</span>
						</label>
						<Input
							id="promo-name"
							required
							bind:value={$form.name}
							placeholder="e.g. Summer Sale"
							class={inputClass}
						/>
						{#if $errors.name}
							<p class="mt-1 text-xs font-semibold text-danger" role="alert">{$errors.name}</p>
						{/if}
					</div>
					<div>
						<label for="promo-priority" class="field-label">Priority</label>
						<Input
							id="promo-priority"
							type="number"
							bind:value={$form.priority}
							min="0"
							class="{inputClass} num-mono"
						/>
					</div>
				</div>

				<div>
					<label for="promo-desc" class="field-label">Description</label>
					<Input
						id="promo-desc"
						bind:value={$form.description}
						placeholder="Internal note..."
						class={inputClass}
					/>
				</div>
			</fieldset>

			<fieldset class="form-section space-y-4">
				<legend class="form-legend">Discount & Schedule</legend>
				<div class="grid grid-cols-1 gap-4 sm:grid-cols-2">
					<div>
						<span class="field-label flex items-center gap-1">
							Discount Type
							<HelpTip
								text="PERCENTAGE applies a % off the price; FIXED_AMOUNT subtracts a flat currency value."
							/>
						</span>
						<Select
							value={$form.discountType}
							options={discountTypeOptions}
							onchange={onDiscountTypeChange}
							placeholder="Select Type"
							style="h-10"
						/>
					</div>
					<div>
						<label for="promo-value" class="field-label">
							Value <span class="text-danger" aria-hidden="true">*</span>
						</label>
						<div class="relative">
							<Input
								id="promo-value"
								type="number"
								bind:value={$form.discountValue}
								min="0"
								step="0.01"
								class="{inputClass} num-mono h-10 pl-10 text-base font-semibold text-primary"
							/>
							<div
								class="pointer-events-none absolute top-1/2 left-3 -translate-y-1/2 text-muted-foreground"
							>
								{#if $form.discountType === 'PERCENTAGE'}
									<Percent class="h-4 w-4" />
								{:else}
									<span class="text-xs font-semibold">{$settings.currency_symbol}</span>
								{/if}
							</div>
						</div>
					</div>
				</div>

				<div class="grid grid-cols-1 gap-4 sm:grid-cols-2">
					<div>
						<label for="promo-start" class="field-label">
							Start Date <span class="text-danger" aria-hidden="true">*</span>
						</label>
						<Input
							id="promo-start"
							type="datetime-local"
							bind:value={$form.startDate}
							class="{inputClass} num-mono h-10"
						/>
						{#if $errors.startDate}
							<p class="mt-1 text-xs font-semibold text-danger" role="alert">{$errors.startDate}</p>
						{/if}
					</div>
					<div>
						<label for="promo-end" class="field-label">
							End Date <span class="text-danger" aria-hidden="true">*</span>
						</label>
						<Input
							id="promo-end"
							type="datetime-local"
							bind:value={$form.endDate}
							class="{inputClass} num-mono h-10"
						/>
						{#if $errors.endDate}
							<p class="mt-1 text-xs font-semibold text-danger" role="alert">{$errors.endDate}</p>
						{/if}
					</div>
				</div>
			</fieldset>

			<fieldset class="form-section space-y-4">
				<legend class="form-legend">Targeting Rules</legend>

				<div class="flex rounded-lg bg-muted p-1">
					{#each [{ val: 'CATEGORY', label: 'Category' }, { val: 'SUBCATEGORY', label: 'Sub-Category' }, { val: 'PRODUCT', label: 'Product' }] as option}
						<label class="relative flex-1 cursor-pointer">
							<input
								type="radio"
								class="peer sr-only"
								name="target"
								value={option.val}
								bind:group={$form.targetType}
							/>
							<div
								class="flex items-center justify-center rounded-md py-2 text-xs font-semibold text-muted-foreground transition-all duration-200 peer-checked:bg-card peer-checked:text-primary peer-checked:shadow-sm"
							>
								{option.label}
							</div>
						</label>
					{/each}
				</div>

				<div class="space-y-4 pt-1">
					{#if $form.targetType === 'CATEGORY' || $form.targetType === 'SUBCATEGORY'}
						<div in:fly={{ y: 5, duration: 200 }}>
							<span class="field-label">Select Category</span>
							<Select
								value={$form.categoryId ? String($form.categoryId) : ''}
								options={categoryOptions}
								onchange={onCategoryChange}
								placeholder="Choose a category..."
								style="h-10"
							/>
						</div>
					{/if}

					{#if $form.targetType === 'SUBCATEGORY'}
						<div in:fly={{ y: 5, duration: 200 }}>
							<span class="field-label">Select Sub-Category</span>
							<Select
								value={$form.subCategoryId ? String($form.subCategoryId) : ''}
								options={subCategoryOptions}
								onchange={onSubCategoryChange}
								disabled={!$form.categoryId || subCategories.length === 0}
								placeholder="Choose a sub-category..."
								style="h-10"
							/>
						</div>
					{/if}

					{#if $form.targetType === 'PRODUCT'}
						<div in:fly={{ y: 5, duration: 200 }}>
							<label for="promo-product-search" class="field-label">Find Product</label>
							<div class="group relative">
								<Search class="absolute top-3 left-3 h-4 w-4 text-muted-foreground" />
								<Input
									id="promo-product-search"
									class="{inputClass} h-10 pl-10"
									placeholder="Search by name or SKU..."
									bind:value={productSearch}
									oninput={(e) => searchProducts(e.currentTarget.value)}
								/>
							</div>

							{#if products.length > 0}
								<div class="mt-2 px-1 text-xs font-medium text-muted-foreground">
									Found {products.length} matches
								</div>
								<div class="custom-scrollbar surface-2 mt-2 max-h-[160px] overflow-y-auto p-1">
									{#each products as textProd}
										<button
											type="button"
											class="group flex w-full items-center justify-between gap-3 rounded-md px-3 py-2 text-left text-sm transition-colors hover:bg-muted {$form.productId ===
											textProd.ID
												? 'bg-accent text-accent-foreground'
												: ''}"
											onclick={() => ($form.productId = textProd.ID)}
										>
											<span class="truncate font-medium text-foreground">{textProd.Name}</span>
											<span class="badge-neutral num-mono">{textProd.SKU}</span>
										</button>
									{/each}
								</div>
							{/if}
							{#if $form.productId}
								<div
									class="mt-3 flex items-center justify-between gap-3 rounded-lg border border-success/25 bg-success/10 px-3 py-2.5 text-success"
								>
									<div class="flex items-center gap-2 text-sm font-medium">
										<CheckCircle2 class="h-4 w-4 text-success" />
										Product Selected
									</div>
									<span class="num-mono rounded-md border border-success/30 bg-card px-2 py-0.5 text-xs"
										>ID: {$form.productId}</span
									>
								</div>
							{/if}
						</div>
					{/if}
				</div>
			</fieldset>

			<div
				class={cn(
					'flex items-center gap-3 rounded-xl border p-4 transition-colors duration-200',
					$form.isActive ? 'border-success/30 bg-success/10' : 'border-border bg-muted/50'
				)}
			>
				<Switch bind:checked={$form.isActive} id="active-mode" />
				<div class="flex flex-col">
					<Label
						for="active-mode"
						class={cn(
							'cursor-pointer text-sm font-semibold transition-colors',
							$form.isActive ? 'text-success' : 'text-muted-foreground'
						)}
					>
						{$form.isActive ? 'Promotion Active' : 'Promotion Inactive'}
					</Label>
					<span
						class={cn(
							'text-xs transition-colors',
							$form.isActive ? 'text-success/80' : 'text-muted-foreground'
						)}
					>
						{$form.isActive
							? 'Live immediately upon saving'
							: 'Saved as draft, not visible to customers'}
					</span>
				</div>
			</div>
		</form>

		{#snippet footer()}
			<div class="flex items-center justify-between gap-3">
				<Button
					type="button"
					variant="ghost"
					onclick={() => (isDialogOpen = false)}
				>
					Cancel
				</Button>
				<Button
					type="submit"
					form="promotion-form"
					class="btn-soothe h-10 px-6 text-sm font-semibold"
				>
					{editingId ? 'Save Changes' : 'Create Promotion'}
				</Button>
			</div>
		{/snippet}
	</FormDrawer>
</div>
