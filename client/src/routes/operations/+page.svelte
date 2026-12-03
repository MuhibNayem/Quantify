<script lang="ts">
	import { onMount } from 'svelte';
	import api from '$lib/api';
	import { productsApi, inventoryApi, barcodeApi, locationsApi } from '$lib/api/resources';
	import { toast } from 'svelte-sonner';
	import { Input } from '$lib/components/ui/input';
	import { Button } from '$lib/components/ui/button';
	import { Label } from '$lib/components/ui/label';
	import { Select } from '$lib/components/ui/select';
	import { Activity, ArrowRightLeft, ClipboardCheck, ScanLine, Scissors, Camera, QrCode, PackagePlus } from 'lucide-svelte';
	import type { Batch, Location, Product, ProductUnit } from '$lib/types';
	import ProductSelector from '$lib/components/ui/product-selector.svelte';
	import CameraScanner from '$lib/components/ui/camera-scanner.svelte';
	import { auth } from '$lib/stores/auth';
	import { goto } from '$app/navigation';
	import { t } from '$lib/i18n';

	$effect(() => {
		if (!auth.hasPermission('inventory.view')) {
			toast.error($t('operations.toasts.access_denied'), {
				description: $t('operations.toasts.access_denied_desc')
			});
			goto('/');
		}
	});

	let locations = $state<Location[]>([]);
	const locationOptions = $derived(
		locations.map((l) => ({ value: String(l.ID), label: l.Name }))
	);
	const snapshotLocationOptions = $derived([
		{ value: '', label: 'All Locations' },
		...locationOptions
	]);
	const adjustmentTypeOptions = $derived([
		{ value: 'STOCK_IN', label: $t('operations.adjustment.stock_in') },
		{ value: 'STOCK_OUT', label: $t('operations.adjustment.stock_out') }
	]);
	const fundingSourceOptions = [
		{ value: 'opening_balance', label: 'Opening Stock (3200 Opening Equity)' },
		{ value: 'adjustment', label: 'General Adjustment' }
	];

	const stockQuery = $state({ productId: '', locationId: '' });
	let stockLoading = $state(false);
	let stockSnapshot = $state<{ currentQuantity: number; batches: Batch[] } | null>(null);

	const adjustmentForm = $state({
		productId: '',
		type: 'STOCK_IN',
		quantity: '0',
		reasonCode: 'MANUAL',
		notes: ''
	});
	const batchForm = $state({
		productId: '',
		quantity: '',
		batchNumber: `BATCH-${new Date().toISOString().slice(0, 10)}`,
		fundingSource: 'adjustment' as 'adjustment' | 'opening_balance',
		expiryDate: ''
	});
	let scannerOpen = $state(false);
	let scanTarget = $state<'lookup' | 'adjustment' | 'batch'>('lookup');
	const reasonOptions = [
		{ value: 'MANUAL', label: 'Manual Stock Adjustment' },
		{ value: 'OPENING_STOCK', label: 'Opening Stock (Before Using System)' },
		{ value: 'DAMAGED', label: 'Damaged / Expired Write-Off' },
		{ value: 'SHRINKAGE', label: 'Shrinkage / Theft / Loss' },
		{ value: 'OWNER_USE', label: 'Owner Personal Use (Drawings 3100)' },
		{ value: 'FREE_SAMPLE', label: 'Free Sample / Marketing Giveaway' }
	];
	const transferForm = $state({
		productId: '',
		sourceLocationId: '',
		destLocationId: '',
		quantity: '0'
	});
	const barcodeLookup = $state({
		value: '',
		result: null as Product | null,
		unit: null as ProductUnit | null
	});
	let barcodeImage = $state<string | null>(null);
	const stocktakeForm = $state({ locationId: '', notes: '' });
	let stocktakes = $state<any[]>([]);
	let activeStocktake = $state<any | null>(null);
	let stocktakeCounts = $state<Record<number, string>>({});
	const splitForm = $state({ batchId: '', quantity: '', batchNumber: '', reason: '' });

	const loadStock = async () => {
		if (!stockQuery.productId) return toast.warning($t('operations.toasts.product_id_required'));
		stockLoading = true;
		try {
			const snapshot = await productsApi.stock(Number(stockQuery.productId), {
				locationId: stockQuery.locationId || undefined
			});
			stockSnapshot = snapshot;
			toast.success($t('operations.toasts.snapshot_updated'));
		} catch (error) {
			toast.error($t('operations.toasts.fetch_stock_fail'), {
				description: (error as any)?.response?.data?.error || 'Unable to fetch stock'
			});
		} finally {
			stockLoading = false;
		}
	};

	const submitAdjustment = async () => {
		if (!adjustmentForm.productId) return toast.warning($t('operations.toasts.select_product'));
		try {
			await productsApi.adjustStock(Number(adjustmentForm.productId), {
				type: adjustmentForm.type,
				quantity: Number(adjustmentForm.quantity),
				reasonCode: adjustmentForm.reasonCode,
				notes: adjustmentForm.notes
			});
			toast.success($t('operations.toasts.stock_adjusted'));
			loadStock();
		} catch (error) {
			toast.error($t('operations.toasts.adjust_fail'), {
				description: (error as any)?.response?.data?.error || 'Unable to apply adjustment'
			});
		}
	};

	const submitTransfer = async () => {
		try {
			await inventoryApi.transfer({
				productId: Number(transferForm.productId),
				sourceLocationId: Number(transferForm.sourceLocationId),
				destLocationId: Number(transferForm.destLocationId),
				quantity: Number(transferForm.quantity)
			});
			toast.success($t('operations.toasts.transfer_queued'));
		} catch (error) {
			toast.error($t('operations.toasts.transfer_fail'), {
				description: (error as any)?.response?.data?.error || 'Unable to create transfer'
			});
		}
	};

	const loadStocktakes = async () => {
		if (!auth.hasPermission('inventory.read')) return;
		try {
			const { data } = await api.get('/inventory/stocktakes');
			stocktakes = data.stocktakes || [];
		} catch (error) {
			toast.error('Unable to load stocktakes', {
				description: (error as any)?.response?.data?.error || 'Request failed'
			});
		}
	};

	const createStocktake = async () => {
		if (!Number(stocktakeForm.locationId)) return toast.warning('Location ID is required');
		try {
			const { data } = await api.post('/inventory/stocktakes', {
				locationId: Number(stocktakeForm.locationId),
				notes: stocktakeForm.notes
			});
			activeStocktake = data;
			stocktakeCounts = Object.fromEntries(
				(data.Lines || []).map((line: any) => [line.ID, String(line.SystemQuantity)])
			);
			toast.success('Stocktake snapshot created');
			await loadStocktakes();
		} catch (error) {
			toast.error('Unable to create stocktake', {
				description: (error as any)?.response?.data?.error || 'Request failed'
			});
		}
	};

	const openStocktake = async (id: number) => {
		try {
			const { data } = await api.get(`/inventory/stocktakes/${id}`);
			activeStocktake = data;
			stocktakeCounts = Object.fromEntries(
				(data.Lines || []).map((line: any) => [
					line.ID,
					String(line.Counted ? line.CountedQuantity : line.SystemQuantity)
				])
			);
		} catch (error) {
			toast.error('Unable to load stocktake', {
				description: (error as any)?.response?.data?.error || 'Request failed'
			});
		}
	};

	const submitStocktake = async () => {
		if (!activeStocktake) return;
		try {
			const { data } = await api.put(`/inventory/stocktakes/${activeStocktake.ID}/counts`, {
				counts: (activeStocktake.Lines || []).map((line: any) => ({
					lineId: line.ID,
					countedQuantity: Number(stocktakeCounts[line.ID] ?? line.SystemQuantity)
				}))
			});
			activeStocktake = data;
			toast.success('Counts saved');
			await loadStocktakes();
		} catch (error) {
			toast.error('Unable to save counts', {
				description: (error as any)?.response?.data?.error || 'Request failed'
			});
		}
	};

	const finalizeStocktake = async () => {
		if (!activeStocktake) return;
		try {
			const { data } = await api.post(`/inventory/stocktakes/${activeStocktake.ID}/finalize`);
			activeStocktake = data;
			toast.success('Stocktake finalized');
			await loadStocktakes();
		} catch (error) {
			toast.error('Unable to finalize stocktake', {
				description: (error as any)?.response?.data?.error || 'Request failed'
			});
		}
	};

	const splitBatch = async () => {
		if (!Number(splitForm.batchId) || !Number(splitForm.quantity) || !splitForm.batchNumber.trim()) {
			return toast.warning('Batch, quantity, and new batch number are required');
		}
		try {
			await api.post(`/inventory/batches/${Number(splitForm.batchId)}/split`, {
				quantity: Number(splitForm.quantity),
				batchNumber: splitForm.batchNumber.trim(),
				reason: splitForm.reason
			});
			toast.success('Batch split created');
			splitForm.batchId = '';
			splitForm.quantity = '';
			splitForm.batchNumber = '';
			splitForm.reason = '';
		} catch (error) {
			toast.error('Unable to split batch', {
				description: (error as any)?.response?.data?.error || 'Request failed'
			});
		}
	};

	const runBarcodeLookup = async () => {
		if (!barcodeLookup.value) return toast.warning($t('operations.toasts.barcode_required'));
		try {
			const resolved = await barcodeApi.resolve(barcodeLookup.value);
			barcodeLookup.result = resolved.product;
			barcodeLookup.unit = resolved.unit;
			toast.success($t('operations.toasts.sku_resolved'));
		} catch (error) {
			toast.error($t('operations.toasts.lookup_fail'), {
				description:
					(error as any)?.response?.data?.error || $t('operations.toasts.product_not_found')
			});
		}
	};

	const generateBarcode = async (format: 'code128' | 'qr' = 'code128') => {
		if (!barcodeLookup.value) return toast.warning($t('operations.toasts.sku_required'));
		try {
			const blob = await barcodeApi.generate({
				sku: barcodeLookup.value,
				format,
				...(format === 'qr' && barcodeLookup.unit ? { unitId: barcodeLookup.unit.UnitID } : {})
			});
			barcodeImage = URL.createObjectURL(blob);
		} catch (error) {
			toast.error($t('operations.toasts.generate_fail'), {
				description: (error as any)?.response?.data?.error || 'Unable to generate barcode'
			});
		}
	};

	const openScannerFor = (target: 'lookup' | 'adjustment' | 'batch') => {
		scanTarget = target;
		scannerOpen = true;
	};

	const handleCameraScan = async (code: string) => {
		try {
			const resolved = await barcodeApi.resolve(code.trim());
			const prod = resolved.product;
			if (scanTarget === 'lookup') {
				barcodeLookup.value = code.trim();
				barcodeLookup.result = prod;
				barcodeLookup.unit = resolved.unit;
				toast.success(`Resolved ${prod.Name}`);
			} else if (scanTarget === 'adjustment') {
				adjustmentForm.productId = String(prod.ID);
				toast.success(`Selected ${prod.Name} for adjustment`);
			} else if (scanTarget === 'batch') {
				batchForm.productId = String(prod.ID);
				toast.success(`Selected ${prod.Name} for stock-in`);
			}
		} catch {
			toast.error(`Product not found for code "${code}"`);
		}
	};

	const submitBatchStockIn = async () => {
		if (!batchForm.productId) return toast.warning('Select a product first');
		const qty = Number(batchForm.quantity);
		if (!Number.isFinite(qty) || qty <= 0) return toast.warning('Enter a positive quantity');
		if (!batchForm.batchNumber.trim()) return toast.warning('Batch number is required');
		try {
			await productsApi.createBatch(Number(batchForm.productId), {
				quantity: qty,
				batchNumber: batchForm.batchNumber.trim(),
				fundingSource: batchForm.fundingSource,
				...(batchForm.expiryDate ? { expiryDate: new Date(batchForm.expiryDate).toISOString() } : {})
			});
			toast.success('Batch stock-in posted to inventory & ledger');
			batchForm.quantity = '';
			if (stockQuery.productId === batchForm.productId) {
				await loadStock();
			}
		} catch (error) {
			const err = error as { response?: { data?: { error?: string } }; message?: string };
			toast.error('Failed to add batch stock', {
				description: err?.response?.data?.error || err?.message || 'Request failed'
			});
		}
	};

	// --- Parallax Effect ---
	onMount(() => {
		void loadStocktakes();
		if (auth.hasPermission('locations.read')) {
			locationsApi
				.list()
				.then((list) => {
					locations = Array.isArray(list) ? list : [];
				})
				.catch(() => {
					locations = [];
				});
		}
		const hero = document.querySelector('.parallax-hero') as HTMLElement | null;
		if (!hero) return;
		const handleScroll = () => {
			const scrollY = window.scrollY / 6;
			hero.style.transform = `translateY(${scrollY}px)`;
		};
		window.addEventListener('scroll', handleScroll);
		return () => window.removeEventListener('scroll', handleScroll);
	});
</script>

<div class="mx-auto w-full max-w-7xl px-4 py-8 sm:px-6 lg:px-8 lg:py-10">
	<!-- Page header -->
	<header class="page-header" data-animate="fade-up">
		<div class="parallax-hero transition-transform duration-700 ease-out will-change-transform">
			<p class="flex items-center gap-2 overline">
				<span class="inline-flex rounded-md bg-primary/10 p-1.5 text-primary">
					<Activity class="h-3.5 w-3.5" />
				</span>
				{$t('operations.hero.subtitle')}
			</p>
			<h1 class="page-title mt-1">{$t('operations.hero.title')}</h1>
		</div>
	</header>

	<!-- MAIN CONTENT -->
	<div class="mt-6 grid gap-4 lg:grid-cols-2">
		<!-- Inventory Snapshot -->
		<section class="panel overflow-hidden">
			<div class="panel-header items-start">
				<div class="flex items-start gap-3">
					<span
						class="flex h-9 w-9 shrink-0 items-center justify-center rounded-md bg-accent text-accent-foreground ring-1 ring-accent-foreground/10"
					>
						<ClipboardCheck class="h-4 w-4" />
					</span>
					<div class="space-y-0.5">
						<h2 class="section-title">{$t('operations.snapshot.title')}</h2>
						<p class="text-sm text-muted-foreground">{$t('operations.snapshot.subtitle')}</p>
					</div>
				</div>
			</div>
			<div class="panel-body space-y-4">
				<div class="grid gap-3 sm:grid-cols-2">
					<div>
						<Label class="field-label">Product</Label>
						<ProductSelector
							bind:value={stockQuery.productId}
							placeholder={$t('operations.snapshot.search_placeholder')}
							className="w-full"
							onSelect={() => setTimeout(loadStock, 100)}
						/>
					</div>
					<div>
						<Label class="field-label">Location</Label>
						<Select
							bind:value={stockQuery.locationId}
							options={snapshotLocationOptions}
							placeholder="All Locations"
							style="h-11"
						/>
					</div>
				</div>
				<Button class="btn-soothe w-full" onclick={loadStock}>
					{$t('operations.snapshot.fetch_button')}
				</Button>
				{#if stockLoading}
					<div class="h-32 w-full animate-pulse rounded-lg bg-muted"></div>
				{:else if stockSnapshot}
					<div class="rounded-lg bg-muted/40 p-4 ring-1 ring-border/70">
						<p class="overline">{$t('operations.snapshot.current_qty')}</p>
						<p class="kpi-num mt-1 text-3xl text-primary">{stockSnapshot.currentQuantity}</p>
					</div>
					<div class="custom-scrollbar overflow-x-auto rounded-lg ring-1 ring-border">
						<table class="ledger-table min-w-[24rem]">
							<thead>
								<tr>
									<th>{$t('operations.snapshot.table.batch')}</th>
									<th class="text-right">{$t('operations.snapshot.table.qty')}</th>
									<th>{$t('operations.snapshot.table.expiry')}</th>
								</tr>
							</thead>
							<tbody>
								{#if stockSnapshot.batches.length === 0}
									<tr>
										<td colspan={3} class="py-6 text-center text-sm text-muted-foreground"
											>{$t('operations.snapshot.table.empty')}</td
										>
									</tr>
								{:else}
									{#each stockSnapshot.batches as batch}
										<tr>
											<td class="num-mono text-foreground">{batch.BatchNumber}</td>
											<td class="col-num">{batch.Quantity}</td>
											<td class="text-muted-foreground">{batch.ExpiryDate ?? '—'}</td>
										</tr>
									{/each}
								{/if}
							</tbody>
						</table>
					</div>
				{/if}
			</div>
		</section>

		<!-- Manual Adjustment -->
		{#if auth.hasPermission('products.write')}
			<section class="panel overflow-hidden">
				<div class="panel-header items-start">
					<div class="flex items-start gap-3">
						<span
							class="flex h-9 w-9 shrink-0 items-center justify-center rounded-md bg-accent text-accent-foreground ring-1 ring-accent-foreground/10"
						>
							<Activity class="h-4 w-4" />
						</span>
						<div class="space-y-0.5">
							<h2 class="section-title">{$t('operations.adjustment.title')}</h2>
							<p class="text-sm text-muted-foreground">{$t('operations.adjustment.subtitle')}</p>
						</div>
					</div>
				</div>
				<div class="panel-body space-y-3">
					<div class="flex items-center gap-2">
						<div class="flex-1">
							<ProductSelector
								bind:value={adjustmentForm.productId}
								placeholder={$t('operations.adjustment.select_product')}
								className="w-full"
							/>
						</div>
						<Button
							variant="outline"
							size="sm"
							onclick={() => openScannerFor('adjustment')}
							class="h-11 gap-1.5 text-xs"
						>
							<Camera class="h-4 w-4" />
							Scan
						</Button>
					</div>
					<div class="grid grid-cols-2 gap-3">
						<div>
							<Label class="field-label">Direction</Label>
							<Select
								bind:value={adjustmentForm.type}
								options={adjustmentTypeOptions}
								style="h-11"
							/>
						</div>
						<div>
							<Label for="adj-qty" class="field-label">{$t('operations.adjustment.quantity')}</Label>
							<Input
								id="adj-qty"
								type="number"
								placeholder={$t('operations.adjustment.quantity')}
								bind:value={adjustmentForm.quantity}
								class="glass-input num-mono h-11 w-full rounded-md text-sm"
							/>
						</div>
					</div>
					<div>
						<Label class="field-label">Reason Code</Label>
						<Select
							bind:value={adjustmentForm.reasonCode}
							options={reasonOptions}
							style="h-11"
						/>
					</div>
					<Input
						placeholder={$t('operations.adjustment.notes')}
						bind:value={adjustmentForm.notes}
						class="h-11 w-full rounded-md text-sm"
					/>
					<Button class="btn-soothe w-full" onclick={submitAdjustment}
						>{$t('operations.adjustment.submit_button')}</Button
					>
				</div>
			</section>
		{/if}
	</div>

	<div class="mt-4 grid gap-4 lg:grid-cols-2">
		<!-- Stock Transfer -->
		{#if auth.hasPermission('products.write')}
			<section class="panel overflow-hidden">
				<div class="panel-header items-start">
					<div class="flex items-start gap-3">
						<span
							class="flex h-9 w-9 shrink-0 items-center justify-center rounded-md bg-accent text-accent-foreground ring-1 ring-accent-foreground/10"
						>
							<ArrowRightLeft class="h-4 w-4" />
						</span>
						<div class="space-y-0.5">
							<h2 class="section-title">{$t('operations.transfer.title')}</h2>
							<p class="text-sm text-muted-foreground">{$t('operations.transfer.subtitle')}</p>
						</div>
					</div>
				</div>
				<div class="panel-body space-y-3">
					<div>
						<Label class="field-label">Product</Label>
						<ProductSelector
							bind:value={transferForm.productId}
							placeholder={$t('operations.transfer.select_product')}
							className="w-full"
						/>
					</div>
					<div class="grid grid-cols-2 gap-3">
						<div>
							<Label class="field-label">{$t('operations.transfer.source')}</Label>
							<Select
								bind:value={transferForm.sourceLocationId}
								options={locationOptions}
								placeholder="Select source location"
								style="h-11"
							/>
						</div>
						<div>
							<Label class="field-label">{$t('operations.transfer.dest')}</Label>
							<Select
								bind:value={transferForm.destLocationId}
								options={locationOptions}
								placeholder="Select destination"
								style="h-11"
							/>
						</div>
					</div>
					<div>
						<Label for="transfer-qty" class="field-label">{$t('operations.transfer.quantity')}</Label>
						<Input
							id="transfer-qty"
							type="number"
							placeholder={$t('operations.transfer.quantity')}
							bind:value={transferForm.quantity}
							class="glass-input num-mono h-11 w-full rounded-md text-sm"
						/>
					</div>
					<Button class="btn-soothe w-full" onclick={submitTransfer}
						>{$t('operations.transfer.submit_button')}</Button
					>
				</div>
			</section>
		{/if}

		<!-- Barcode Intelligence -->
		<section class="panel overflow-hidden">
			<div class="panel-header items-start">
				<div class="flex items-start gap-3">
					<span
						class="flex h-9 w-9 shrink-0 items-center justify-center rounded-md bg-accent text-accent-foreground ring-1 ring-accent-foreground/10"
					>
						<ScanLine class="h-4 w-4" />
					</span>
					<div class="space-y-0.5">
						<h2 class="section-title">{$t('operations.barcode.title')}</h2>
						<p class="text-sm text-muted-foreground">{$t('operations.barcode.subtitle')}</p>
					</div>
				</div>
			</div>
			<div class="panel-body space-y-3">
				<div class="flex items-center gap-2">
					<Input
						placeholder={$t('operations.barcode.input_placeholder')}
						bind:value={barcodeLookup.value}
						class="num-mono h-11 flex-1 rounded-md text-sm"
						onkeydown={(e) => e.key === 'Enter' && runBarcodeLookup()}
					/>
					<Button
						variant="outline"
						size="sm"
						onclick={() => openScannerFor('lookup')}
						class="h-11 gap-1.5 text-xs"
					>
						<Camera class="h-4 w-4" />
						Scan
					</Button>
				</div>
				<div class="flex flex-col gap-2.5 sm:flex-row">
					<Button variant="secondary" class="flex-1" onclick={runBarcodeLookup}>
						{$t('operations.barcode.lookup_button')}
					</Button>

					<Button class="btn-soothe flex-1" onclick={() => generateBarcode('code128')}>
						{$t('operations.barcode.generate_button')}
					</Button>
					<Button variant="outline" class="flex-1 gap-1.5" onclick={() => generateBarcode('qr')}>
						<QrCode class="h-4 w-4" />
						Generate QR
					</Button>
				</div>

				{#if barcodeLookup.result}
					<div class="rounded-lg bg-muted/40 p-3 text-sm ring-1 ring-border/70">
						<p class="font-semibold text-foreground">{barcodeLookup.result.Name}</p>
						<p class="text-muted-foreground">
							SKU: <span class="num-mono">{barcodeLookup.result.SKU}</span>
						</p>
						{#if barcodeLookup.unit}
							<p class="mt-1">
								<span class="badge-info">
									Unit: {barcodeLookup.unit.Unit?.Name ??
										barcodeLookup.unit.Unit?.Symbol ??
										'selling unit'}
									· ×{barcodeLookup.unit.Factor}
								</span>
							</p>
						{/if}
					</div>
				{/if}
				{#if barcodeImage}
					<div class="rounded-lg border border-dashed border-border/70 bg-muted/20 p-3 text-center">
						<img src={barcodeImage} alt={$t('operations.barcode.preview_alt')} class="mx-auto" />
					</div>
				{/if}
			</div>
		</section>
	</div>

	<div class="mt-4 grid gap-4 lg:grid-cols-2">
		{#if auth.hasPermission('inventory.write')}
			<section class="panel overflow-hidden">
				<div class="panel-header items-start">
					<div class="flex items-start gap-3">
						<span
							class="flex h-9 w-9 shrink-0 items-center justify-center rounded-md bg-accent text-accent-foreground ring-1 ring-accent-foreground/10"
						>
							<ClipboardCheck class="h-4 w-4" />
						</span>
						<div class="space-y-0.5">
							<h2 class="section-title">Cycle count</h2>
							<p class="text-sm text-muted-foreground">
								Batch-level stocktake snapshot and variance posting.
							</p>
						</div>
					</div>
				</div>
				<div class="panel-body space-y-3">
					<div class="grid gap-3 sm:grid-cols-2">
						<div>
							<Label class="field-label">Location</Label>
							<Select
								bind:value={stocktakeForm.locationId}
								options={locationOptions}
								placeholder="Select location"
								style="h-11"
							/>
						</div>
						<div>
							<Label for="stocktake-notes" class="field-label">Notes</Label>
							<Input id="stocktake-notes" placeholder="Notes" bind:value={stocktakeForm.notes} class="glass-input h-11" />
						</div>
					</div>
					<Button class="btn-soothe w-full" onclick={createStocktake}>Create count</Button>

					{#if stocktakes.length > 0}
						<div class="flex flex-wrap gap-2">
							{#each stocktakes.slice(0, 6) as item (item.ID)}
								<button
									type="button"
									class="rounded-md border border-border px-2 py-1 text-xs hover:bg-muted"
									onclick={() => openStocktake(item.ID)}
								>
									{item.Reference} · {item.Status}
								</button>
							{/each}
						</div>
					{/if}

					{#if activeStocktake}
						<div class="rounded-md border border-border p-3">
							<div class="mb-2 flex items-center justify-between text-xs text-muted-foreground">
								<span class="num-mono">{activeStocktake.Reference}</span>
								<span>{activeStocktake.Status}</span>
							</div>
							<div class="max-h-56 space-y-2 overflow-y-auto">
								{#each activeStocktake.Lines || [] as line (line.ID)}
									<div class="grid grid-cols-[minmax(0,1fr)_5rem] items-center gap-2 text-sm">
										<span class="truncate">{line.BatchNumber || `Product ${line.ProductID}`}</span>
										<Input
											type="number"
											class="num-mono h-8"
											value={stocktakeCounts[line.ID] ?? line.SystemQuantity}
											oninput={(event) =>
												(stocktakeCounts[line.ID] = (event.target as HTMLInputElement).value)}
										/>
									</div>
								{/each}
							</div>
							<div class="mt-3 flex gap-2">
								<Button variant="outline" class="flex-1" onclick={submitStocktake}>Save counts</Button>
								<Button class="btn-soothe flex-1" onclick={finalizeStocktake}>Finalize</Button>
							</div>
						</div>
					{/if}
				</div>
			</section>

			<section class="panel overflow-hidden">
				<div class="panel-header items-start">
					<div class="flex items-start gap-3">
						<span
							class="flex h-9 w-9 shrink-0 items-center justify-center rounded-md bg-accent text-accent-foreground ring-1 ring-accent-foreground/10"
						>
							<Scissors class="h-4 w-4" />
						</span>
						<div class="space-y-0.5">
							<h2 class="section-title">Split batch / remnant</h2>
							<p class="text-sm text-muted-foreground">
								Cut a spool or coil into a new traceable batch without changing total stock.
							</p>
						</div>
					</div>
				</div>
				<div class="panel-body space-y-3">
					<Input
						type="number"
						placeholder="Source batch ID"
						bind:value={splitForm.batchId}
						class="num-mono h-11"
					/>
					<div class="grid grid-cols-2 gap-2">
						<Input
							type="number"
							placeholder="Quantity"
							bind:value={splitForm.quantity}
							class="num-mono h-11"
						/>
						<Input placeholder="New batch number" bind:value={splitForm.batchNumber} class="h-11" />
					</div>
					<Input placeholder="Reason (cut / remnant)" bind:value={splitForm.reason} class="h-11" />
					<Button class="btn-soothe w-full" onclick={splitBatch}>Create split</Button>
				</div>
			</section>

			<!-- Batch Stock-In / Opening Stock -->
			<section class="panel overflow-hidden">
				<div class="panel-header items-start">
					<div class="flex items-start gap-3">
						<span
							class="flex h-9 w-9 shrink-0 items-center justify-center rounded-md bg-accent text-accent-foreground ring-1 ring-accent-foreground/10"
						>
							<PackagePlus class="h-4 w-4" />
						</span>
						<div class="space-y-0.5">
							<h2 class="section-title">Batch Stock-In & Opening Stock</h2>
							<p class="text-sm text-muted-foreground">
								Scan a product QR sticker to receive existing shop stock (3200 Opening Balance) or add a new batch.
							</p>
						</div>
					</div>
				</div>
				<div class="panel-body space-y-3">
					<div class="flex items-center gap-2">
						<div class="flex-1">
							<ProductSelector
								bind:value={batchForm.productId}
								placeholder="Select product..."
								className="w-full"
							/>
						</div>
						<Button
							variant="outline"
							size="sm"
							onclick={() => openScannerFor('batch')}
							class="h-11 gap-1.5 text-xs"
						>
							<Camera class="h-4 w-4" />
							Scan
						</Button>
					</div>
					<div class="grid grid-cols-2 gap-2">
						<Input
							type="number"
							step="any"
							min="0"
							placeholder="Quantity"
							bind:value={batchForm.quantity}
							class="num-mono h-11"
						/>
						<Input placeholder="Batch number" bind:value={batchForm.batchNumber} class="num-mono h-11" />
					</div>
					<div class="grid grid-cols-1 gap-3 sm:grid-cols-2">
						<div>
							<Label class="field-label">Funding Source</Label>
							<Select
								bind:value={batchForm.fundingSource}
								options={fundingSourceOptions}
								style="h-11 text-xs"
							/>
						</div>
						<div>
							<Label for="batch-expiry" class="field-label">Expiry Date (Optional)</Label>
							<Input id="batch-expiry" type="date" bind:value={batchForm.expiryDate} class="glass-input num-mono h-11 text-xs" />
						</div>
					</div>
					<Button class="btn-soothe w-full" onclick={submitBatchStockIn}>
						Post Batch Stock-In
					</Button>
				</div>
			</section>
		{/if}
	</div>
</div>

<CameraScanner
	bind:open={scannerOpen}
	continuous={false}
	title="Operations Camera QR / Barcode Scanner"
	onscan={(code) => void handleCameraScan(code)}
/>
