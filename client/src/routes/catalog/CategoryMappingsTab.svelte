<!-- Catalog → Barcode categories: global categories seen when scanning new
     products, and which of your categories / sub-categories each maps to.
     Once mapped, scans in that global category fill both in automatically. -->
<script lang="ts">
	import { onMount } from 'svelte';
	import { toast } from 'svelte-sonner';
	import { Select } from '$lib/components/ui/select';
	import { Button } from '$lib/components/ui/button';
	import { categoriesApi, subCategoriesApi } from '$lib/api/resources';
	import { categoryMappingsApi, type CategoryMapping } from '$lib/catalog/lookup';
	import { auth } from '$lib/stores/auth';
	import type { Category, SubCategory } from '$lib/types';
	import { Globe, FolderPlus, Save, Trash2, Loader2, CircleCheck, ScanBarcode } from 'lucide-svelte';

	let { refreshToken = 0 }: { refreshToken?: number } = $props();

	const canWrite = auth.hasPermission('categories.write');
	let loading = $state(true);
	let rows = $state<CategoryMapping[]>([]);
	let categories = $state<Category[]>([]);
	let subsByCat = $state<Record<number, SubCategory[]>>({});
	let filter = $state<'unmapped' | 'mapped' | 'all'>('unmapped');
	// Draft choices per mapping id.
	let draft = $state<Record<number, { cat: string; sub: string }>>({});
	let busy = $state<number | null>(null);

	async function loadSubs(catId: number) {
		if (!catId || subsByCat[catId]) return;
		try {
			const list = await subCategoriesApi.list(catId);
			subsByCat = { ...subsByCat, [catId]: Array.isArray(list) ? list : [] };
		} catch {
			subsByCat = { ...subsByCat, [catId]: [] };
		}
	}

	async function load() {
		loading = true;
		try {
			const [m, c] = await Promise.all([categoryMappingsApi.list('all'), categoriesApi.list()]);
			rows = m;
			categories = Array.isArray(c) ? c : [];
			const d: Record<number, { cat: string; sub: string }> = {};
			for (const r of m) {
				d[r.ID] = { cat: r.CategoryID ? String(r.CategoryID) : '', sub: r.SubCategoryID ? String(r.SubCategoryID) : '' };
				if (r.CategoryID) void loadSubs(r.CategoryID);
			}
			draft = d;
		} catch {
			toast.error('Could not load barcode categories');
		} finally {
			loading = false;
		}
	}
	onMount(load);
	$effect(() => {
		if (refreshToken > 0) void load();
	});

	const counts = $derived({
		unmapped: rows.filter((r) => !r.CategoryID).length,
		mapped: rows.filter((r) => r.CategoryID).length,
		all: rows.length
	});
	const visible = $derived(rows.filter((r) => (filter === 'all' ? true : filter === 'mapped' ? !!r.CategoryID : !r.CategoryID)));
	const catOptions = $derived([{ value: '', label: 'Not mapped' }, ...categories.map((c) => ({ value: String(c.ID), label: c.Name }))]);
	const subOptions = (catId: string) => [
		{ value: '', label: 'No sub-category' },
		...((subsByCat[Number(catId)] ?? []).map((s) => ({ value: String(s.ID), label: s.Name })))
	];
	const changed = (r: CategoryMapping) =>
		(draft[r.ID]?.cat ?? '') !== (r.CategoryID ? String(r.CategoryID) : '') ||
		(draft[r.ID]?.sub ?? '') !== (r.SubCategoryID ? String(r.SubCategoryID) : '');

	function replace(saved: CategoryMapping) {
		rows = rows.map((r) => (r.ID === saved.ID ? saved : r));
		draft[saved.ID] = { cat: saved.CategoryID ? String(saved.CategoryID) : '', sub: saved.SubCategoryID ? String(saved.SubCategoryID) : '' };
	}

	async function save(r: CategoryMapping) {
		busy = r.ID;
		try {
			const d = draft[r.ID];
			const saved = await categoryMappingsApi.save(r.ID, { categoryId: d.cat ? Number(d.cat) : null, subCategoryId: d.sub ? Number(d.sub) : null });
			replace(saved);
			toast.success(saved.CategoryID ? 'Mapping saved' : 'Mapping cleared');
		} catch (e: any) {
			toast.error('Could not save', { description: e?.response?.data?.error });
		} finally {
			busy = null;
		}
	}

	/** Create (or reuse) a category and sub-category named like the global ones, and map to them. */
	async function createAndMap(r: CategoryMapping) {
		busy = r.ID;
		try {
			const d = draft[r.ID];
			const body = d?.cat
				? { categoryId: Number(d.cat), subCategoryName: r.GlobalSub || undefined }
				: { categoryName: r.GlobalCategory, subCategoryName: r.GlobalSub || undefined };
			const saved = await categoryMappingsApi.save(r.ID, body);
			categories = await categoriesApi.list();
			if (saved.CategoryID) {
				// Reload that category's sub-categories (one may have just been created).
				const { [saved.CategoryID]: _stale, ...rest } = subsByCat;
				subsByCat = rest;
				await loadSubs(saved.CategoryID);
			}
			replace(saved);
			toast.success(`Mapped to ${saved.Category?.Name ?? ''}${saved.SubCategory ? ` › ${saved.SubCategory.Name}` : ''}`);
		} catch (e: any) {
			toast.error('Could not create the category', { description: e?.response?.data?.error });
		} finally {
			busy = null;
		}
	}

	async function forget(r: CategoryMapping) {
		if (!confirm(`Forget “${r.GlobalCategory}${r.GlobalSub ? ` › ${r.GlobalSub}` : ''}”? It will reappear the next time a product from it is scanned.`)) return;
		busy = r.ID;
		try {
			await categoryMappingsApi.remove(r.ID);
			rows = rows.filter((x) => x.ID !== r.ID);
		} catch {
			toast.error('Could not remove it');
		} finally {
			busy = null;
		}
	}
</script>

<div class="space-y-4">
	<div class="panel flex flex-col gap-3 p-5 sm:flex-row sm:items-center sm:justify-between">
		<div class="flex min-w-0 items-start gap-3">
			<span class="grid h-10 w-10 shrink-0 place-items-center rounded-md bg-primary/10 text-primary"><Globe class="h-5 w-5" /></span>
			<div class="min-w-0">
				<h2 class="section-title">Barcode categories</h2>
				<p class="text-sm text-muted-foreground">
					When you scan a new product, its category from global product databases is listed here. Map it to your
					own category and sub-category once, and every future scan in it fills them in automatically.
				</p>
			</div>
		</div>
		<div class="flex shrink-0 gap-1 rounded-lg bg-muted/60 p-1" role="tablist" aria-label="Filter">
			{#each [['unmapped', 'To map'], ['mapped', 'Mapped'], ['all', 'All']] as [key, label] (key)}
				<button
					type="button"
					role="tab"
					aria-selected={filter === key}
					class="rounded-md px-3 py-1.5 text-xs font-medium {filter === key ? 'bg-card text-foreground shadow-sm' : 'text-muted-foreground hover:text-foreground'}"
					onclick={() => (filter = key as typeof filter)}
				>
					{label} <span class="num-mono text-muted-foreground">{counts[key as keyof typeof counts]}</span>
				</button>
			{/each}
		</div>
	</div>

	<div class="panel overflow-hidden">
		{#if loading}
			<div class="flex items-center justify-center gap-2 py-16 text-sm text-muted-foreground"><Loader2 class="h-4 w-4 animate-spin" /> Loading…</div>
		{:else if !visible.length}
			<div class="flex flex-col items-center gap-2 px-6 py-16 text-center">
				{#if filter === 'unmapped' && rows.length}
					<CircleCheck class="h-7 w-7 text-success" />
					<p class="text-sm font-medium">Everything is mapped</p>
					<p class="text-xs text-muted-foreground">New global categories appear here as you scan new products.</p>
				{:else}
					<ScanBarcode class="h-7 w-7 text-muted-foreground" />
					<p class="text-sm font-medium">No barcode categories yet</p>
					<p class="text-xs text-muted-foreground">Scan a product that isn't in your catalog (Products → Scan) and its global category shows up here.</p>
				{/if}
			</div>
		{:else}
			<div class="overflow-x-auto">
				<table class="w-full text-sm">
					<thead>
						<tr class="bg-muted/40 text-left text-[0.6875rem] font-semibold tracking-wide text-muted-foreground uppercase">
							<th class="px-5 py-2.5">Global category</th>
							<th class="px-3 py-2.5">Your category</th>
							<th class="px-3 py-2.5">Your sub-category</th>
							<th class="px-5 py-2.5 text-right">Actions</th>
						</tr>
					</thead>
					<tbody>
						{#each visible as r (r.ID)}
							<tr class="border-t border-border/60 align-top">
								<td class="max-w-[22rem] px-5 py-3">
									<p class="font-medium">{r.GlobalCategory}{#if r.GlobalSub}<span class="text-muted-foreground"> › </span>{r.GlobalSub}{/if}</p>
									{#if r.GlobalPath}<p class="truncate text-xs text-muted-foreground" title={r.GlobalPath}>{r.GlobalPath}</p>{/if}
									<p class="mt-0.5 text-xs text-muted-foreground">
										Seen {r.SeenCount}× {#if r.ExampleProduct}· e.g. {r.ExampleProduct}{/if}
									</p>
								</td>
								<td class="w-56 px-3 py-3">
									{#if draft[r.ID]}
										<Select
											options={catOptions}
											bind:value={draft[r.ID].cat}
											disabled={!canWrite}
											onchange={(v) => {
												draft[r.ID].sub = '';
												if (v) void loadSubs(Number(v));
											}}
										/>
									{/if}
								</td>
								<td class="w-56 px-3 py-3">
									{#if draft[r.ID]}
										<Select options={subOptions(draft[r.ID].cat)} bind:value={draft[r.ID].sub} disabled={!canWrite || !draft[r.ID].cat} />
									{/if}
								</td>
								<td class="px-5 py-3">
									{#if canWrite}
										<div class="flex flex-wrap justify-end gap-1.5">
											{#if changed(r)}
												<Button size="sm" class="h-8 gap-1.5 px-3 text-xs" disabled={busy === r.ID} onclick={() => save(r)}>
													{#if busy === r.ID}<Loader2 class="h-3.5 w-3.5 animate-spin" />{:else}<Save class="h-3.5 w-3.5" />{/if} Save
												</Button>
											{:else if !r.CategoryID || (r.GlobalSub && !r.SubCategoryID)}
												<Button
													size="sm"
													variant="outline"
													class="h-8 gap-1.5 px-3 text-xs"
													disabled={busy === r.ID}
													title={draft[r.ID]?.cat ? `Create sub-category “${r.GlobalSub}” and map` : `Create “${r.GlobalCategory}${r.GlobalSub ? ` › ${r.GlobalSub}` : ''}” and map`}
													onclick={() => createAndMap(r)}
												>
													{#if busy === r.ID}<Loader2 class="h-3.5 w-3.5 animate-spin" />{:else}<FolderPlus class="h-3.5 w-3.5" />{/if}
													{draft[r.ID]?.cat ? 'Create sub-category' : 'Create & map'}
												</Button>
											{:else}
												<span class="inline-flex h-8 items-center gap-1 text-xs text-success"><CircleCheck class="h-3.5 w-3.5" /> Mapped</span>
											{/if}
											<Button size="sm" variant="ghost" class="h-8 w-8 p-0 text-muted-foreground hover:text-danger" aria-label="Forget this mapping" disabled={busy === r.ID} onclick={() => forget(r)}>
												<Trash2 class="h-3.5 w-3.5" />
											</Button>
										</div>
									{/if}
								</td>
							</tr>
						{/each}
					</tbody>
				</table>
			</div>
		{/if}
	</div>
</div>
