<script lang="ts">
	import { onMount } from 'svelte';
	import api from '$lib/api';
	import { productsApi, inventoryApi, barcodeApi, locationsApi } from '$lib/api/resources';
	import { invalidateCache } from '$lib/cache';
	import { toast } from 'svelte-sonner';
	import { Input } from '$lib/components/ui/input';
	import { Button } from '$lib/components/ui/button';
	import { Label } from '$lib/components/ui/label';
	import { Select } from '$lib/components/ui/select';
	import {
		Activity,
		ArrowDownToLine,
		ArrowRight,
		ArrowRightLeft,
		ArrowUpFromLine,
		Barcode,
		Camera,
		CalendarClock,
		ClipboardCheck,
		Download,
		Layers,
		Loader2,
		MapPin,
		Minus,
		Package,
		PackagePlus,
		Plus,
		Printer,
		QrCode,
		RefreshCw,
		ScanLine,
		Scissors,
		Search,
		ShieldAlert,
		Wand2
	} from 'lucide-svelte';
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

	const canWriteProducts = auth.hasPermission('products.write');
	const canWriteInventory = auth.hasPermission('inventory.write');

	type TaskId = 'adjust' | 'receive' | 'transfer' | 'split' | 'count' | 'labels';
	const tasks = (
		[
			{ id: 'adjust', label: 'Adjust', hint: 'Correct on-hand stock', icon: Activity, allowed: canWriteProducts },
			{ id: 'receive', label: 'Receive', hint: 'Post a new batch', icon: PackagePlus, allowed: canWriteProducts },
			{ id: 'transfer', label: 'Transfer', hint: 'Move between locations', icon: ArrowRightLeft, allowed: canWriteProducts },
			{ id: 'split', label: 'Split', hint: 'Cut a remnant batch', icon: Scissors, allowed: canWriteInventory },
			{ id: 'count', label: 'Count', hint: 'Cycle count & variance', icon: ClipboardCheck, allowed: canWriteInventory },
			{ id: 'labels', label: 'Labels', hint: 'Barcode & QR', icon: Barcode, allowed: true }
		] as const
	).filter((task) => task.allowed);
	let activeTask = $state<TaskId>(tasks[0]?.id ?? 'labels');

	// ── Shared product context ─────────────────────────────────────────────
	let productId = $state('');
	let product = $state<Product | null>(null);
	let lensLocationId = $state('');
	let stockLoading = $state(false);
	let stock = $state<{ currentQuantity: number; batches: Batch[] } | null>(null);

	let locations = $state<Location[]>([]);
	const locationOptions = $derived(locations.map((l) => ({ value: String(l.ID), label: l.Name })));
	const lensLocationOptions = $derived([{ value: '', label: 'All locations' }, ...locationOptions]);
	// The products API returns the base unit symbol, though the shared Product type omits it.
	const unitSymbol = $derived(
		(product as (Product & { BaseUnitSymbol?: string }) | null)?.BaseUnitSymbol || 'units'
	);
	const onHand = $derived(stock?.currentQuantity ?? 0);

	const fmtQty = (n: number) =>
		Number.isFinite(n) ? n.toLocaleString(undefined, { maximumFractionDigits: 4 }) : '—';
	const errMsg = (error: unknown, fallback: string) =>
		(error as { response?: { data?: { error?: string } } })?.response?.data?.error || fallback;

	function expiryState(date?: string | null) {
		if (!date) return { tone: 'neutral', label: 'No expiry', days: Infinity };
		const days = Math.ceil((new Date(date).getTime() - Date.now()) / 86_400_000);
		if (days < 0) return { tone: 'danger', label: `Expired ${-days}d ago`, days };
		if (days <= 30) return { tone: 'warning', label: `Expires in ${days}d`, days };
		return {
			tone: 'success',
			label: new Date(date).toLocaleDateString(undefined, { day: 'numeric', month: 'short', year: 'numeric' }),
			days
		};
	}
	const sortedBatches = $derived(
		[...(stock?.batches ?? [])].sort(
			(a, b) => expiryState(a.ExpiryDate).days - expiryState(b.ExpiryDate).days
		)
	);
	const expiringCount = $derived(
		sortedBatches.filter((b) => expiryState(b.ExpiryDate).days <= 30).length
	);

	async function loadStock(silent = true) {
		if (!productId) {
			stock = null;
			return;
		}
		stockLoading = true;
		try {
			// The stock cache key ignores the location filter, so always read fresh.
			invalidateCache(`products:stock:${productId}`);
			stock = await productsApi.stock(Number(productId), {
				locationId: lensLocationId || undefined
			});
			if (!silent) toast.success($t('operations.toasts.snapshot_updated'));
		} catch (error) {
			stock = null;
			toast.error($t('operations.toasts.fetch_stock_fail'), {
				description: errMsg(error, 'Unable to fetch stock')
			});
		} finally {
			stockLoading = false;
		}
	}

	function selectProduct(next: Product) {
		product = next;
		productId = String(next.ID);
		labels.value = next.SKU;
		labels.result = next;
		labels.unit = null;
		labels.image = null;
		split.batchId = '';
		void loadStock();
	}

	// Location filter changes re-read stock for the current product.
	let lastLensLocation = '';
	$effect(() => {
		if (lensLocationId !== lastLensLocation) {
			lastLensLocation = lensLocationId;
			if (productId) void loadStock();
		}
	});

	// ── Adjust ─────────────────────────────────────────────────────────────
	const reasonsIn = [
		{ value: 'MANUAL', label: 'Manual correction' },
		{ value: 'OPENING_STOCK', label: 'Opening stock (before using system)' }
	];
	const reasonsOut = [
		{ value: 'MANUAL', label: 'Manual correction' },
		{ value: 'DAMAGED', label: 'Damaged / expired write-off' },
		{ value: 'SHRINKAGE', label: 'Shrinkage / theft / loss' },
		{ value: 'OWNER_USE', label: 'Owner personal use (Drawings 3100)' },
		{ value: 'FREE_SAMPLE', label: 'Free sample / giveaway' }
	];
	const adjust = $state({ type: 'STOCK_IN' as 'STOCK_IN' | 'STOCK_OUT', quantity: '', reasonCode: 'MANUAL', notes: '' });
	const adjustReasons = $derived(adjust.type === 'STOCK_IN' ? reasonsIn : reasonsOut);
	$effect(() => {
		if (!adjustReasons.some((r) => r.value === adjust.reasonCode)) adjust.reasonCode = 'MANUAL';
	});
	const adjustQty = $derived(Number(adjust.quantity));
	const adjustAfter = $derived(adjust.type === 'STOCK_IN' ? onHand + adjustQty : onHand - adjustQty);
	const adjustError = $derived(
		!product
			? 'Pick a product first'
			: !(adjustQty > 0)
				? 'Enter a quantity above zero'
				: adjust.type === 'STOCK_OUT' && adjustQty > onHand
					? `Only ${fmtQty(onHand)} ${unitSymbol} on hand`
					: ''
	);
	let adjustBusy = $state(false);

	async function submitAdjust() {
		if (adjustError || adjustBusy) return;
		adjustBusy = true;
		try {
			await productsApi.adjustStock(Number(productId), {
				type: adjust.type,
				quantity: adjustQty,
				reasonCode: adjust.reasonCode,
				notes: adjust.notes
			});
			toast.success($t('operations.toasts.stock_adjusted'), {
				description: `${product?.Name}: ${fmtQty(onHand)} → ${fmtQty(adjustAfter)} ${unitSymbol}`
			});
			adjust.quantity = '';
			adjust.notes = '';
			await loadStock();
		} catch (error) {
			toast.error($t('operations.toasts.adjust_fail'), {
				description: errMsg(error, 'Unable to apply adjustment')
			});
		} finally {
			adjustBusy = false;
		}
	}

	// ── Receive batch ──────────────────────────────────────────────────────
	const suggestBatchNumber = () =>
		`B-${new Date().toISOString().slice(2, 10).replace(/-/g, '')}-${Math.random().toString(36).slice(2, 6).toUpperCase()}`;
	const receive = $state({
		quantity: '',
		batchNumber: suggestBatchNumber(),
		fundingSource: 'adjustment' as 'adjustment' | 'opening_balance',
		expiryDate: ''
	});
	const receiveQty = $derived(Number(receive.quantity));
	const receiveError = $derived(
		!product
			? 'Pick a product first'
			: !(receiveQty > 0)
				? 'Enter a quantity above zero'
				: !receive.batchNumber.trim()
					? 'Batch number is required'
					: ''
	);
	let receiveBusy = $state(false);

	async function submitReceive() {
		if (receiveError || receiveBusy) return;
		receiveBusy = true;
		try {
			await productsApi.createBatch(Number(productId), {
				quantity: receiveQty,
				batchNumber: receive.batchNumber.trim(),
				fundingSource: receive.fundingSource,
				...(receive.expiryDate ? { expiryDate: new Date(receive.expiryDate).toISOString() } : {})
			});
			toast.success('Batch received', {
				description: `${fmtQty(receiveQty)} ${unitSymbol} posted to inventory & ledger as ${receive.batchNumber.trim()}`
			});
			receive.quantity = '';
			receive.expiryDate = '';
			receive.batchNumber = suggestBatchNumber();
			await loadStock();
		} catch (error) {
			toast.error('Failed to receive batch', { description: errMsg(error, 'Request failed') });
		} finally {
			receiveBusy = false;
		}
	}

	// ── Transfer ───────────────────────────────────────────────────────────
	const transfer = $state({ sourceLocationId: '', destLocationId: '', quantity: '' });
	const transferQty = $derived(Number(transfer.quantity));
	const locationName = (id: string) => locations.find((l) => String(l.ID) === id)?.Name ?? '—';
	const transferError = $derived(
		!product
			? 'Pick a product first'
			: !transfer.sourceLocationId || !transfer.destLocationId
				? 'Choose both locations'
				: transfer.sourceLocationId === transfer.destLocationId
					? 'Source and destination must differ'
					: !(transferQty > 0)
						? 'Enter a quantity above zero'
						: ''
	);
	let transferBusy = $state(false);

	function swapLocations() {
		[transfer.sourceLocationId, transfer.destLocationId] = [
			transfer.destLocationId,
			transfer.sourceLocationId
		];
	}

	async function submitTransfer() {
		if (transferError || transferBusy) return;
		transferBusy = true;
		try {
			await inventoryApi.transfer({
				productId: Number(productId),
				sourceLocationId: Number(transfer.sourceLocationId),
				destLocationId: Number(transfer.destLocationId),
				quantity: transferQty
			});
			toast.success($t('operations.toasts.transfer_queued'), {
				description: `${fmtQty(transferQty)} ${unitSymbol} · ${locationName(transfer.sourceLocationId)} → ${locationName(transfer.destLocationId)}`
			});
			transfer.quantity = '';
			await loadStock();
		} catch (error) {
			toast.error($t('operations.toasts.transfer_fail'), {
				description: errMsg(error, 'Unable to create transfer')
			});
		} finally {
			transferBusy = false;
		}
	}

	// ── Split batch ────────────────────────────────────────────────────────
	const split = $state({ batchId: '', quantity: '', batchNumber: '', reason: '' });
	const splitSource = $derived(sortedBatches.find((b) => String(b.ID) === split.batchId) ?? null);
	const splitOptions = $derived(
		sortedBatches.map((b) => ({
			value: String(b.ID),
			label: `${b.BatchNumber} · ${fmtQty(b.Quantity)} ${unitSymbol}`
		}))
	);
	const splitQty = $derived(Number(split.quantity));
	const splitError = $derived(
		!product
			? 'Pick a product first'
			: !splitSource
				? 'Choose a source batch'
				: !(splitQty > 0)
					? 'Enter a quantity above zero'
					: splitQty >= splitSource.Quantity
						? `Must be less than ${fmtQty(splitSource.Quantity)} in the batch`
						: !split.batchNumber.trim()
							? 'New batch number is required'
							: ''
	);
	let splitBusy = $state(false);

	function startSplit(batch: Batch) {
		split.batchId = String(batch.ID);
		split.batchNumber = `${batch.BatchNumber}-R1`;
		activeTask = 'split';
	}
	$effect(() => {
		if (splitSource && !split.batchNumber) split.batchNumber = `${splitSource.BatchNumber}-R1`;
	});

	async function submitSplit() {
		if (splitError || splitBusy || !splitSource) return;
		splitBusy = true;
		try {
			await api.post(`/inventory/batches/${splitSource.ID}/split`, {
				quantity: splitQty,
				batchNumber: split.batchNumber.trim(),
				reason: split.reason
			});
			toast.success('Batch split created', {
				description: `${split.batchNumber.trim()} · ${fmtQty(splitQty)} ${unitSymbol} cut from ${splitSource.BatchNumber}`
			});
			Object.assign(split, { batchId: '', quantity: '', batchNumber: '', reason: '' });
			await loadStock();
		} catch (error) {
			toast.error('Unable to split batch', { description: errMsg(error, 'Request failed') });
		} finally {
			splitBusy = false;
		}
	}

	// ── Cycle count ────────────────────────────────────────────────────────
	type StocktakeLine = {
		ID: number;
		ProductID: number;
		BatchNumber?: string;
		SystemQuantity: number;
		CountedQuantity: number;
		Counted: boolean;
	};
	type Stocktake = {
		ID: number;
		Reference: string;
		Status: string;
		LocationID: number;
		CreatedAt?: string;
		Lines?: StocktakeLine[];
	};
	const countForm = $state({ locationId: '', notes: '' });
	let stocktakes = $state<Stocktake[]>([]);
	let activeCount = $state<Stocktake | null>(null);
	let counts = $state<Record<number, string>>({});
	let countBusy = $state(false);
	let confirmFinalize = $state(false);
	const countLines = $derived(activeCount?.Lines ?? []);
	const countVariance = (line: StocktakeLine) =>
		Number(counts[line.ID] ?? line.SystemQuantity) - Number(line.SystemQuantity);
	const varianceLines = $derived(countLines.filter((l) => Math.abs(countVariance(l)) > 1e-9).length);
	const countEditable = $derived(!!activeCount && activeCount.Status !== 'FINALIZED' && activeCount.Status !== 'CANCELLED');

	const statusTone = (status: string) =>
		status === 'FINALIZED' ? 'badge-success' : status === 'CANCELLED' ? 'badge-neutral' : 'badge-warning';

	function applyCount(data: Stocktake, preferCounted: boolean) {
		activeCount = data;
		confirmFinalize = false;
		counts = Object.fromEntries(
			(data.Lines || []).map((line) => [
				line.ID,
				String(preferCounted && line.Counted ? line.CountedQuantity : line.SystemQuantity)
			])
		);
	}

	async function loadStocktakes() {
		if (!auth.hasPermission('inventory.read')) return;
		try {
			const { data } = await api.get('/inventory/stocktakes');
			stocktakes = data.stocktakes || [];
		} catch (error) {
			toast.error('Unable to load counts', { description: errMsg(error, 'Request failed') });
		}
	}

	async function createCount() {
		if (!Number(countForm.locationId)) return toast.warning('Choose a location to count');
		countBusy = true;
		try {
			const { data } = await api.post('/inventory/stocktakes', {
				locationId: Number(countForm.locationId),
				notes: countForm.notes
			});
			applyCount(data, false);
			countForm.notes = '';
			toast.success('Count started', { description: `${data.Reference} · ${data.Lines?.length ?? 0} lines snapshotted` });
			await loadStocktakes();
		} catch (error) {
			toast.error('Unable to start count', { description: errMsg(error, 'Request failed') });
		} finally {
			countBusy = false;
		}
	}

	async function openCount(id: number) {
		try {
			const { data } = await api.get(`/inventory/stocktakes/${id}`);
			applyCount(data, true);
		} catch (error) {
			toast.error('Unable to load count', { description: errMsg(error, 'Request failed') });
		}
	}

	async function saveCounts() {
		if (!activeCount) return;
		countBusy = true;
		try {
			const { data } = await api.put(`/inventory/stocktakes/${activeCount.ID}/counts`, {
				counts: countLines.map((line) => ({
					lineId: line.ID,
					countedQuantity: Number(counts[line.ID] ?? line.SystemQuantity)
				}))
			});
			applyCount(data, true);
			toast.success('Counts saved');
			await loadStocktakes();
		} catch (error) {
			toast.error('Unable to save counts', { description: errMsg(error, 'Request failed') });
		} finally {
			countBusy = false;
		}
	}

	async function finalizeCount() {
		if (!activeCount) return;
		if (!confirmFinalize) {
			confirmFinalize = true;
			setTimeout(() => (confirmFinalize = false), 5000);
			return;
		}
		countBusy = true;
		try {
			const { data } = await api.post(`/inventory/stocktakes/${activeCount.ID}/finalize`);
			applyCount(data, true);
			toast.success('Count finalized', { description: 'Variances posted to stock and the ledger' });
			await loadStocktakes();
			if (productId) await loadStock();
		} catch (error) {
			toast.error('Unable to finalize count', { description: errMsg(error, 'Request failed') });
		} finally {
			countBusy = false;
		}
	}

	// ── Labels / barcode ───────────────────────────────────────────────────
	const labels = $state({
		value: '',
		result: null as Product | null,
		unit: null as ProductUnit | null,
		image: null as string | null,
		format: 'code128' as 'code128' | 'qr',
		busy: false
	});

	async function lookupCode() {
		if (!labels.value.trim()) return toast.warning($t('operations.toasts.barcode_required'));
		labels.busy = true;
		try {
			const resolved = await barcodeApi.resolve(labels.value.trim());
			labels.result = resolved.product;
			labels.unit = resolved.unit;
			toast.success($t('operations.toasts.sku_resolved'));
		} catch (error) {
			labels.result = null;
			toast.error($t('operations.toasts.lookup_fail'), {
				description: errMsg(error, $t('operations.toasts.product_not_found'))
			});
		} finally {
			labels.busy = false;
		}
	}

	async function generateLabel(format: 'code128' | 'qr') {
		const sku = labels.result?.SKU || labels.value.trim();
		if (!sku) return toast.warning($t('operations.toasts.sku_required'));
		labels.format = format;
		labels.busy = true;
		try {
			const blob = await barcodeApi.generate({
				sku,
				format,
				...(format === 'qr' && labels.unit ? { unitId: labels.unit.UnitID } : {})
			});
			if (labels.image) URL.revokeObjectURL(labels.image);
			labels.image = URL.createObjectURL(blob);
		} catch (error) {
			toast.error($t('operations.toasts.generate_fail'), {
				description: errMsg(error, 'Unable to generate barcode')
			});
		} finally {
			labels.busy = false;
		}
	}

	function printLabel() {
		if (!labels.image) return;
		const w = window.open('', '_blank', 'width=480,height=360');
		if (!w) return;
		const body = w.document.body;
		body.style.cssText = 'margin:0;display:grid;place-items:center;height:100vh';
		const img = w.document.createElement('img');
		img.onload = () => {
			w.print();
			w.close();
		};
		img.src = labels.image;
		body.appendChild(img);
	}

	// ── Camera scanning ────────────────────────────────────────────────────
	let scannerOpen = $state(false);
	let scanTarget = $state<'product' | 'labels'>('product');
	const openScanner = (target: 'product' | 'labels') => {
		scanTarget = target;
		scannerOpen = true;
	};

	async function handleCameraScan(code: string) {
		const value = code.trim();
		try {
			const resolved = await barcodeApi.resolve(value);
			if (scanTarget === 'labels') {
				labels.value = value;
				labels.result = resolved.product;
				labels.unit = resolved.unit;
			} else {
				selectProduct(resolved.product);
			}
			toast.success(`Found ${resolved.product.Name}`);
		} catch {
			toast.error(`No product matches "${value}"`);
		}
	}

	onMount(() => {
		void loadStocktakes();
		if (auth.hasPermission('locations.read')) {
			locationsApi
				.list()
				.then((list) => (locations = Array.isArray(list) ? list : []))
				.catch(() => (locations = []));
		}
		return () => {
			if (labels.image) URL.revokeObjectURL(labels.image);
		};
	});
</script>

{#snippet qtyField(id: string, label: string, bind: { get: () => string; set: (v: string) => void }, hint?: string)}
	<div>
		<Label for={id} class="field-label">{label}</Label>
		<div class="qty-field">
			<button
				type="button"
				class="qty-step"
				aria-label="Decrease {label.toLowerCase()}"
				onclick={() => bind.set(String(Math.max(0, (Number(bind.get()) || 0) - 1)))}
			>
				<Minus class="h-4 w-4" />
			</button>
			<input
				{id}
				type="number"
				min="0"
				step="any"
				inputmode="decimal"
				placeholder="0"
				class="qty-input num-mono"
				value={bind.get()}
				oninput={(e) => bind.set((e.target as HTMLInputElement).value)}
			/>
			<span class="qty-unit">{unitSymbol}</span>
			<button
				type="button"
				class="qty-step"
				aria-label="Increase {label.toLowerCase()}"
				onclick={() => bind.set(String((Number(bind.get()) || 0) + 1))}
			>
				<Plus class="h-4 w-4" />
			</button>
		</div>
		{#if hint}<p class="field-hint mt-1.5">{hint}</p>{/if}
	</div>
{/snippet}

{#snippet preview(before: number, after: number, show: boolean)}
	{#if product && show}
		<div class="preview" aria-live="polite">
			<span class="preview-label">On hand</span>
			<span class="num-mono text-muted-foreground">{fmtQty(before)}</span>
			<ArrowRight class="h-3.5 w-3.5 text-muted-foreground" />
			<span class="num-mono font-semibold" class:text-success={after > before} class:text-danger={after < before}>
				{fmtQty(after)}
			</span>
			<span class="text-muted-foreground">{unitSymbol}</span>
			{#if lensLocationId}
				<span class="ml-auto truncate text-xs text-muted-foreground">at {locationName(lensLocationId)}</span>
			{/if}
		</div>
	{/if}
{/snippet}

{#snippet submitRow(label: string, error: string, busy: boolean, onclick: () => void, tone: 'primary' | 'danger' = 'primary')}
	<div class="submit-row">
		<p class="min-h-5 text-xs" class:text-muted-foreground={!error} class:text-warning={!!error}>
			{error || 'Ready to post. This is recorded in the audit trail.'}
		</p>
		<Button
			class={tone === 'danger' ? 'btn-danger h-11 min-w-44 gap-2' : 'btn-soothe h-11 min-w-44 gap-2'}
			disabled={!!error || busy}
			{onclick}
		>
			{#if busy}<Loader2 class="h-4 w-4 animate-spin" />{/if}
			{label}
		</Button>
	</div>
{/snippet}

{#snippet noProduct()}
	<div class="empty">
		<Package class="h-6 w-6" />
		<p class="font-medium text-foreground">Pick a product to start</p>
		<p>Choose or scan a product in the panel on the left. Every task here acts on it.</p>
	</div>
{/snippet}

<div class="mx-auto w-full max-w-7xl px-4 py-8 sm:px-6 lg:px-8 lg:py-10">
	<header class="flex flex-wrap items-end justify-between gap-4" data-animate="fade-up">
		<div>
			<p class="overline flex items-center gap-2">
				<span class="inline-flex rounded-md bg-primary/10 p-1.5 text-primary"><Activity class="h-3.5 w-3.5" /></span>
				Inventory control
			</p>
			<h1 class="page-title mt-1">Operations</h1>
			<p class="page-sub mt-1 max-w-2xl">
				Pick a product once, then adjust, receive, transfer, split, count or label it, with a live preview before anything posts.
			</p>
		</div>
		<Button class="btn-soothe h-11 gap-2" onclick={() => openScanner('product')}>
			<Camera class="h-4 w-4" />
			Scan product
		</Button>
	</header>

	<div class="mt-7 grid items-start gap-5 lg:grid-cols-[minmax(0,5fr)_minmax(0,7fr)]">
		<!-- ── Product lens ─────────────────────────────────────────────── -->
		<aside class="panel overflow-hidden lg:sticky lg:top-24" aria-label="Selected product">
			<div class="space-y-3 border-b border-border/70 p-5">
				<Label class="field-label">Product</Label>
				<div class="flex gap-2">
					<div class="picker min-w-0 flex-1">
						<ProductSelector
							bind:value={productId}
							placeholder="Search by name or SKU…"
							className="h-11 w-full"
							onSelect={selectProduct}
						/>
					</div>
					<Button variant="outline" class="h-11 w-11 shrink-0 p-0" aria-label="Scan product barcode" onclick={() => openScanner('product')}>
						<ScanLine class="h-4 w-4" />
					</Button>
				</div>
				{#if locations.length > 0}
					<div class="flex items-center gap-2">
						<MapPin class="h-4 w-4 shrink-0 text-muted-foreground" />
						<div class="min-w-0 flex-1">
							<Select bind:value={lensLocationId} options={lensLocationOptions} placeholder="All locations" style="h-10" />
						</div>
					</div>
				{/if}
			</div>

			{#if !product}
				<div class="empty py-14">
					<Search class="h-6 w-6" />
					<p class="font-medium text-foreground">No product selected</p>
					<p>Search above or scan a barcode to see live stock, batches and expiry.</p>
				</div>
			{:else}
				<div class="p-5">
					<div class="flex items-start justify-between gap-3">
						<div class="min-w-0">
							<p class="truncate text-base font-semibold text-foreground">{product.Name}</p>
							<p class="num-mono mt-0.5 text-xs text-muted-foreground">{product.SKU}</p>
						</div>
						<Button variant="ghost" class="h-9 w-9 shrink-0 p-0" aria-label="Refresh stock" onclick={() => loadStock(false)} disabled={stockLoading}>
							<RefreshCw class="h-4 w-4 {stockLoading ? 'animate-spin' : ''}" />
						</Button>
					</div>

					<div class="mt-4 grid grid-cols-2 gap-2 sm:grid-cols-3">
						<div class="stat col-span-2 sm:col-span-1">
							<span class="stat-label">On hand</span>
							{#if stockLoading && !stock}
								<span class="skeleton h-7 w-16"></span>
							{:else}
								<span class="stat-value num-mono text-primary">{fmtQty(onHand)}</span>
							{/if}
							<span class="stat-sub">{unitSymbol}{lensLocationId ? ` · ${locationName(lensLocationId)}` : ''}</span>
						</div>
						<div class="stat">
							<span class="stat-label">Batches</span>
							<span class="stat-value num-mono">{sortedBatches.length}</span>
							<span class="stat-sub">active</span>
						</div>
						<div class="stat">
							<span class="stat-label">Expiring</span>
							<span class="stat-value num-mono" class:text-warning={expiringCount > 0}>{expiringCount}</span>
							<span class="stat-sub">≤ 30 days</span>
						</div>
					</div>

					<div class="mt-5 flex items-center justify-between">
						<p class="overline flex items-center gap-1.5"><Layers class="h-3.5 w-3.5" /> Batches · earliest expiry first</p>
					</div>
					<div class="custom-scrollbar mt-2 max-h-80 overflow-y-auto">
						{#if stockLoading && !stock}
							{#each [0, 1, 2] as i (i)}<div class="skeleton mb-2 h-14 w-full"></div>{/each}
						{:else if sortedBatches.length === 0}
							<div class="empty py-8">
								<Layers class="h-5 w-5" />
								<p>No batches here yet. Use <strong>Receive</strong> to post the first one.</p>
							</div>
						{:else}
							<ul class="space-y-2">
								{#each sortedBatches as batch (batch.ID)}
									{@const exp = expiryState(batch.ExpiryDate)}
									<li class="batch" class:batch-active={split.batchId === String(batch.ID) && activeTask === 'split'}>
										<div class="min-w-0">
											<p class="num-mono truncate text-sm font-medium text-foreground">{batch.BatchNumber}</p>
											<span class="mt-1 inline-flex items-center gap-1 text-xs tone-{exp.tone}">
												<CalendarClock class="h-3 w-3" />{exp.label}
											</span>
										</div>
										<div class="flex items-center gap-2">
											<span class="num-mono text-sm font-semibold text-foreground">{fmtQty(batch.Quantity)}</span>
											{#if canWriteInventory}
												<Button variant="ghost" class="h-8 gap-1 px-2 text-xs" aria-label="Split batch {batch.BatchNumber}" onclick={() => startSplit(batch)}>
													<Scissors class="h-3.5 w-3.5" /> Split
												</Button>
											{/if}
										</div>
									</li>
								{/each}
							</ul>
						{/if}
					</div>
				</div>
			{/if}
		</aside>

		<!-- ── Task workspace ───────────────────────────────────────────── -->
		<section class="panel overflow-hidden">
			<div class="tabs custom-scrollbar" role="tablist" aria-label="Operations tasks">
				{#each tasks as task (task.id)}
					<button
						type="button"
						role="tab"
						id="tab-{task.id}"
						aria-selected={activeTask === task.id}
						aria-controls="panel-{task.id}"
						class="tab"
						class:tab-active={activeTask === task.id}
						onclick={() => (activeTask = task.id)}
					>
						<task.icon class="h-4 w-4" />
						<span>{task.label}</span>
					</button>
				{/each}
			</div>

			<div class="p-5 sm:p-6" role="tabpanel" id="panel-{activeTask}" aria-labelledby="tab-{activeTask}">
				{#if activeTask === 'adjust'}
					<div class="task-head">
						<h2 class="section-title">Adjust stock</h2>
						<p>Correct on-hand quantity with a reason code. Write-offs post to the matching ledger account.</p>
					</div>
					{#if !product}{@render noProduct()}{:else}
						<div class="space-y-5">
							<div class="seg" role="radiogroup" aria-label="Direction">
								<button type="button" role="radio" aria-checked={adjust.type === 'STOCK_IN'} class="seg-btn" class:seg-in={adjust.type === 'STOCK_IN'} onclick={() => (adjust.type = 'STOCK_IN')}>
									<ArrowDownToLine class="h-4 w-4" /> Stock in
								</button>
								<button type="button" role="radio" aria-checked={adjust.type === 'STOCK_OUT'} class="seg-btn" class:seg-out={adjust.type === 'STOCK_OUT'} onclick={() => (adjust.type = 'STOCK_OUT')}>
									<ArrowUpFromLine class="h-4 w-4" /> Stock out
								</button>
							</div>
							<div class="grid gap-4 sm:grid-cols-2">
								{@render qtyField('adj-qty', 'Quantity', { get: () => adjust.quantity, set: (v) => (adjust.quantity = v) })}
								<div>
									<Label class="field-label">Reason</Label>
									<Select bind:value={adjust.reasonCode} options={adjustReasons} style="h-11" />
								</div>
							</div>
							<div>
								<Label for="adj-notes" class="field-label">Note <span class="font-normal text-muted-foreground">(optional)</span></Label>
								<Input id="adj-notes" placeholder="e.g. Recount after delivery check" bind:value={adjust.notes} class="h-11" />
							</div>
							{@render preview(onHand, adjustAfter, adjustQty > 0)}
							{@render submitRow(
								adjustQty > 0 ? `${adjust.type === 'STOCK_IN' ? 'Add' : 'Remove'} ${fmtQty(adjustQty)} ${unitSymbol}` : 'Apply adjustment',
								adjustError,
								adjustBusy,
								submitAdjust,
								adjust.type === 'STOCK_OUT' ? 'danger' : 'primary'
							)}
						</div>
					{/if}
				{:else if activeTask === 'receive'}
					<div class="task-head">
						<h2 class="section-title">Receive a batch</h2>
						<p>Post new or existing shop stock as a traceable batch. It is valued into inventory and the ledger.</p>
					</div>
					{#if !product}{@render noProduct()}{:else}
						<div class="space-y-5">
							<div class="grid gap-4 sm:grid-cols-2">
								{@render qtyField('rcv-qty', 'Quantity received', { get: () => receive.quantity, set: (v) => (receive.quantity = v) })}
								<div>
									<Label for="rcv-batch" class="field-label">Batch number</Label>
									<div class="flex gap-2">
										<Input id="rcv-batch" bind:value={receive.batchNumber} class="num-mono h-11 flex-1" />
										<Button variant="outline" class="h-11 w-11 shrink-0 p-0" aria-label="Generate batch number" onclick={() => (receive.batchNumber = suggestBatchNumber())}>
											<Wand2 class="h-4 w-4" />
										</Button>
									</div>
								</div>
							</div>
							<div>
								<p class="field-label">Funding source</p>
								<div class="grid gap-2 sm:grid-cols-2" role="radiogroup" aria-label="Funding source">
									<button type="button" role="radio" aria-checked={receive.fundingSource === 'adjustment'} class="choice" class:choice-on={receive.fundingSource === 'adjustment'} onclick={() => (receive.fundingSource = 'adjustment')}>
										<span class="font-medium text-foreground">New stock</span>
										<span>Posted as a general inventory adjustment</span>
									</button>
									<button type="button" role="radio" aria-checked={receive.fundingSource === 'opening_balance'} class="choice" class:choice-on={receive.fundingSource === 'opening_balance'} onclick={() => (receive.fundingSource = 'opening_balance')}>
										<span class="font-medium text-foreground">Opening stock</span>
										<span>Existing shelf stock · 3200 Opening Equity</span>
									</button>
								</div>
							</div>
							<div class="sm:max-w-xs">
								<Label for="rcv-exp" class="field-label">Expiry date <span class="font-normal text-muted-foreground">(optional)</span></Label>
								<Input id="rcv-exp" type="date" bind:value={receive.expiryDate} class="num-mono h-11" />
							</div>
							{@render preview(onHand, onHand + receiveQty, receiveQty > 0)}
							{@render submitRow(receiveQty > 0 ? `Receive ${fmtQty(receiveQty)} ${unitSymbol}` : 'Receive batch', receiveError, receiveBusy, submitReceive)}
						</div>
					{/if}
				{:else if activeTask === 'transfer'}
					<div class="task-head">
						<h2 class="section-title">Transfer between locations</h2>
						<p>Move stock from one branch or store room to another.</p>
					</div>
					{#if !product}{@render noProduct()}{:else if locations.length < 2}
						<div class="empty">
							<MapPin class="h-6 w-6" />
							<p class="font-medium text-foreground">You need at least two locations</p>
							<p>Add branches or store rooms in Catalog → Locations, then come back to transfer stock.</p>
							<Button variant="outline" class="mt-2" onclick={() => goto('/catalog')}>Open Catalog</Button>
						</div>
					{:else}
						<div class="space-y-5">
							<div class="grid items-end gap-3 sm:grid-cols-[minmax(0,1fr)_auto_minmax(0,1fr)]">
								<div>
									<Label class="field-label">From</Label>
									<Select bind:value={transfer.sourceLocationId} options={locationOptions} placeholder="Source location" style="h-11" />
								</div>
								<Button variant="outline" class="h-11 w-11 justify-self-center p-0" aria-label="Swap locations" onclick={swapLocations}>
									<ArrowRightLeft class="h-4 w-4" />
								</Button>
								<div>
									<Label class="field-label">To</Label>
									<Select bind:value={transfer.destLocationId} options={locationOptions} placeholder="Destination" style="h-11" />
								</div>
							</div>
							<div class="sm:max-w-sm">
								{@render qtyField('trf-qty', 'Quantity to move', { get: () => transfer.quantity, set: (v) => (transfer.quantity = v) })}
							</div>
							{#if !transferError}
								<div class="preview">
									<span class="preview-label">Route</span>
									<span class="font-medium text-foreground">{locationName(transfer.sourceLocationId)}</span>
									<ArrowRight class="h-3.5 w-3.5 text-muted-foreground" />
									<span class="font-medium text-foreground">{locationName(transfer.destLocationId)}</span>
									<span class="ml-auto num-mono text-muted-foreground">{fmtQty(transferQty)} {unitSymbol}</span>
								</div>
							{/if}
							{@render submitRow(transferQty > 0 ? `Transfer ${fmtQty(transferQty)} ${unitSymbol}` : 'Create transfer', transferError, transferBusy, submitTransfer)}
						</div>
					{/if}
				{:else if activeTask === 'split'}
					<div class="task-head">
						<h2 class="section-title">Split a batch</h2>
						<p>Cut a spool, coil or bulk pack into a new traceable batch. Total stock stays the same.</p>
					</div>
					{#if !product}{@render noProduct()}{:else if sortedBatches.length === 0}
						<div class="empty">
							<Layers class="h-6 w-6" />
							<p class="font-medium text-foreground">No batches to split</p>
							<p>This product has no batches at the selected location.</p>
						</div>
					{:else}
						<div class="space-y-5">
							<div class="grid gap-4 sm:grid-cols-2">
								<div>
									<Label class="field-label">Source batch</Label>
									<Select bind:value={split.batchId} options={splitOptions} placeholder="Choose a batch" style="h-11" />
								</div>
								{@render qtyField('split-qty', 'Quantity to cut', { get: () => split.quantity, set: (v) => (split.quantity = v) }, splitSource ? `Up to ${fmtQty(splitSource.Quantity)} available` : undefined)}
							</div>
							<div class="grid gap-4 sm:grid-cols-2">
								<div>
									<Label for="split-no" class="field-label">New batch number</Label>
									<Input id="split-no" bind:value={split.batchNumber} class="num-mono h-11" placeholder="e.g. B-2611-R1" />
								</div>
								<div>
									<Label for="split-reason" class="field-label">Reason <span class="font-normal text-muted-foreground">(optional)</span></Label>
									<Input id="split-reason" bind:value={split.reason} class="h-11" placeholder="Cut length, remnant…" />
								</div>
							</div>
							{#if splitSource && splitQty > 0 && splitQty < splitSource.Quantity}
								<div class="preview">
									<span class="preview-label">Result</span>
									<span class="num-mono">{splitSource.BatchNumber}</span>
									<span class="num-mono font-semibold">{fmtQty(splitSource.Quantity - splitQty)}</span>
									<span class="text-muted-foreground">+</span>
									<span class="num-mono">{split.batchNumber || 'new'}</span>
									<span class="num-mono font-semibold text-primary">{fmtQty(splitQty)}</span>
								</div>
							{/if}
							{@render submitRow(splitQty > 0 ? `Split off ${fmtQty(splitQty)} ${unitSymbol}` : 'Create split', splitError, splitBusy, submitSplit)}
						</div>
					{/if}
				{:else if activeTask === 'count'}
					<div class="task-head">
						<h2 class="section-title">Cycle count</h2>
						<p>Snapshot a location, record what is physically on the shelf, then post the variance.</p>
					</div>
					<div class="space-y-5">
						{#if locations.length === 0}
							<div class="empty">
								<MapPin class="h-6 w-6" />
								<p class="font-medium text-foreground">No locations yet</p>
								<p>Counts run per location. Add one in Catalog → Locations.</p>
							</div>
						{:else}
							<div class="grid items-end gap-3 sm:grid-cols-[minmax(0,1fr)_minmax(0,1fr)_auto]">
								<div>
									<Label class="field-label">Location</Label>
									<Select bind:value={countForm.locationId} options={locationOptions} placeholder="Choose location" style="h-11" />
								</div>
								<div>
									<Label for="count-notes" class="field-label">Note <span class="font-normal text-muted-foreground">(optional)</span></Label>
									<Input id="count-notes" placeholder="e.g. Month-end count" bind:value={countForm.notes} class="h-11" />
								</div>
								<Button class="btn-soothe h-11 gap-2" disabled={countBusy || !countForm.locationId} onclick={createCount}>
									<ClipboardCheck class="h-4 w-4" /> Start count
								</Button>
							</div>
						{/if}

						{#if stocktakes.length > 0}
							<div>
								<p class="overline mb-2">Recent counts</p>
								<div class="flex flex-wrap gap-2">
									{#each stocktakes.slice(0, 8) as item (item.ID)}
										<button type="button" class="count-chip" class:count-chip-on={activeCount?.ID === item.ID} onclick={() => openCount(item.ID)}>
											<span class="num-mono">{item.Reference}</span>
											<span class={statusTone(item.Status)}>{item.Status}</span>
										</button>
									{/each}
								</div>
							</div>
						{/if}

						{#if activeCount}
							<div class="overflow-hidden rounded-[var(--radius-lg)] ring-1 ring-border">
								<div class="flex flex-wrap items-center justify-between gap-2 border-b border-border/70 bg-muted/40 px-4 py-3">
									<div class="flex items-center gap-2">
										<span class="num-mono text-sm font-semibold text-foreground">{activeCount.Reference}</span>
										<span class={statusTone(activeCount.Status)}>{activeCount.Status}</span>
									</div>
									<span class="text-xs text-muted-foreground">
										{countLines.length} lines · <span class:text-warning={varianceLines > 0}>{varianceLines} with variance</span>
									</span>
								</div>
								{#if countLines.length === 0}
									<div class="empty py-8"><p>Nothing in stock at this location to count.</p></div>
								{:else}
									<div class="custom-scrollbar max-h-80 overflow-auto">
										<table class="ledger-table w-full">
											<thead>
												<tr><th>Batch</th><th class="text-right">System</th><th class="w-32 text-right">Counted</th><th class="text-right">Variance</th></tr>
											</thead>
											<tbody>
												{#each countLines as line (line.ID)}
													{@const v = countVariance(line)}
													<tr>
														<td>
															<span class="num-mono text-foreground">{line.BatchNumber || '—'}</span>
															<span class="block text-xs text-muted-foreground">Product #{line.ProductID}</span>
														</td>
														<td class="col-num">{fmtQty(line.SystemQuantity)}</td>
														<td class="text-right">
															<input
																type="number"
																min="0"
																step="any"
																aria-label="Counted quantity for {line.BatchNumber || `product ${line.ProductID}`}"
																class="count-input num-mono"
																disabled={!countEditable}
																value={counts[line.ID] ?? line.SystemQuantity}
																oninput={(e) => (counts[line.ID] = (e.target as HTMLInputElement).value)}
															/>
														</td>
														<td class="col-num font-semibold" class:text-success={v > 0} class:text-danger={v < 0}>
															{v > 0 ? '+' : ''}{fmtQty(v)}
														</td>
													</tr>
												{/each}
											</tbody>
										</table>
									</div>
								{/if}
								{#if countEditable}
									<div class="flex flex-wrap items-center justify-end gap-2 border-t border-border/70 px-4 py-3">
										{#if confirmFinalize}
											<span class="mr-auto flex items-center gap-1.5 text-xs text-warning">
												<ShieldAlert class="h-3.5 w-3.5" /> Finalizing posts {varianceLines} variance line{varianceLines === 1 ? '' : 's'} and cannot be undone.
											</span>
										{/if}
										<Button variant="outline" class="h-10" disabled={countBusy} onclick={saveCounts}>Save counts</Button>
										<Button class={confirmFinalize ? 'btn-danger h-10' : 'btn-soothe h-10'} disabled={countBusy} onclick={finalizeCount}>
											{confirmFinalize ? 'Confirm & post variance' : 'Finalize count'}
										</Button>
									</div>
								{/if}
							</div>
						{:else if stocktakes.length === 0 && locations.length > 0}
							<div class="empty py-8">
								<ClipboardCheck class="h-6 w-6" />
								<p>No counts yet. Start one to snapshot a location.</p>
							</div>
						{/if}
					</div>
				{:else if activeTask === 'labels'}
					<div class="task-head">
						<h2 class="section-title">Labels & barcode lookup</h2>
						<p>Resolve any barcode or SKU, then print a Code 128 or QR label.</p>
					</div>
					<div class="space-y-5">
						<div>
							<Label for="label-code" class="field-label">Barcode or SKU</Label>
							<div class="flex gap-2">
								<Input
									id="label-code"
									placeholder={$t('operations.barcode.input_placeholder')}
									bind:value={labels.value}
									class="num-mono h-11 flex-1"
									onkeydown={(e) => e.key === 'Enter' && lookupCode()}
								/>
								<Button variant="outline" class="h-11 w-11 shrink-0 p-0" aria-label="Scan barcode for lookup" onclick={() => openScanner('labels')}>
									<Camera class="h-4 w-4" />
								</Button>
								<Button variant="secondary" class="h-11 gap-2" disabled={labels.busy} onclick={lookupCode}>
									<Search class="h-4 w-4" /> Look up
								</Button>
							</div>
						</div>

						{#if labels.result}
							<div class="flex items-center justify-between gap-3 rounded-[var(--radius-md)] bg-muted/40 p-4 ring-1 ring-border/70">
								<div class="min-w-0">
									<p class="truncate font-semibold text-foreground">{labels.result.Name}</p>
									<p class="num-mono text-xs text-muted-foreground">SKU {labels.result.SKU}{labels.result.BarcodeUPC ? ` · UPC ${labels.result.BarcodeUPC}` : ''}</p>
									{#if labels.unit}
										<span class="badge-info mt-2 inline-block">
											{labels.unit.Unit?.Name ?? labels.unit.Unit?.Symbol ?? 'Selling unit'} · ×{labels.unit.Factor}
										</span>
									{/if}
								</div>
								{#if String(labels.result.ID) !== productId}
									<Button variant="outline" class="h-9 shrink-0 text-xs" onclick={() => labels.result && selectProduct(labels.result)}>Use product</Button>
								{/if}
							</div>
						{/if}

						<div class="flex flex-wrap gap-2">
							<Button class="btn-soothe h-11 gap-2" disabled={labels.busy} onclick={() => generateLabel('code128')}>
								<Barcode class="h-4 w-4" /> Code 128 label
							</Button>
							<Button variant="outline" class="h-11 gap-2" disabled={labels.busy} onclick={() => generateLabel('qr')}>
								<QrCode class="h-4 w-4" /> QR label
							</Button>
						</div>

						{#if labels.image}
							<div class="label-preview">
								<img src={labels.image} alt={$t('operations.barcode.preview_alt')} class="max-h-48" />
								<div class="flex gap-2">
									<a class="inline-flex h-10 items-center gap-2 rounded-md px-4 text-sm font-medium ring-1 ring-border hover:bg-muted" href={labels.image} download="{labels.result?.SKU || 'label'}-{labels.format}.png">
										<Download class="h-4 w-4" /> Download
									</a>
									<Button variant="outline" class="h-10 gap-2" onclick={printLabel}><Printer class="h-4 w-4" /> Print</Button>
								</div>
							</div>
						{/if}
					</div>
				{/if}
			</div>
		</section>
	</div>
</div>

<CameraScanner
	bind:open={scannerOpen}
	continuous={false}
	title={scanTarget === 'labels' ? 'Scan a barcode to look up' : 'Scan a product'}
	onscan={(code) => void handleCameraScan(code)}
/>

<style>
	.tabs {
		display: grid;
		grid-auto-flow: column;
		grid-auto-columns: minmax(max-content, 1fr);
		gap: 0.25rem;
		overflow-x: auto;
		padding: 0.5rem;
		border-bottom: 1px solid hsl(var(--border) / 0.7);
		background: hsl(var(--muted) / 0.35);
	}
	.tab {
		display: inline-flex;
		align-items: center;
		justify-content: center;
		gap: 0.375rem;
		height: 2.5rem;
		padding: 0 0.625rem;
		border-radius: var(--radius-md);
		font-size: 0.8125rem;
		font-weight: 500;
		color: hsl(var(--muted-foreground));
		transition: background-color 160ms ease-out, color 160ms ease-out, box-shadow 160ms ease-out;
	}
	.picker :global(button[role='combobox']) {
		width: 100%;
	}
	.tab:hover {
		color: hsl(var(--foreground));
		background: hsl(var(--card) / 0.7);
	}
	.tab-active {
		color: hsl(var(--primary));
		background: hsl(var(--card));
		box-shadow: var(--shadow-xs), 0 0 0 1px hsl(var(--border));
	}
	.task-head {
		margin-bottom: 1.25rem;
	}
	.task-head p {
		margin-top: 0.25rem;
		font-size: 0.875rem;
		color: hsl(var(--muted-foreground));
	}

	.stat {
		display: flex;
		flex-direction: column;
		gap: 0.125rem;
		padding: 0.75rem;
		border-radius: var(--radius-md);
		background: hsl(var(--muted) / 0.45);
		box-shadow: inset 0 0 0 1px hsl(var(--border) / 0.6);
	}
	.stat-label {
		font-size: 0.6875rem;
		font-weight: 600;
		letter-spacing: 0.06em;
		text-transform: uppercase;
		color: hsl(var(--muted-foreground));
	}
	.stat-value {
		font-size: 1.5rem;
		font-weight: 600;
		line-height: 1.2;
		color: hsl(var(--foreground));
	}
	.stat-value.text-primary {
		color: hsl(var(--primary));
	}
	.stat-sub {
		font-size: 0.75rem;
		color: hsl(var(--muted-foreground));
	}

	.batch {
		display: flex;
		align-items: center;
		justify-content: space-between;
		gap: 0.75rem;
		padding: 0.625rem 0.75rem;
		border-radius: var(--radius-md);
		box-shadow: inset 0 0 0 1px hsl(var(--border) / 0.8);
		transition: box-shadow 160ms ease-out, background-color 160ms ease-out;
	}
	.batch > div:first-child {
		flex: 1;
		min-width: 0;
	}
	.batch:hover {
		background: hsl(var(--muted) / 0.35);
	}
	.batch-active {
		background: hsl(var(--primary) / 0.06);
		box-shadow: inset 0 0 0 1.5px hsl(var(--primary) / 0.55);
	}
	.tone-danger {
		color: hsl(var(--danger));
	}
	.tone-warning {
		color: hsl(var(--warning));
	}
	.tone-success {
		color: hsl(var(--success));
	}
	.tone-neutral {
		color: hsl(var(--muted-foreground));
	}

	.seg {
		display: grid;
		grid-template-columns: 1fr 1fr;
		gap: 0.25rem;
		padding: 0.25rem;
		border-radius: var(--radius-lg);
		background: hsl(var(--muted) / 0.6);
	}
	.seg-btn {
		display: inline-flex;
		align-items: center;
		justify-content: center;
		gap: 0.5rem;
		height: 2.75rem;
		border-radius: var(--radius-md);
		font-size: 0.875rem;
		font-weight: 600;
		color: hsl(var(--muted-foreground));
		transition: background-color 160ms ease-out, color 160ms ease-out, box-shadow 160ms ease-out;
	}
	.seg-in {
		background: hsl(var(--card));
		color: hsl(var(--success));
		box-shadow: var(--shadow-xs), inset 0 0 0 1px hsl(var(--success) / 0.35);
	}
	.seg-out {
		background: hsl(var(--card));
		color: hsl(var(--danger));
		box-shadow: var(--shadow-xs), inset 0 0 0 1px hsl(var(--danger) / 0.35);
	}

	.qty-field {
		display: flex;
		align-items: center;
		height: 2.75rem;
		border-radius: var(--radius-md);
		background: hsl(var(--card));
		box-shadow: inset 0 0 0 1px hsl(var(--input));
		transition: box-shadow 160ms ease-out;
	}
	.qty-field:focus-within {
		box-shadow: inset 0 0 0 1px hsl(var(--ring)), 0 0 0 3px hsl(var(--ring) / 0.15);
	}
	.qty-step {
		display: grid;
		place-items: center;
		width: 2.75rem;
		height: 100%;
		flex: none;
		color: hsl(var(--muted-foreground));
		border-radius: var(--radius-md);
	}
	.qty-step:hover {
		color: hsl(var(--foreground));
		background: hsl(var(--muted) / 0.6);
	}
	.qty-input {
		min-width: 0;
		flex: 1;
		height: 100%;
		background: transparent;
		text-align: center;
		font-size: 1rem;
		font-weight: 600;
		color: hsl(var(--foreground));
		outline: none;
		appearance: textfield;
		-moz-appearance: textfield;
	}
	.qty-input::-webkit-outer-spin-button,
	.qty-input::-webkit-inner-spin-button {
		-webkit-appearance: none;
		margin: 0;
	}
	.qty-unit {
		padding-right: 0.25rem;
		font-size: 0.75rem;
		color: hsl(var(--muted-foreground));
	}

	.choice {
		display: flex;
		flex-direction: column;
		align-items: flex-start;
		gap: 0.125rem;
		padding: 0.75rem 0.875rem;
		border-radius: var(--radius-md);
		text-align: left;
		font-size: 0.75rem;
		color: hsl(var(--muted-foreground));
		box-shadow: inset 0 0 0 1px hsl(var(--border));
		transition: box-shadow 160ms ease-out, background-color 160ms ease-out;
	}
	.choice:hover {
		background: hsl(var(--muted) / 0.35);
	}
	.choice span:first-child {
		font-size: 0.875rem;
	}
	.choice-on {
		background: hsl(var(--primary) / 0.05);
		box-shadow: inset 0 0 0 1.5px hsl(var(--primary) / 0.6);
	}

	.preview {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: 0.5rem;
		padding: 0.75rem 0.875rem;
		border-radius: var(--radius-md);
		background: hsl(var(--muted) / 0.45);
		font-size: 0.875rem;
	}
	.preview-label {
		margin-right: 0.25rem;
		font-size: 0.6875rem;
		font-weight: 600;
		letter-spacing: 0.06em;
		text-transform: uppercase;
		color: hsl(var(--muted-foreground));
	}

	.submit-row {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		justify-content: space-between;
		gap: 0.75rem;
		padding-top: 1rem;
		border-top: 1px solid hsl(var(--border) / 0.7);
	}
	:global(.btn-danger) {
		background: hsl(var(--danger));
		color: hsl(var(--destructive-foreground));
	}
	:global(.btn-danger:hover:not(:disabled)) {
		background: hsl(var(--danger) / 0.9);
	}

	.empty {
		display: flex;
		flex-direction: column;
		align-items: center;
		gap: 0.375rem;
		padding: 2.5rem 1.5rem;
		text-align: center;
		font-size: 0.875rem;
		color: hsl(var(--muted-foreground));
	}
	.empty > :global(svg:first-child) {
		margin-bottom: 0.25rem;
		color: hsl(var(--muted-foreground) / 0.8);
	}

	.skeleton {
		display: block;
		border-radius: var(--radius-sm);
		background: hsl(var(--muted));
		animation: pulse 1.6s ease-in-out infinite;
	}
	@keyframes pulse {
		50% {
			opacity: 0.5;
		}
	}

	.count-chip {
		display: inline-flex;
		align-items: center;
		gap: 0.5rem;
		height: 2.25rem;
		padding: 0 0.625rem;
		border-radius: var(--radius-md);
		font-size: 0.75rem;
		box-shadow: inset 0 0 0 1px hsl(var(--border));
		transition: background-color 160ms ease-out, box-shadow 160ms ease-out;
	}
	.count-chip:hover {
		background: hsl(var(--muted) / 0.5);
	}
	.count-chip-on {
		box-shadow: inset 0 0 0 1.5px hsl(var(--primary) / 0.6);
	}
	.count-input {
		width: 6.5rem;
		height: 2.25rem;
		padding: 0 0.5rem;
		border-radius: var(--radius-sm);
		text-align: right;
		background: hsl(var(--card));
		box-shadow: inset 0 0 0 1px hsl(var(--input));
	}
	.count-input:focus {
		outline: none;
		box-shadow: inset 0 0 0 1px hsl(var(--ring)), 0 0 0 3px hsl(var(--ring) / 0.15);
	}
	.count-input:disabled {
		opacity: 0.6;
	}

	.label-preview {
		display: flex;
		flex-direction: column;
		align-items: center;
		gap: 1rem;
		padding: 1.5rem;
		border-radius: var(--radius-lg);
		background: hsl(var(--card));
		box-shadow: inset 0 0 0 1px hsl(var(--border));
	}

	button:focus-visible,
	a:focus-visible {
		outline: 2px solid hsl(var(--ring));
		outline-offset: 2px;
	}

	@media (prefers-reduced-motion: reduce) {
		.skeleton {
			animation: none;
		}
		.tab,
		.seg-btn,
		.batch,
		.choice,
		.count-chip {
			transition: none;
		}
	}
</style>
