<script lang="ts">
	import { onMount } from 'svelte';
	import { page } from '$app/stores';
	import { toast } from 'svelte-sonner';
	import { catalogTabHref, productHref, subCategoryHref } from '$lib/products/links';
	import { Input } from '$lib/components/ui/input';
	import { Button } from '$lib/components/ui/button';
	import { Select } from '$lib/components/ui/select';
	import FormDrawer from '$lib/components/ui/form-drawer.svelte';
	import { Switch } from '$lib/components/ui/switch';
	import ProductSelector from '$lib/components/ui/product-selector.svelte';
	import EmptyState from '$lib/components/ui/empty-state.svelte';
	import WorkspaceHeader from '$lib/components/layout/WorkspaceHeader.svelte';
	import { DateInput } from '$lib/components/ui/date-input';
	import { formatCurrency, cn } from '$lib/utils';
	import { settings } from '$lib/stores/settings';
	import { promotionsApi, categoriesApi, subCategoriesApi } from '$lib/api/resources';
	import type { Promotion, Category, SubCategory } from '$lib/types';
	import {
		Archive,
		ArchiveRestore,
		CalendarRange,
		Clock,
		Layers,
		Loader2,
		Megaphone,
		Package,
		Pause,
		Pencil,
		Percent,
		Play,
		Plus,
		Radio,
		Tag,
		Trash2
	} from 'lucide-svelte';
	import { superForm } from 'sveltekit-superforms';
	import { zod4 } from 'sveltekit-superforms/adapters';
	import { promotionSchema } from '$lib/schemas/promotion';

	// Sections live in the sidebar sub-menu as /promotions?view=…
	const view = $derived($page.url.searchParams.get('view') === 'archive' ? 'archive' : 'campaigns');

	// formatCurrency reads a non-reactive config; depending on $settings here
	// re-renders amounts once the shop's currency has loaded.
	const money = $derived.by(() => {
		void $settings.currency_code;
		return (n: number) => formatCurrency(n);
	});
	// ── Dates: campaigns run whole days in the shop's local time ────────
	const localDay = (iso?: string | null) => {
		if (!iso) return '';
		const d = new Date(iso);
		return `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, '0')}-${String(d.getDate()).padStart(2, '0')}`;
	};
	const dayStart = (day: string) => new Date(`${day}T00:00:00`).toISOString();
	const dayEnd = (day: string) => new Date(`${day}T23:59:59`).toISOString();
	const fmtDay = (iso?: string | null) =>
		iso ? new Date(iso).toLocaleDateString(undefined, { day: 'numeric', month: 'short', year: 'numeric' }) : '—';
	const todayDay = () => localDay(new Date().toISOString());

	// ── Campaign state ──────────────────────────────────────────────────
	type Status = 'live' | 'scheduled' | 'paused' | 'ended';
	const STATUS: Record<Status, { label: string; tone: string; hint: string }> = {
		live: { label: 'Live now', tone: 'success', hint: 'Applying at checkout right now' },
		scheduled: { label: 'Scheduled', tone: 'info', hint: 'Starts automatically on its start date' },
		paused: { label: 'Paused', tone: 'neutral', hint: 'Switched off; resume any time' },
		ended: { label: 'Ended', tone: 'warning', hint: 'Past its end date; archive to tidy up' }
	};
	function statusOf(p: Promotion, now = Date.now()): Status {
		const start = new Date(p.StartDate).getTime();
		const end = new Date(p.EndDate).getTime();
		if (end < now) return 'ended';
		if (!p.IsActive) return 'paused';
		if (start > now) return 'scheduled';
		return 'live';
	}
	function progressOf(p: Promotion) {
		const start = new Date(p.StartDate).getTime();
		const end = new Date(p.EndDate).getTime();
		if (end <= start) return 1;
		return Math.min(1, Math.max(0, (Date.now() - start) / (end - start)));
	}
	function timeNote(p: Promotion, s: Status) {
		const day = 86_400_000;
		if (s === 'scheduled') {
			const d = Math.ceil((new Date(p.StartDate).getTime() - Date.now()) / day);
			return d <= 1 ? 'Starts tomorrow' : `Starts in ${d} days`;
		}
		if (s === 'live' || s === 'paused') {
			const d = Math.ceil((new Date(p.EndDate).getTime() - Date.now()) / day);
			return d <= 0 ? 'Ends today' : d === 1 ? 'Ends tomorrow' : `${d} days left`;
		}
		return `Ended ${fmtDay(p.EndDate)}`;
	}
	const discountLabel = (p: Promotion) =>
		p.DiscountType === 'PERCENTAGE' ? `${p.DiscountValue}% off` : `${money(p.DiscountValue)} off`;
	function targetOf(p: Promotion) {
		if (p.Product) {
			return {
				kind: 'Product',
				name: p.Product.Name,
				icon: Package,
				href: productHref(p.Product, { fallbackId: p.ProductID, tab: 'performance' })
			};
		}
		if (p.SubCategory) {
			return {
				kind: 'Sub-category',
				name: p.SubCategory.Name,
				icon: Layers,
				href: p.SubCategoryID ? subCategoryHref(p.SubCategoryID) : catalogTabHref('sub-categories')
			};
		}
		if (p.Category) {
			return {
				kind: 'Category',
				name: p.Category.Name,
				icon: Layers,
				href: catalogTabHref('categories')
			};
		}
		return { kind: 'Everything', name: 'All products', icon: Tag, href: null as string | null };
	}

	let promotions = $state<Promotion[]>([]);
	let archived = $state<Promotion[]>([]);
	let loading = $state(false);
	let busyId = $state<number | null>(null);

	const ORDER: Status[] = ['live', 'scheduled', 'paused', 'ended'];
	const grouped = $derived(
		ORDER.map((s) => ({ status: s, items: promotions.filter((p) => statusOf(p) === s) })).filter(
			(g) => g.items.length > 0
		)
	);
	const counts = $derived(
		Object.fromEntries(ORDER.map((s) => [s, promotions.filter((p) => statusOf(p) === s).length])) as Record<Status, number>
	);

	async function loadAll() {
		loading = true;
		try {
			[promotions, archived] = await Promise.all([promotionsApi.list(), promotionsApi.listArchived()]);
		} catch {
			toast.error('Could not load promotions');
		} finally {
			loading = false;
		}
	}

	async function setActive(p: Promotion, isActive: boolean) {
		busyId = p.ID;
		try {
			// The update endpoint always writes priority, so send the current one.
			await promotionsApi.update(p.ID, { isActive, priority: p.Priority });
			toast.success(isActive ? `${p.Name} resumed` : `${p.Name} paused`);
			await loadAll();
		} catch (e: any) {
			toast.error('Could not update the campaign', { description: e?.response?.data?.error });
		} finally {
			busyId = null;
		}
	}

	async function archivePromo(p: Promotion) {
		busyId = p.ID;
		try {
			await promotionsApi.archive(p.ID);
			toast.success(`${p.Name} archived`, { description: 'It no longer applies at checkout. Restore it from the archive any time.' });
			await loadAll();
		} catch (e: any) {
			toast.error('Could not archive', { description: e?.response?.data?.error });
		} finally {
			busyId = null;
		}
	}

	let archivingEnded = $state(false);
	async function archiveAllEnded() {
		const ended = promotions.filter((p) => statusOf(p) === 'ended');
		if (!ended.length) return;
		archivingEnded = true;
		try {
			await Promise.all(ended.map((p) => promotionsApi.archive(p.ID)));
			toast.success(`${ended.length} ended ${ended.length === 1 ? 'campaign' : 'campaigns'} archived`);
			await loadAll();
		} catch {
			toast.error('Some campaigns could not be archived');
			await loadAll();
		} finally {
			archivingEnded = false;
		}
	}

	async function restorePromo(p: Promotion) {
		busyId = p.ID;
		try {
			await promotionsApi.restore(p.ID);
			toast.success(`${p.Name} restored`, { description: 'It is back in Promotions, paused. Resume it when you are ready.' });
			await loadAll();
		} catch (e: any) {
			toast.error('Could not restore', { description: e?.response?.data?.error });
		} finally {
			busyId = null;
		}
	}

	async function deleteForever(p: Promotion) {
		if (!confirm(`Delete “${p.Name}” permanently? This cannot be undone.`)) return;
		busyId = p.ID;
		try {
			await promotionsApi.delete(p.ID);
			toast.success(`${p.Name} deleted`);
			await loadAll();
		} catch (e: any) {
			toast.error('Could not delete', { description: e?.response?.data?.error });
		} finally {
			busyId = null;
		}
	}

	// ── Editor ──────────────────────────────────────────────────────────
	let isDialogOpen = $state(false);
	let editingId = $state<number | null>(null);
	let saving = $state(false);
	let categories = $state<Category[]>([]);
	let subCategories = $state<SubCategory[]>([]);
	let productPick = $state('');

	const defaultPromotion = () => ({
		name: '',
		description: '',
		discountType: 'PERCENTAGE' as 'PERCENTAGE' | 'FIXED_AMOUNT',
		discountValue: 0,
		startDate: todayDay(),
		endDate: localDay(new Date(Date.now() + 7 * 86_400_000).toISOString()),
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
			const payload: Record<string, unknown> = {
				name: data.name,
				description: data.description,
				discountType: data.discountType,
				discountValue: Number(data.discountValue),
				startDate: dayStart(data.startDate),
				endDate: dayEnd(data.endDate),
				priority: Number(data.priority) || 0,
				isActive: data.isActive
			};
			if (data.targetType === 'PRODUCT') {
				if (!data.productId) return toast.error('Choose the product this campaign discounts');
				payload.productId = Number(data.productId);
			} else if (data.targetType === 'SUBCATEGORY') {
				if (!data.subCategoryId) return toast.error('Choose a sub-category');
				payload.subCategoryId = Number(data.subCategoryId);
				payload.categoryId = Number(data.categoryId);
			} else {
				if (!data.categoryId) return toast.error('Choose a category');
				payload.categoryId = Number(data.categoryId);
			}
			saving = true;
			try {
				if (editingId) {
					await promotionsApi.update(editingId, payload);
					toast.success('Campaign updated');
				} else {
					await promotionsApi.create(payload as any);
					toast.success('Campaign created');
				}
				isDialogOpen = false;
				await loadAll();
			} catch (error: any) {
				toast.error(error?.response?.data?.error || 'Could not save the campaign');
			} finally {
				saving = false;
			}
		}
	});

	$effect(() => {
		$form.productId = productPick ? Number(productPick) : null;
	});

	const categoryOptions = $derived(categories.map((c) => ({ value: String(c.ID), label: c.Name })));
	const subCategoryOptions = $derived(subCategories.map((s) => ({ value: String(s.ID), label: s.Name })));

	async function loadSubCategories(catId: number | null) {
		subCategories = [];
		if (!catId) return;
		try {
			const subs = await subCategoriesApi.list(catId);
			subCategories = Array.isArray(subs) ? subs.filter(Boolean) : [];
		} catch {
			subCategories = [];
		}
	}

	function openCreate() {
		editingId = null;
		reset({ data: defaultPromotion() });
		subCategories = [];
		productPick = '';
		isDialogOpen = true;
	}

	// Deep link `/promotions?new=1&productId=<id>` (e.g. from an overstock or
	// expiry alert): open a new campaign already targeting that product.
	let handledPromoParam = '';
	$effect(() => {
		const q = $page.url.searchParams;
		const pid = q.get('productId') || '';
		if (q.get('new') === '1' && /^\d+$/.test(pid) && pid !== handledPromoParam) {
			handledPromoParam = pid;
			openCreate();
			$form.targetType = 'PRODUCT';
			productPick = pid;
			$form.productId = Number(pid);
		}
	});

	function openEdit(p: Promotion) {
		editingId = p.ID;
		void loadSubCategories(p.CategoryID ?? null);
		reset({
			data: {
				name: p.Name,
				description: p.Description || '',
				discountType: p.DiscountType,
				discountValue: p.DiscountValue,
				startDate: localDay(p.StartDate),
				endDate: localDay(p.EndDate),
				priority: p.Priority,
				isActive: p.IsActive,
				targetType: p.ProductID ? 'PRODUCT' : p.SubCategoryID ? 'SUBCATEGORY' : 'CATEGORY',
				productId: p.ProductID || null,
				categoryId: p.CategoryID || null,
				subCategoryId: p.SubCategoryID || null
			}
		});
		productPick = p.ProductID ? String(p.ProductID) : '';
		isDialogOpen = true;
	}

	const previewDiscount = $derived(
		$form.discountType === 'PERCENTAGE'
			? `${Number($form.discountValue) || 0}% off`
			: `${money(Number($form.discountValue) || 0)} off`
	);

	onMount(async () => {
		await loadAll();
		try {
			categories = await categoriesApi.list();
		} catch {
			categories = [];
		}
	});
</script>

{#snippet campaignCard(p: Promotion, archivedCard = false)}
	{@const s = statusOf(p)}
	{@const target = targetOf(p)}
	{@const TargetIcon = target.icon}
	<article class="camp status-{archivedCard ? 'archived' : s}">
		<div class="camp-top">
			<div class="min-w-0 flex-1">
				<div class="flex items-center gap-2">
					{#if archivedCard}
						<span class="status-pill pill-neutral"><Archive class="h-3 w-3" /> Archived</span>
					{:else}
						<span class="status-pill pill-{STATUS[s].tone}">
							{#if s === 'live'}<span class="pulse"></span>{/if}
							{STATUS[s].label}
						</span>
					{/if}
					{#if p.Priority > 0}<span class="text-[0.6875rem] text-muted-foreground">Priority {p.Priority}</span>{/if}
				</div>
				<h3 class="mt-2 truncate text-base font-semibold text-foreground">{p.Name}</h3>
				<p class="mt-0.5 line-clamp-1 text-xs text-muted-foreground">{p.Description || ' '}</p>
			</div>
			<div class="discount">
				<span class="kpi-num text-2xl">{p.DiscountType === 'PERCENTAGE' ? `${p.DiscountValue}%` : money(p.DiscountValue)}</span>
				<span class="text-[0.6875rem] font-medium uppercase tracking-wider">off</span>
			</div>
		</div>

		<div class="camp-meta">
			<span class="flex min-w-0 items-center gap-1.5">
				<TargetIcon class="h-3.5 w-3.5 shrink-0" />
				<span class="truncate">
					{target.kind}:
					{#if target.href}
						<a href={target.href} class="font-semibold text-foreground hover:text-primary hover:underline">
							{target.name}
						</a>
					{:else}
						<strong>{target.name}</strong>
					{/if}
				</span>
			</span>
			<span class="flex items-center gap-1.5 whitespace-nowrap"><CalendarRange class="h-3.5 w-3.5" />{fmtDay(p.StartDate)} – {fmtDay(p.EndDate)}</span>
		</div>

		{#if !archivedCard}
			<div class="timeline" aria-hidden="true"><span style="width:{(s === 'scheduled' ? 0 : progressOf(p)) * 100}%"></span></div>
		{/if}

		<div class="camp-foot">
			<span class="flex items-center gap-1.5 text-xs text-muted-foreground">
				<Clock class="h-3.5 w-3.5" />
				{archivedCard ? `Archived ${fmtDay(p.ArchivedAt)}` : timeNote(p, s)}
			</span>
			<div class="flex items-center gap-1">
				{#if busyId === p.ID}
					<Loader2 class="h-4 w-4 animate-spin text-muted-foreground" />
				{:else if archivedCard}
					<Button size="sm" variant="outline" class="h-8 gap-1.5 text-xs" onclick={() => restorePromo(p)}>
						<ArchiveRestore class="h-3.5 w-3.5" /> Restore
					</Button>
					<Button size="sm" variant="ghost" class="h-8 w-8 p-0 text-danger hover:bg-danger/10 hover:text-danger" aria-label="Delete {p.Name} permanently" onclick={() => deleteForever(p)}>
						<Trash2 class="h-4 w-4" />
					</Button>
				{:else}
					{#if s === 'live' || s === 'scheduled'}
						<Button size="sm" variant="ghost" class="h-8 gap-1.5 px-2 text-xs" onclick={() => setActive(p, false)}>
							<Pause class="h-3.5 w-3.5" /> Pause
						</Button>
					{:else if s === 'paused'}
						<Button size="sm" variant="ghost" class="h-8 gap-1.5 px-2 text-xs text-success" onclick={() => setActive(p, true)}>
							<Play class="h-3.5 w-3.5" /> Resume
						</Button>
					{/if}
					<Button size="sm" variant="ghost" class="h-8 w-8 p-0" aria-label="Edit {p.Name}" onclick={() => openEdit(p)}>
						<Pencil class="h-4 w-4" />
					</Button>
					<Button size="sm" variant="ghost" class="h-8 w-8 p-0" aria-label="Archive {p.Name}" title="Archive" onclick={() => archivePromo(p)}>
						<Archive class="h-4 w-4" />
					</Button>
				{/if}
			</div>
		</div>
	</article>
{/snippet}

<div class="mx-auto w-full max-w-7xl space-y-6 px-4 py-8 sm:px-6 lg:px-8 lg:py-10">
	<WorkspaceHeader
		workspace="Pricing & Offers"
		workspaceHref="/promotions"
		section={view === 'archive' ? 'Promotion Archive' : 'Promotions'}
		description={view === 'archive'
			? 'Retired campaigns. They never apply at checkout. Restore one to reuse it, or delete it for good.'
			: 'Discount campaigns for products and categories. They apply automatically at checkout while live.'}
		icon={view === 'archive' ? Archive : Megaphone}
	>
		{#snippet actions()}
			{#if view === 'campaigns'}
				<Button onclick={openCreate} class="btn-soothe h-10 gap-1.5">
					<Plus class="h-4 w-4" /> New campaign
				</Button>
			{/if}
		{/snippet}
	</WorkspaceHeader>

	{#if view === 'campaigns'}
		<section class="panel grid grid-cols-2 overflow-hidden lg:grid-cols-4" aria-label="Campaign summary">
			{#each ORDER as s (s)}
				<div class="stat">
					<p class="overline flex items-center gap-1.5">
						<span class="dot dot-{STATUS[s].tone}"></span>{STATUS[s].label}
					</p>
					<p class="kpi-num mt-1.5 text-2xl text-foreground">{counts[s]}</p>
					<p class="mt-0.5 text-xs text-muted-foreground">{STATUS[s].hint}</p>
				</div>
			{/each}
		</section>

		{#if loading && promotions.length === 0}
			<div class="grid gap-4 md:grid-cols-2 xl:grid-cols-3">{#each [0, 1, 2] as i (i)}<div class="skeleton h-52"></div>{/each}</div>
		{:else if promotions.length === 0}
			<section class="panel">
				<EmptyState icon={Megaphone} title="No campaigns yet" description="Create a discount for a product or category. It starts and stops on the dates you choose." actionLabel="New campaign" onAction={openCreate} />
			</section>
		{:else}
			{#each grouped as group (group.status)}
				<section aria-label={STATUS[group.status].label} class="space-y-3">
					<div class="flex items-center justify-between gap-3">
						<h2 class="flex items-center gap-2 text-sm font-semibold text-foreground">
							<span class="dot dot-{STATUS[group.status].tone}"></span>
							{STATUS[group.status].label}
							<span class="text-muted-foreground">· {group.items.length}</span>
						</h2>
						{#if group.status === 'ended'}
							<Button variant="outline" class="h-8 gap-1.5 text-xs" disabled={archivingEnded} onclick={archiveAllEnded}>
								{#if archivingEnded}<Loader2 class="h-3.5 w-3.5 animate-spin" />{:else}<Archive class="h-3.5 w-3.5" />{/if}
								Archive all ended
							</Button>
						{/if}
					</div>
					<div class="grid gap-4 md:grid-cols-2 xl:grid-cols-3">
						{#each group.items as p (p.ID)}{@render campaignCard(p)}{/each}
					</div>
				</section>
			{/each}
		{/if}
	{:else}
		{#if loading && archived.length === 0}
			<div class="grid gap-4 md:grid-cols-2 xl:grid-cols-3">{#each [0, 1, 2] as i (i)}<div class="skeleton h-44"></div>{/each}</div>
		{:else if archived.length === 0}
			<section class="panel">
				<EmptyState icon={Archive} title="The archive is empty" description="Archive a campaign from Promotions to retire it without losing its history." />
			</section>
		{:else}
			<p class="text-sm text-muted-foreground">{archived.length} archived {archived.length === 1 ? 'campaign' : 'campaigns'}. Restored campaigns come back paused.</p>
			<div class="grid gap-4 md:grid-cols-2 xl:grid-cols-3">
				{#each archived as p (p.ID)}{@render campaignCard(p, true)}{/each}
			</div>
		{/if}
	{/if}
</div>

<FormDrawer
	bind:open={isDialogOpen}
	size="lg"
	overline="Pricing & Offers · Campaign"
	title={editingId ? 'Edit campaign' : 'New campaign'}
	subtitle="If two campaigns cover the same product, the one with the higher priority wins."
	icon={Tag}
>
	<form method="POST" use:enhance id="promotion-form" class="space-y-5">
		<fieldset class="form-section space-y-4">
			<legend class="form-legend">What is it</legend>
			<div class="grid grid-cols-1 gap-4 sm:grid-cols-3">
				<div class="sm:col-span-2">
					<label for="promo-name" class="field-label">Campaign name <span class="text-danger" aria-hidden="true">*</span></label>
					<Input id="promo-name" required bind:value={$form.name} placeholder="e.g. Eid Grocery Sale" class="h-10" />
					{#if $errors.name}<p class="mt-1 text-xs font-semibold text-danger" role="alert">{$errors.name}</p>{/if}
				</div>
				<div>
					<label for="promo-priority" class="field-label">Priority</label>
					<Input id="promo-priority" type="number" min="0" bind:value={$form.priority} class="num-mono h-10" />
				</div>
			</div>
			<div>
				<label for="promo-desc" class="field-label">Note <span class="font-normal text-muted-foreground">(optional)</span></label>
				<Input id="promo-desc" bind:value={$form.description} placeholder="Shown to your team only" class="h-10" />
			</div>
		</fieldset>

		<fieldset class="form-section space-y-4">
			<legend class="form-legend">Discount</legend>
			<div class="seg" role="radiogroup" aria-label="Discount type">
				<button type="button" role="radio" aria-checked={$form.discountType === 'PERCENTAGE'} class="seg-btn" class:seg-on={$form.discountType === 'PERCENTAGE'} onclick={() => ($form.discountType = 'PERCENTAGE')}>
					<Percent class="h-4 w-4" /> Percentage
				</button>
				<button type="button" role="radio" aria-checked={$form.discountType === 'FIXED_AMOUNT'} class="seg-btn" class:seg-on={$form.discountType === 'FIXED_AMOUNT'} onclick={() => ($form.discountType = 'FIXED_AMOUNT')}>
					<span class="text-sm font-bold">{$settings.currency_symbol || '৳'}</span> Fixed amount
				</button>
			</div>
			<div class="grid grid-cols-1 items-end gap-4 sm:grid-cols-2">
				<div>
					<label for="promo-value" class="field-label">{$form.discountType === 'PERCENTAGE' ? 'Percent off' : 'Amount off each item'} <span class="text-danger" aria-hidden="true">*</span></label>
					<Input id="promo-value" type="number" min="0" step="0.01" bind:value={$form.discountValue} class="num-mono h-11 text-base font-semibold" />
				</div>
				<div class="preview-chip">
					<Radio class="h-4 w-4" /> Customers see <strong>{previewDiscount}</strong>
				</div>
			</div>
		</fieldset>

		<fieldset class="form-section space-y-4">
			<legend class="form-legend">When it runs</legend>
			<div class="grid grid-cols-1 gap-4 sm:grid-cols-2">
				<div>
					<label for="promo-start" class="field-label">Starts <span class="text-danger" aria-hidden="true">*</span></label>
					<DateInput id="promo-start" bind:value={$form.startDate} clearable={false} />
					{#if $errors.startDate}<p class="mt-1 text-xs font-semibold text-danger" role="alert">{$errors.startDate}</p>{/if}
				</div>
				<div>
					<label for="promo-end" class="field-label">Ends <span class="text-danger" aria-hidden="true">*</span></label>
					<DateInput
						id="promo-end"
						bind:value={$form.endDate}
						min={$form.startDate}
						clearable={false}
						presets={[{ label: '+1 week', days: 7 }, { label: '+2 weeks', days: 14 }, { label: '+1 month', days: 30 }]}
					/>
					{#if $errors.endDate}<p class="mt-1 text-xs font-semibold text-danger" role="alert">{$errors.endDate}</p>{/if}
				</div>
			</div>
			<p class="text-xs text-muted-foreground">Runs from the start of the first day to the end of the last day.</p>
		</fieldset>

		<fieldset class="form-section space-y-4">
			<legend class="form-legend">What it applies to</legend>
			<div class="seg seg-3" role="radiogroup" aria-label="Applies to">
				{#each [{ val: 'CATEGORY', label: 'A category' }, { val: 'SUBCATEGORY', label: 'A sub-category' }, { val: 'PRODUCT', label: 'One product' }] as option (option.val)}
					<button type="button" role="radio" aria-checked={$form.targetType === option.val} class="seg-btn" class:seg-on={$form.targetType === option.val} onclick={() => ($form.targetType = option.val as typeof $form.targetType)}>
						{option.label}
					</button>
				{/each}
			</div>
			{#if $form.targetType === 'CATEGORY' || $form.targetType === 'SUBCATEGORY'}
				<div>
					<span class="field-label">Category</span>
					<Select
						value={$form.categoryId ? String($form.categoryId) : ''}
						options={categoryOptions}
						onchange={(v: string) => {
							$form.categoryId = v ? Number(v) : null;
							$form.subCategoryId = null;
							void loadSubCategories($form.categoryId);
						}}
						placeholder="Choose a category…"
						style="h-10"
					/>
				</div>
			{/if}
			{#if $form.targetType === 'SUBCATEGORY'}
				<div>
					<span class="field-label">Sub-category</span>
					<Select
						value={$form.subCategoryId ? String($form.subCategoryId) : ''}
						options={subCategoryOptions}
						onchange={(v: string) => ($form.subCategoryId = v ? Number(v) : null)}
						disabled={!$form.categoryId || subCategories.length === 0}
						placeholder={$form.categoryId ? 'Choose a sub-category…' : 'Choose a category first'}
						style="h-10"
					/>
				</div>
			{/if}
			{#if $form.targetType === 'PRODUCT'}
				<div>
					<span class="field-label">Product</span>
					<ProductSelector bind:value={productPick} placeholder="Search by name or SKU…" className="h-10 w-full" />
				</div>
			{/if}
		</fieldset>

		<div class={cn('active-row', $form.isActive && 'active-row-on')}>
			<Switch bind:checked={$form.isActive} id="active-mode" />
			<label for="active-mode" class="flex cursor-pointer flex-col">
				<span class="text-sm font-semibold text-foreground">{$form.isActive ? 'Switched on' : 'Paused'}</span>
				<span class="text-xs text-muted-foreground">
					{$form.isActive ? 'Applies at checkout during its dates.' : 'Saved, but will not apply until you resume it.'}
				</span>
			</label>
		</div>
	</form>

	{#snippet footer()}
		<div class="flex items-center justify-between gap-3">
			<Button type="button" variant="ghost" onclick={() => (isDialogOpen = false)}>Cancel</Button>
			<Button type="submit" form="promotion-form" class="btn-soothe h-10 gap-2 px-6" disabled={saving}>
				{#if saving}<Loader2 class="h-4 w-4 animate-spin" />{/if}
				{editingId ? 'Save changes' : 'Create campaign'}
			</Button>
		</div>
	{/snippet}
</FormDrawer>

<style>
	.stat {
		padding: 1.125rem 1.25rem;
		border-right: 1px solid hsl(var(--border) / 0.6);
	}
	.stat:last-child {
		border-right: none;
	}
	@media (max-width: 1023px) {
		.stat:nth-child(2n) {
			border-right: none;
		}
		.stat:nth-child(-n + 2) {
			border-bottom: 1px solid hsl(var(--border) / 0.6);
		}
	}
	.dot {
		display: inline-block;
		width: 0.5rem;
		height: 0.5rem;
		border-radius: 999px;
	}
	.dot-success {
		background: hsl(var(--success));
	}
	.dot-info {
		background: hsl(var(--info));
	}
	.dot-neutral {
		background: hsl(var(--muted-foreground) / 0.6);
	}
	.dot-warning {
		background: hsl(var(--warning));
	}
	.camp {
		position: relative;
		display: flex;
		flex-direction: column;
		gap: 0.875rem;
		padding: 1.125rem 1.125rem 0.75rem 1.375rem;
		overflow: hidden;
		border-radius: var(--radius-lg);
		background: hsl(var(--card));
		box-shadow: var(--shadow-xs), inset 0 0 0 1px hsl(var(--border));
		transition: box-shadow 160ms ease-out;
	}
	.camp:hover {
		box-shadow: var(--shadow-sm), inset 0 0 0 1px hsl(var(--border));
	}
	.camp::before {
		content: '';
		position: absolute;
		inset: 0 auto 0 0;
		width: 4px;
		background: hsl(var(--muted-foreground) / 0.3);
	}
	.status-live::before {
		background: hsl(var(--success));
	}
	.status-scheduled::before {
		background: hsl(var(--info));
	}
	.status-ended::before {
		background: hsl(var(--warning));
	}
	.status-ended,
	.status-archived {
		background: hsl(var(--muted) / 0.25);
	}
	.camp-top {
		display: flex;
		align-items: flex-start;
		gap: 0.75rem;
	}
	.discount {
		display: flex;
		flex-direction: column;
		align-items: center;
		min-width: 4.75rem;
		padding: 0.5rem 0.625rem;
		border-radius: var(--radius-md);
		color: hsl(var(--primary));
		background: hsl(var(--primary) / 0.08);
	}
	.camp-meta {
		display: flex;
		flex-wrap: wrap;
		justify-content: space-between;
		gap: 0.375rem 1rem;
		font-size: 0.75rem;
		color: hsl(var(--muted-foreground));
	}
	.camp-meta strong {
		color: hsl(var(--foreground));
		font-weight: 600;
	}
	.timeline {
		height: 0.3rem;
		overflow: hidden;
		border-radius: 999px;
		background: hsl(var(--muted));
	}
	.timeline span {
		display: block;
		height: 100%;
		border-radius: inherit;
		background: linear-gradient(90deg, hsl(var(--primary)), hsl(var(--success)));
	}
	.camp-foot {
		display: flex;
		align-items: center;
		justify-content: space-between;
		gap: 0.5rem;
		padding-top: 0.5rem;
		border-top: 1px solid hsl(var(--border) / 0.6);
	}
	.status-pill {
		display: inline-flex;
		align-items: center;
		gap: 0.375rem;
		height: 1.375rem;
		padding: 0 0.5rem;
		border-radius: 999px;
		font-size: 0.6875rem;
		font-weight: 600;
	}
	.pill-success {
		color: hsl(var(--success));
		background: hsl(var(--success) / 0.12);
	}
	.pill-info {
		color: hsl(var(--info));
		background: hsl(var(--info) / 0.12);
	}
	.pill-warning {
		color: hsl(var(--warning));
		background: hsl(var(--warning) / 0.14);
	}
	.pill-neutral {
		color: hsl(var(--muted-foreground));
		background: hsl(var(--muted));
	}
	.pulse {
		width: 0.375rem;
		height: 0.375rem;
		border-radius: 999px;
		background: hsl(var(--success));
		box-shadow: 0 0 0 0 hsl(var(--success) / 0.6);
		animation: pulse-ring 1.8s ease-out infinite;
	}
	@keyframes pulse-ring {
		70% {
			box-shadow: 0 0 0 6px hsl(var(--success) / 0);
		}
		100% {
			box-shadow: 0 0 0 0 hsl(var(--success) / 0);
		}
	}
	.seg {
		display: grid;
		grid-template-columns: 1fr 1fr;
		gap: 0.25rem;
		padding: 0.25rem;
		border-radius: var(--radius-lg);
		background: hsl(var(--muted) / 0.7);
	}
	.seg-3 {
		grid-template-columns: repeat(3, 1fr);
	}
	.seg-btn {
		display: inline-flex;
		align-items: center;
		justify-content: center;
		gap: 0.5rem;
		height: 2.5rem;
		border-radius: var(--radius-md);
		font-size: 0.8125rem;
		font-weight: 600;
		color: hsl(var(--muted-foreground));
	}
	.seg-on {
		color: hsl(var(--primary));
		background: hsl(var(--card));
		box-shadow: var(--shadow-xs);
	}
	.preview-chip {
		display: flex;
		align-items: center;
		gap: 0.5rem;
		height: 2.75rem;
		padding: 0 0.875rem;
		border-radius: var(--radius-md);
		font-size: 0.875rem;
		color: hsl(var(--muted-foreground));
		background: hsl(var(--primary) / 0.05);
	}
	.preview-chip strong {
		color: hsl(var(--primary));
	}
	.active-row {
		display: flex;
		align-items: center;
		gap: 0.875rem;
		padding: 1rem;
		border-radius: var(--radius-lg);
		box-shadow: inset 0 0 0 1px hsl(var(--border));
		background: hsl(var(--muted) / 0.4);
	}
	.active-row-on {
		background: hsl(var(--success) / 0.07);
		box-shadow: inset 0 0 0 1px hsl(var(--success) / 0.3);
	}
	.skeleton {
		border-radius: var(--radius-lg);
		background: hsl(var(--muted));
		animation: shimmer 1.6s ease-in-out infinite;
	}
	@keyframes shimmer {
		50% {
			opacity: 0.5;
		}
	}
	@media (prefers-reduced-motion: reduce) {
		.pulse,
		.skeleton {
			animation: none;
		}
		.camp {
			transition: none;
		}
	}
</style>
