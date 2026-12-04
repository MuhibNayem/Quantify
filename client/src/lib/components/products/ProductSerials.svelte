<!-- Serial / IMEI numbers of a product: what's in stock, sold, under claim. -->
<script lang="ts">
	import { toast } from 'svelte-sonner';
	import { Hash, Loader2, Plus, ShieldCheck } from 'lucide-svelte';
	import { auth } from '$lib/stores/auth';
	import { warrantyApi, type ProductSerial } from '$lib/api/commerce';

	let { productId }: { productId: number } = $props();

	const canWrite = auth.hasPermission('inventory.write');
	let serials = $state<ProductSerial[]>([]);
	let status = $state('');
	let q = $state('');
	let loading = $state(true);
	let adding = $state(false);
	let draft = $state('');
	let saving = $state(false);

	async function load() {
		loading = true;
		try {
			serials = await warrantyApi.listSerials(productId, { status: status || undefined, q: q || undefined });
		} catch {
			serials = [];
		} finally {
			loading = false;
		}
	}
	$effect(() => {
		void productId;
		void status;
		load();
	});

	async function register(e: SubmitEvent) {
		e.preventDefault();
		const list = draft.split(/[\s,;]+/).map((s) => s.trim()).filter(Boolean);
		if (!list.length) return;
		saving = true;
		try {
			const r = await warrantyApi.registerSerials(productId, list);
			toast.success(`${r.added} serial(s) added to stock`, {
				description: r.skipped.length ? `Already known: ${r.skipped.join(', ')}` : undefined
			});
			draft = '';
			adding = false;
			load();
		} catch (err: any) {
			toast.error(err?.response?.data?.error || 'Could not add serials');
		} finally {
			saving = false;
		}
	}

	const TONE: Record<string, string> = {
		in_stock: 'bg-emerald-500/12 text-emerald-700 dark:text-emerald-300',
		sold: 'bg-sky-500/12 text-sky-700 dark:text-sky-300',
		returned: 'bg-violet-500/12 text-violet-700',
		under_claim: 'bg-amber-500/14 text-amber-700',
		replaced: 'bg-muted text-muted-foreground',
		scrapped: 'bg-destructive/12 text-destructive'
	};
</script>

<section class="panel overflow-hidden">
	<header class="flex flex-wrap items-center gap-2 border-b border-border/70 px-4 py-3">
		<Hash class="h-4 w-4 text-primary" />
		<h3 class="text-sm font-semibold">Serial / IMEI numbers</h3>
		<select bind:value={status} class="h-8 rounded-lg border border-input bg-background px-2 text-xs" aria-label="Filter serials">
			<option value="">All</option>
			<option value="in_stock">In stock</option>
			<option value="sold">Sold</option>
			<option value="under_claim">Under claim</option>
			<option value="replaced">Replaced</option>
		</select>
		<form onsubmit={(e) => { e.preventDefault(); load(); }}>
			<input bind:value={q} placeholder="Find serial" class="h-8 w-40 rounded-lg border border-input bg-background px-2 font-mono text-xs" />
		</form>
		{#if canWrite}
			<button type="button" class="ml-auto inline-flex h-8 items-center gap-1 rounded-lg border border-border px-2.5 text-xs font-medium hover:bg-muted" onclick={() => (adding = !adding)}>
				<Plus class="h-3.5 w-3.5" /> Add to stock
			</button>
		{/if}
	</header>
	{#if adding}
		<form class="flex flex-col gap-2 border-b border-border/70 bg-muted/30 p-4" onsubmit={register}>
			<textarea bind:value={draft} rows="3" placeholder="Scan or paste serials — one per line, or separated by commas" class="w-full rounded-lg border border-input bg-background p-2 font-mono text-xs"></textarea>
			<div class="flex justify-end">
				<button type="submit" class="inline-flex h-8 items-center gap-1 rounded-lg bg-primary px-3 text-xs font-medium text-primary-foreground" disabled={saving}>
					{#if saving}<Loader2 class="h-3.5 w-3.5 animate-spin" />{/if} Register
				</button>
			</div>
		</form>
	{/if}
	{#if loading}
		<div class="flex justify-center p-6"><Loader2 class="h-4 w-4 animate-spin text-muted-foreground" /></div>
	{:else if !serials.length}
		<p class="p-6 text-center text-sm text-muted-foreground">No serials recorded. They are captured at receiving or at the till.</p>
	{:else}
		<ul class="grid max-h-80 gap-1.5 overflow-y-auto p-3 sm:grid-cols-2 lg:grid-cols-3">
			{#each serials as s (s.ID)}
				<li class="flex items-center justify-between gap-2 rounded-lg border border-border/60 px-2.5 py-1.5">
					<span class="truncate font-mono text-xs">{s.SerialNumber}</span>
					<span class="flex items-center gap-1">
						{#if s.Status === 'sold'}
							<a href={`/warranty?q=${encodeURIComponent(s.SerialNumber)}`} class="text-muted-foreground hover:text-emerald-600" title="Warranty" aria-label="Warranty"><ShieldCheck class="h-3.5 w-3.5" /></a>
						{/if}
						<span class="rounded px-1.5 text-[10px] font-semibold {TONE[s.Status] ?? ''}">{s.Status.replace('_', ' ')}</span>
					</span>
				</li>
			{/each}
		</ul>
	{/if}
</section>
