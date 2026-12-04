<script lang="ts">
	import { onDestroy } from 'svelte';
	import { barcodeApi, unitsApi } from '$lib/api/resources';
	import type { Product, ProductUnit } from '$lib/types';
	import { Button } from '$lib/components/ui/button';
	import { Input } from '$lib/components/ui/input';
	import { Label } from '$lib/components/ui/label';
	import ProductSelector from '$lib/components/ui/product-selector.svelte';
	import { Select } from '$lib/components/ui/select';
	import { toast } from 'svelte-sonner';
	import {
		Barcode,
		Camera,
		Download,
		ExternalLink,
		Loader2,
		Printer,
		QrCode,
		Search
	} from 'lucide-svelte';

	type Props = {
		initialSku?: string;
		onOpenScanner: () => void;
		scannedCode?: string;
	};

	let { initialSku = '', onOpenScanner, scannedCode = '' }: Props = $props();

	let selectedProductId = $state('');
	let codeInput = $state(initialSku);
	let result = $state<Product | null>(null);
	let productUnits = $state<ProductUnit[]>([]);
	let selectedUnitId = $state('');
	let format = $state<'code128' | 'qr'>('code128');
	let imageUrl = $state<string | null>(null);
	let busy = $state(false);

	const unitOptions = $derived([
		{ value: '', label: 'Base unit (default)' },
		...productUnits.map((u) => ({
			value: String(u.UnitID),
			label: `${u.Unit?.Name || u.Unit?.Symbol || `Unit #${u.UnitID}`} (×${u.Factor})`
		}))
	]);

	const errMsg = (error: unknown, fallback: string) =>
		(error as { response?: { data?: { error?: string } } })?.response?.data?.error || fallback;

	async function loadUnits(productId: number) {
		try {
			productUnits = await unitsApi.productUnits(productId);
		} catch {
			productUnits = [];
		}
	}

	async function handleSelectProduct(prod: Product) {
		result = prod;
		selectedProductId = String(prod.ID);
		codeInput = prod.SKU;
		selectedUnitId = '';
		if (imageUrl) {
			URL.revokeObjectURL(imageUrl);
			imageUrl = null;
		}
		await loadUnits(prod.ID);
	}

	export async function lookupCode(override?: string) {
		const query = (override ?? codeInput).trim();
		if (!query) {
			toast.warning('Enter a barcode or SKU first');
			return;
		}
		codeInput = query;
		busy = true;
		try {
			const resolved = await barcodeApi.resolve(query);
			result = resolved.product;
			selectedProductId = String(resolved.product.ID);
			await loadUnits(resolved.product.ID);
			selectedUnitId = resolved.unit ? String(resolved.unit.UnitID) : '';
			toast.success(`Resolved ${resolved.product.Name}`);
		} catch (error) {
			result = null;
			productUnits = [];
			toast.error('Lookup failed', { description: errMsg(error, 'No matching product found') });
		} finally {
			busy = false;
		}
	}

	async function generate(fmt: 'code128' | 'qr') {
		const sku = result?.SKU || codeInput.trim();
		if (!sku) {
			toast.warning('Pick a product or enter a SKU first');
			return;
		}
		format = fmt;
		busy = true;
		try {
			const blob = await barcodeApi.generate({
				sku,
				format: fmt,
				...(fmt === 'qr' && selectedUnitId ? { unitId: Number(selectedUnitId) } : {})
			});
			if (imageUrl) URL.revokeObjectURL(imageUrl);
			imageUrl = URL.createObjectURL(blob);
		} catch (error) {
			toast.error('Failed to generate label', {
				description: errMsg(error, 'Unable to generate barcode')
			});
		} finally {
			busy = false;
		}
	}

	function printLabel() {
		if (!imageUrl) return;
		const w = window.open('', '_blank', 'width=480,height=360');
		if (!w) return;
		w.document.body.style.cssText = 'margin:0;display:grid;place-items:center;height:100vh';
		const img = w.document.createElement('img');
		img.onload = () => {
			w.print();
			w.close();
		};
		img.src = imageUrl;
		w.document.body.appendChild(img);
	}

	let lastInitialSku = '';
	$effect(() => {
		if (initialSku && initialSku !== lastInitialSku) {
			lastInitialSku = initialSku;
			void lookupCode(initialSku);
		}
	});

	let lastScan = '';
	$effect(() => {
		if (scannedCode && scannedCode !== lastScan) {
			lastScan = scannedCode;
			void lookupCode(scannedCode);
		}
	});

	onDestroy(() => {
		if (imageUrl) URL.revokeObjectURL(imageUrl);
	});
</script>

<div class="grid items-start gap-6 lg:grid-cols-[minmax(0,7fr)_minmax(0,5fr)]">
	<!-- Lookup & Configuration -->
	<section class="panel space-y-5 p-6" data-animate="fade-up">
		<fieldset class="form-section space-y-4">
			<legend class="form-legend">1. Identify Product or Barcode</legend>

			<div>
				<Label class="field-label">Search Catalog Product</Label>
				<ProductSelector
					bind:value={selectedProductId}
					placeholder="Search by product name or SKU…"
					className="h-11 w-full"
					onSelect={(p) => void handleSelectProduct(p)}
				/>
			</div>

			<div>
				<Label for="label-studio-code" class="field-label">Or Lookup / Scan Barcode or SKU</Label>
				<div class="flex gap-2">
					<Input
						id="label-studio-code"
						bind:value={codeInput}
						placeholder="Scan UPC, selling-unit barcode, or SKU…"
						class="num-mono h-11 flex-1"
						onkeydown={(e) => e.key === 'Enter' && void lookupCode()}
					/>
					<Button
						type="button"
						variant="outline"
						class="h-11 w-11 shrink-0 p-0"
						aria-label="Scan barcode with camera"
						onclick={onOpenScanner}
					>
						<Camera class="h-4 w-4" />
					</Button>
					<Button
						type="button"
						variant="outline"
						class="h-11 gap-1.5"
						disabled={busy}
						onclick={() => void lookupCode()}
					>
						<Search class="h-4 w-4" />
						Resolve
					</Button>
				</div>
			</div>
		</fieldset>

		{#if result}
			<div
				class="flex items-center justify-between gap-3 rounded-xl border border-border/70 bg-muted/30 px-4 py-3"
			>
				<div class="min-w-0">
					<p class="truncate font-semibold text-foreground">{result.Name}</p>
					<p class="num-mono mt-0.5 text-xs text-muted-foreground">
						SKU {result.SKU}{result.BarcodeUPC ? ` · UPC ${result.BarcodeUPC}` : ''}
					</p>
				</div>
				<a
					href="/products/{encodeURIComponent(result.SKU)}"
					class="inline-flex h-8 shrink-0 items-center gap-1 rounded-md border border-border bg-card px-2.5 text-xs font-medium text-foreground hover:bg-muted"
				>
					Product
					<ExternalLink class="h-3 w-3" />
				</a>
			</div>
		{/if}

		<fieldset class="form-section space-y-4">
			<legend class="form-legend">2. Label Format & Selling Unit</legend>

			{#if productUnits.length > 0}
				<div>
					<Label class="field-label">Selling Unit (for Unit-Specific QR)</Label>
					<Select
						bind:value={selectedUnitId}
						options={unitOptions}
						placeholder="Base unit (default)"
						style="h-10"
					/>
					<p class="field-hint mt-1">
						QR codes with a selling unit (e.g., Coil or Box) auto-select that unit when scanned at
						POS.
					</p>
				</div>
			{/if}

			<div class="flex flex-wrap gap-2.5">
				<Button
					type="button"
					class="btn-soothe h-11 gap-2 px-5"
					disabled={busy || (!result && !codeInput.trim())}
					onclick={() => void generate('code128')}
				>
					{#if busy && format === 'code128'}
						<Loader2 class="h-4 w-4 animate-spin" />
					{:else}
						<Barcode class="h-4 w-4" />
					{/if}
					Generate Code 128
				</Button>
				<Button
					type="button"
					variant="outline"
					class="h-11 gap-2 px-5"
					disabled={busy || (!result && !codeInput.trim())}
					onclick={() => void generate('qr')}
				>
					{#if busy && format === 'qr'}
						<Loader2 class="h-4 w-4 animate-spin" />
					{:else}
						<QrCode class="h-4 w-4" />
					{/if}
					Generate QR Label
				</Button>
			</div>
		</fieldset>
	</section>

	<!-- Print Preview Card -->
	<section class="panel overflow-hidden" data-animate="fade-up">
		<div class="panel-header">
			<div>
				<p class="overline">Print Preview</p>
				<h2 class="section-title">Label Output</h2>
			</div>
		</div>
		<div class="p-6">
			{#if imageUrl}
				<div class="flex flex-col items-center gap-5">
					<div
						class="flex w-full items-center justify-center rounded-xl border border-border bg-white p-6 shadow-xs"
					>
						<img src={imageUrl} alt="Generated barcode label preview" class="max-h-52" />
					</div>
					<div class="flex w-full flex-wrap items-center justify-center gap-2.5">
						<a
							href={imageUrl}
							download="{result?.SKU || codeInput.trim() || 'label'}-{format}.png"
							class="inline-flex h-10 items-center gap-2 rounded-lg border border-border bg-card px-4 text-sm font-medium text-foreground transition-colors hover:bg-muted"
						>
							<Download class="h-4 w-4" />
							Download PNG
						</a>
						<Button type="button" class="btn-soothe h-10 gap-2 px-5" onclick={printLabel}>
							<Printer class="h-4 w-4" />
							Print Label
						</Button>
					</div>
				</div>
			{:else}
				<div class="flex flex-col items-center gap-2 py-12 text-center text-muted-foreground">
					<Barcode class="h-7 w-7 opacity-60" />
					<p class="text-sm font-medium text-foreground">No label generated yet</p>
					<p class="max-w-xs text-xs">
						Select a product or enter a SKU on the left, then choose Code 128 or QR to preview and
						print.
					</p>
				</div>
			{/if}
		</div>
	</section>
</div>
