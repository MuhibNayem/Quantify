<!-- Catalog scan station: scan or type any barcode/SKU. Known items show their
     stock and price; unknown barcodes can become a new product or be attached
     to an existing one. Works with handheld (USB/Bluetooth) scanners, the
     camera, or the keyboard. -->
<script lang="ts">
	import { tick } from 'svelte';
	import * as Dialog from '$lib/components/ui/dialog';
	import { Button } from '$lib/components/ui/button';
	import { Input } from '$lib/components/ui/input';
	import ProductSelector from '$lib/components/ui/product-selector.svelte';
	import CameraScanner from '$lib/components/ui/camera-scanner.svelte';
	import { barcodeApi, productsApi } from '$lib/api/resources';
	import { parseScan, type ParsedCode } from '$lib/scanner/codes';
	import { lookupBarcode, type GlobalProduct } from '$lib/catalog/lookup';
	import { scanFeedback, scanInput } from '$lib/scanner/wedge';
	import { formatCurrency } from '$lib/utils';
	import { settings } from '$lib/stores/settings';
	import type { Product, ProductUnit } from '$lib/types';
	import { toast } from 'svelte-sonner';
	import { productHref } from '$lib/products/links';
	import {
		ScanBarcode,
		Camera,
		PackagePlus,
		Link2,
		Pencil,
		CircleCheck,
		CircleAlert,
		Loader2,
		History,
		Boxes,
		LineChart,
		ExternalLink,
		X
	} from 'lucide-svelte';

	type ScanItem = {
		id: number;
		parsed: ParsedCode;
		status: 'looking' | 'found' | 'new' | 'error';
		product?: Product;
		unit?: ProductUnit | null;
		stock?: number | null;
		error?: string;
		/** What the global product databases say about an unknown barcode. */
		global?: GlobalProduct | null;
		globalLoading?: boolean;
		globalDisabled?: boolean;
		globalChecked?: boolean;
		at: Date;
	};

	let {
		open = $bindable(false),
		canWrite = false,
		oncreate,
		onedit
	}: {
		open?: boolean;
		canWrite?: boolean;
		/** Create a product with this barcode (the station closes while the form is open). */
		oncreate: (barcode: string) => void;
		onedit: (product: Product) => void;
	} = $props();

	let input = $state('');
	let inputEl = $state<HTMLInputElement | null>(null);
	let items = $state<ScanItem[]>([]);
	let cameraOpen = $state(false);
	let assigning = $state(false);
	let assignTarget = $state('');
	let seq = 0;

	const current = $derived(items[0]);
	// formatCurrency reads global config; depend on $settings so it re-renders on change.
	const money = $derived.by(() => {
		void $settings;
		return (n?: number) => formatCurrency(n ?? 0);
	});

	/** Called by the catalog page when a handheld scanner fires while the station is closed. */
	export function scan(raw: string) {
		void lookup(raw);
	}

	async function focusInput() {
		await tick();
		inputEl?.focus();
	}

	$effect(() => {
		if (open) void focusInput();
	});

	async function lookup(raw: string) {
		const parsed = parseScan(raw);
		if (!parsed.code) return;
		input = '';
		assigning = false;
		const id = ++seq;
		// Re-scanning the item on top just refreshes it.
		const fresh: ScanItem = { id, parsed, status: 'looking', at: new Date() };
		items = [fresh, ...items.filter((i) => i.parsed.code !== parsed.code)].slice(0, 25);
		const update = (patch: Partial<ScanItem>) => {
			items = items.map((i) => (i.id === id ? { ...i, ...patch } : i));
		};
		try {
			const res = await barcodeApi.resolve(parsed.code);
			scanFeedback(true);
			update({ status: 'found', product: res.product, unit: res.unit });
			try {
				const s = await productsApi.stock(res.product.ID);
				update({ stock: s.currentQuantity });
			} catch {
				update({ stock: null });
			}
		} catch (e: any) {
			if (e?.response?.status === 404) {
				scanFeedback(parsed.checksumOk !== false);
				update({ status: 'new', globalLoading: parsed.checksumOk !== false && /^\d{8,14}$/.test(parsed.code) });
				if (parsed.checksumOk !== false && /^\d{8,14}$/.test(parsed.code) && canWrite) {
					lookupBarcode(parsed.code)
						.then((r) =>
							update({
								global: r.product?.found ? r.product : null,
								globalDisabled: Boolean(r.disabled),
								globalChecked: true,
								globalLoading: false
							})
						)
						.catch(() => update({ global: null, globalChecked: true, globalLoading: false }));
				} else {
					update({ globalLoading: false });
				}
			} else {
				scanFeedback(false);
				update({ status: 'error', error: e?.response?.data?.error || 'Lookup failed' });
			}
		}
		void focusInput();
	}

	function submit(e: Event) {
		e.preventDefault();
		if (input.trim()) void lookup(input);
	}

	async function assign(product: Product) {
		const item = current;
		if (!item || item.status !== 'new') return;
		if (product.BarcodeUPC) {
			const ok = confirm(
				`${product.Name} already has barcode ${product.BarcodeUPC}. Replace it with ${item.parsed.code}?`
			);
			if (!ok) return;
		}
		try {
			await productsApi.update(product.ID, { BarcodeUPC: item.parsed.code });
			toast.success(`Barcode added to ${product.Name}`);
			assigning = false;
			assignTarget = '';
			await lookup(item.parsed.code);
		} catch (e: any) {
			toast.error('Could not assign the barcode', { description: e?.response?.data?.error });
		}
	}

	function create(code: string) {
		open = false;
		oncreate(code);
	}

	const statusLabel: Record<ScanItem['status'], string> = {
		looking: 'Looking up…',
		found: 'In catalog',
		new: 'Not in catalog',
		error: 'Lookup failed'
	};
</script>

<Dialog.Root bind:open>
	<Dialog.Content class="ss sm:max-w-2xl">
		<Dialog.Header>
			<Dialog.Title class="flex items-center gap-2">
				<ScanBarcode class="h-5 w-5 text-primary" /> Scan station
			</Dialog.Title>
			<Dialog.Description>
				Scan with a handheld scanner, use the camera, or type a barcode or SKU and press Enter.
			</Dialog.Description>
		</Dialog.Header>

		<form class="ss-input" onsubmit={submit}>
			<ScanBarcode class="h-5 w-5 shrink-0 text-muted-foreground" />
			<input
				bind:this={inputEl}
				bind:value={input}
				use:scanInput={(code) => lookup(code)}
				class="ss-field num-mono"
				placeholder="Ready to scan…"
				autocomplete="off"
				autocapitalize="none"
				spellcheck="false"
				aria-label="Barcode or SKU"
			/>
			<span class="ss-ready" aria-hidden="true"></span>
			<Button type="button" variant="outline" class="h-10 gap-1.5" onclick={() => (cameraOpen = true)}>
				<Camera class="h-4 w-4" /> Camera
			</Button>
		</form>

		<div class="ss-result" aria-live="polite">
			{#if !current}
				<div class="ss-empty">
					<span class="ss-empty-icon"><ScanBarcode class="h-7 w-7" /></span>
					<p class="text-sm font-medium">Waiting for a scan</p>
					<p class="text-xs text-muted-foreground">Known items open here; new barcodes can become products in one step.</p>
				</div>
			{:else if current.status === 'looking'}
				<div class="ss-empty"><Loader2 class="h-6 w-6 animate-spin text-primary" /><p class="num-mono text-sm">{current.parsed.code}</p></div>
			{:else if current.status === 'found' && current.product}
				{@const p = current.product}
				<div class="ss-card" data-tone="found">
					<div class="flex items-start gap-3">
						<span class="ss-badge"><CircleCheck class="h-5 w-5" /></span>
						<div class="min-w-0 flex-1">
							<p class="text-xs font-semibold tracking-wide text-success uppercase">In catalog{current.unit ? ` · ${current.unit.Unit?.Name ?? 'selling unit'} barcode` : ''}</p>
							<p class="mt-0.5 truncate text-lg font-semibold">{p.Name}</p>
							<p class="num-mono text-xs text-muted-foreground">SKU {p.SKU} · {current.parsed.code}</p>
						</div>
					</div>
					<dl class="ss-facts">
						<div><dt>Price</dt><dd class="num-mono">{money(current.unit?.Price || p.SellingPrice)}</dd></div>
						<div><dt>Cost</dt><dd class="num-mono">{money(current.unit?.PurchasePrice || p.PurchasePrice)}</dd></div>
						<div>
							<dt>On hand</dt>
							<dd class="num-mono" class:text-danger={current.stock === 0}>
								{#if current.stock === undefined}<Loader2 class="h-3.5 w-3.5 animate-spin" />{:else if current.stock === null}—{:else}{current.stock.toLocaleString()}{/if}
							</dd>
						</div>
						<div><dt>Status</dt><dd>{p.Status ?? 'Active'}</dd></div>
					</dl>
					<div class="flex flex-wrap gap-2">
						<Button class="h-9 gap-1.5" href={productHref(p)} onclick={() => (open = false)}>
							<ExternalLink class="h-4 w-4" /> Open product
						</Button>
						<Button variant="outline" class="h-9 gap-1.5" href={productHref(p, { tab: 'stock' })} onclick={() => (open = false)}>
							<Boxes class="h-4 w-4" /> Stock & batches
						</Button>
						<Button variant="outline" class="h-9 gap-1.5" href={productHref(p, { tab: 'performance' })} onclick={() => (open = false)}>
							<LineChart class="h-4 w-4" /> Performance
						</Button>
						{#if canWrite}
							<Button variant="outline" class="h-9 gap-1.5" onclick={() => { open = false; onedit(p); }}>
								<Pencil class="h-4 w-4" /> Edit
							</Button>
						{/if}
					</div>
				</div>
			{:else if current.status === 'new'}
				<div class="ss-card" data-tone="new">
					<div class="flex items-start gap-3">
						<span class="ss-badge"><PackagePlus class="h-5 w-5" /></span>
						<div class="min-w-0 flex-1">
							<p class="text-xs font-semibold tracking-wide text-primary uppercase">New barcode</p>
							<p class="num-mono mt-0.5 text-lg font-semibold">{current.parsed.code}</p>
							<p class="text-xs text-muted-foreground">
								{current.parsed.symbology}
								{#if current.parsed.checksumOk === true}· valid check digit{/if}
								{#if current.parsed.issuer}· {current.parsed.issuer}{/if}
								· not in your catalog yet
							</p>
						</div>
					</div>
					{#if current.globalLoading}
						<p class="flex items-center gap-2 text-xs text-muted-foreground"><Loader2 class="h-3.5 w-3.5 animate-spin" /> Looking it up in global product databases…</p>
					{:else if current.global}
						<div class="ss-global">
							{#if current.global.imageUrl}<img src={current.global.imageUrl} alt="" referrerpolicy="no-referrer" />{/if}
							<div class="min-w-0">
								<p class="text-sm font-semibold">{current.global.name}</p>
								<p class="text-xs text-muted-foreground">
									{[current.global.brand, current.global.size].filter(Boolean).join(' · ')}
									{#if current.global.globalCategory} · {current.global.globalCategory}{#if current.global.globalSubCategory} › {current.global.globalSubCategory}{/if}{/if}
								</p>
								<p class="text-[0.6875rem] text-muted-foreground">From {current.global.sources.map((x) => x.name).join(', ')}. Details fill in when you create it.</p>
							</div>
						</div>
					{:else if current.globalChecked}
						<div class="flex flex-wrap items-center justify-between gap-2 rounded-lg border border-border/70 bg-muted/40 px-3 py-2 text-xs text-muted-foreground">
							<span>
								{#if current.globalDisabled}
									Online barcode lookup is disabled in Settings.
								{:else}
									Not listed in Open Food / Beauty / Products Facts or UPCitemdb — enter details manually or look it up online.
								{/if}
							</span>
							<a
								href={`https://www.google.com/search?q=${encodeURIComponent(current.parsed.code)}`}
								target="_blank"
								rel="noopener noreferrer"
								class="inline-flex shrink-0 items-center gap-1 font-semibold text-primary hover:underline"
							>
								Look up online <ExternalLink class="h-3 w-3" />
							</a>
						</div>
					{/if}
					{#if current.parsed.checksumOk === false}
						<p class="ss-warn"><CircleAlert class="h-4 w-4 shrink-0" /> The check digit doesn't match. This is probably a misread; scan again before creating a product.</p>
					{/if}
					{#if canWrite}
						{#if !assigning}
							<div class="flex flex-wrap gap-2">
								<Button class="h-9 gap-1.5" onclick={() => create(current.parsed.code)}><PackagePlus class="h-4 w-4" /> Create product</Button>
								<Button variant="outline" class="h-9 gap-1.5" onclick={() => (assigning = true)}><Link2 class="h-4 w-4" /> Add to an existing product</Button>
							</div>
						{:else}
							<div class="space-y-2">
								<p class="text-sm">Which product does this barcode belong to?</p>
								<div class="flex items-center gap-2">
									<div class="min-w-0 flex-1">
										<ProductSelector bind:value={assignTarget} placeholder="Search by name or SKU…" onSelect={(p: Product) => assign(p)} />
									</div>
									<Button variant="ghost" size="icon" aria-label="Cancel" onclick={() => (assigning = false)}><X class="h-4 w-4" /></Button>
								</div>
							</div>
						{/if}
					{:else}
						<p class="text-sm text-muted-foreground">Ask someone with catalog access to add this product.</p>
					{/if}
				</div>
			{:else if current.status === 'error'}
				<div class="ss-card" data-tone="error">
					<p class="flex items-center gap-2 text-sm text-danger"><CircleAlert class="h-4 w-4" /> {current.error}</p>
					<Button variant="outline" class="h-9 w-fit" onclick={() => lookup(current.parsed.code)}>Try again</Button>
				</div>
			{/if}
		</div>

		{#if items.length > 1}
			<div>
				<p class="mb-1.5 flex items-center gap-1.5 text-xs font-semibold text-muted-foreground"><History class="h-3.5 w-3.5" /> This session</p>
				<ul class="ss-history">
					{#each items.slice(1) as it (it.id)}
						<li>
							<button type="button" onclick={() => lookup(it.parsed.code)}>
								<span class="ss-dot" data-status={it.status}></span>
								<span class="num-mono">{it.parsed.code}</span>
								<span class="min-w-0 flex-1 truncate text-muted-foreground">{it.product?.Name ?? statusLabel[it.status]}</span>
								<span class="text-muted-foreground">{it.at.toLocaleTimeString(undefined, { hour: 'numeric', minute: '2-digit' })}</span>
							</button>
						</li>
					{/each}
				</ul>
			</div>
		{/if}
	</Dialog.Content>
</Dialog.Root>

<CameraScanner bind:open={cameraOpen} title="Scan a product" onscan={(code) => lookup(code)} />

<style>
	.ss-input {
		display: flex;
		align-items: center;
		gap: 0.75rem;
		padding: 0.375rem 0.375rem 0.375rem 1rem;
		border-radius: var(--radius-lg);
		background: hsl(var(--card));
		box-shadow:
			inset 0 0 0 1.5px hsl(var(--primary) / 0.35),
			0 0 0 4px hsl(var(--primary) / 0.08);
	}
	.ss-field {
		min-width: 0;
		flex: 1;
		height: 2.75rem;
		background: transparent;
		font-size: 1.0625rem;
		outline: none;
	}
	.ss-ready {
		width: 0.5rem;
		height: 0.5rem;
		flex: none;
		border-radius: 999px;
		background: hsl(var(--success));
		animation: ss-blink 1.6s ease-in-out infinite;
	}
	.ss-input:not(:focus-within) .ss-ready {
		background: hsl(var(--muted-foreground) / 0.5);
		animation: none;
	}
	@keyframes ss-blink {
		50% {
			opacity: 0.35;
		}
	}
	.ss-result {
		min-height: 11rem;
	}
	.ss-empty {
		display: flex;
		flex-direction: column;
		align-items: center;
		justify-content: center;
		gap: 0.375rem;
		min-height: 11rem;
		border-radius: var(--radius-lg);
		text-align: center;
		background: hsl(var(--muted) / 0.35);
		border: 1px dashed hsl(var(--border));
	}
	.ss-empty-icon {
		display: grid;
		place-items: center;
		width: 3.25rem;
		height: 3.25rem;
		margin-bottom: 0.25rem;
		border-radius: 999px;
		color: hsl(var(--primary));
		background: hsl(var(--primary) / 0.1);
	}
	.ss-card {
		display: flex;
		flex-direction: column;
		gap: 1rem;
		padding: 1.125rem 1.25rem;
		border-radius: var(--radius-lg);
		background: hsl(var(--card));
		box-shadow: inset 0 0 0 1px hsl(var(--border));
		animation: ss-in 180ms ease-out;
	}
	.ss-card[data-tone='found'] {
		box-shadow: inset 0 0 0 1.5px hsl(var(--success) / 0.45);
		background: linear-gradient(180deg, hsl(var(--success) / 0.06), hsl(var(--card)) 60%);
	}
	.ss-card[data-tone='new'] {
		box-shadow: inset 0 0 0 1.5px hsl(var(--primary) / 0.45);
		background: linear-gradient(180deg, hsl(var(--primary) / 0.06), hsl(var(--card)) 60%);
	}
	@keyframes ss-in {
		from {
			opacity: 0;
			transform: translateY(4px);
		}
	}
	.ss-badge {
		display: grid;
		place-items: center;
		width: 2.5rem;
		height: 2.5rem;
		flex: none;
		border-radius: var(--radius-md);
		color: hsl(var(--primary));
		background: hsl(var(--primary) / 0.12);
	}
	[data-tone='found'] .ss-badge {
		color: hsl(var(--success));
		background: hsl(var(--success) / 0.14);
	}
	.ss-facts {
		display: grid;
		grid-template-columns: repeat(4, minmax(0, 1fr));
		gap: 0.5rem;
	}
	.ss-facts > div {
		padding: 0.5rem 0.75rem;
		border-radius: var(--radius-md);
		background: hsl(var(--muted) / 0.5);
	}
	.ss-facts dt {
		font-size: 0.6875rem;
		color: hsl(var(--muted-foreground));
	}
	.ss-facts dd {
		display: flex;
		align-items: center;
		min-height: 1.5rem;
		font-size: 0.9375rem;
		font-weight: 600;
	}
	.ss-warn {
		display: flex;
		gap: 0.5rem;
		padding: 0.625rem 0.75rem;
		border-radius: var(--radius-md);
		font-size: 0.8125rem;
		color: hsl(var(--warning));
		background: hsl(var(--warning) / 0.1);
	}
	.ss-global {
		display: flex;
		align-items: center;
		gap: 0.75rem;
		padding: 0.625rem 0.75rem;
		border-radius: var(--radius-md);
		background: hsl(var(--muted) / 0.5);
	}
	.ss-global img {
		width: 3rem;
		height: 3rem;
		flex: none;
		border-radius: var(--radius-sm);
		object-fit: contain;
		background: white;
	}
	.ss-history {
		max-height: 10rem;
		overflow-y: auto;
		border-radius: var(--radius-md);
		box-shadow: inset 0 0 0 1px hsl(var(--border));
	}
	.ss-history li + li {
		border-top: 1px solid hsl(var(--border) / 0.6);
	}
	.ss-history button {
		display: flex;
		align-items: center;
		gap: 0.625rem;
		width: 100%;
		padding: 0.5rem 0.75rem;
		font-size: 0.8125rem;
		text-align: left;
	}
	.ss-history button:hover {
		background: hsl(var(--muted) / 0.5);
	}
	.ss-dot {
		width: 0.5rem;
		height: 0.5rem;
		flex: none;
		border-radius: 999px;
		background: hsl(var(--muted-foreground));
	}
	.ss-dot[data-status='found'] {
		background: hsl(var(--success));
	}
	.ss-dot[data-status='new'] {
		background: hsl(var(--primary));
	}
	.ss-dot[data-status='error'] {
		background: hsl(var(--destructive));
	}
	@media (max-width: 640px) {
		.ss-facts {
			grid-template-columns: repeat(2, minmax(0, 1fr));
		}
	}
	@media (prefers-reduced-motion: reduce) {
		.ss-ready,
		.ss-card {
			animation: none;
		}
	}
</style>
