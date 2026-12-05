<script lang="ts">
	import { DateInput } from '$lib/components/ui/date-input';
	import { onMount } from 'svelte';
	import { page } from '$app/stores';
	import { goto } from '$app/navigation';
	import api from '$lib/api';
	import { productsApi, inventoryApi, barcodeApi, locationsApi, unitsApi } from '$lib/api/resources';
	import { invalidateCache } from '$lib/cache';
	import { auth } from '$lib/stores/auth';
	import { cn } from '$lib/utils';
	import { toast } from 'svelte-sonner';
	import { Input } from '$lib/components/ui/input';
	import { Button } from '$lib/components/ui/button';
	import { Label } from '$lib/components/ui/label';
	import { Select } from '$lib/components/ui/select';
	import ProductSelector from '$lib/components/ui/product-selector.svelte';
	import CameraScanner from '$lib/components/ui/camera-scanner.svelte';
	import TimeAgo from '$lib/components/ui/time-ago.svelte';
	import OperationsOverview from './components/OperationsOverview.svelte';
	import BatchExplorer from './components/BatchExplorer.svelte';
	import CycleCountView from './components/CycleCountView.svelte';
	import LabelsStudio from './components/LabelsStudio.svelte';
	import {
		expiryState,
		fmtQty,
		movementBadge,
		reasonLabel,
		type MovementRow,
		type OperationTaskId
	} from './components/types';
	import type { Batch, Location, Product, ProductUnit } from '$lib/types';
	import { t } from '$lib/i18n';
	import {
		Activity,
		ArrowDownToLine,
		ArrowRight,
		ArrowRightLeft,
		ArrowUpFromLine,
		Barcode,
		Boxes,
		CalendarClock,
		Camera,
		ClipboardCheck,
		ExternalLink,
		History,
		Layers,
		LayoutDashboard,
		Loader2,
		MapPin,
		Minus,
		Package,
		PackagePlus,
		Plus,
		RefreshCw,
		ScanLine,
		Scissors,
		Wand2
	} from 'lucide-svelte';

	$effect(() => {
		if (!auth.hasPermission('inventory.view')) {
			toast.error($t('operations.toasts.access_denied'), {
				description: $t('operations.toasts.access_denied_desc')
			});
			goto('/');
		}
	});

	const canWriteProducts = $derived(auth.hasPermission('products.write'));
	const canWriteInventory = $derived(auth.hasPermission('inventory.write'));

	const validTasks = new Set<OperationTaskId>([
		'overview',
		'batches',
		'adjust',
		'receive',
		'transfer',
		'split',
		'count',
		'labels'
	]);

	const taskMeta: Record<
		OperationTaskId,
		{ label: string; subtitle: string; icon: typeof Activity }
	> = {
		overview: {
			label: 'Operations Overview',
			subtitle: 'Live control tower for active batches, expiry alerts, cycle counts, and stock movements.',
			icon: LayoutDashboard
		},
		batches: {
			label: 'Batches & Lots',
			subtitle: 'Searchable FEFO batch explorer across all products and locations with 1-click actions.',
			icon: Boxes
		},
		adjust: {
			label: 'Adjust Stock',
			subtitle: 'Correct on-hand quantities with audit reason codes and automatic general ledger posting.',
			icon: Activity
		},
		receive: {
			label: 'Receive Batch',
			subtitle: 'Post direct shelf or opening stock as a traceable FIFO/FEFO batch with expiry tracking.',
			icon: PackagePlus
		},
		transfer: {
			label: 'Stock Transfers',
			subtitle: 'Move stock between store rooms or branches while preserving FIFO batch cost.',
			icon: ArrowRightLeft
		},
		split: {
			label: 'Split Batch',
			subtitle: 'Cut a wire coil, spool, or bulk lot into a tracked remnant batch without changing total stock.',
			icon: Scissors
		},
		count: {
			label: 'Cycle Count',
			subtitle: 'Snapshot location batches, run standard or blind physical counts, and post verified variances.',
			icon: ClipboardCheck
		},
		labels: {
			label: 'Labels & Barcodes',
			subtitle: 'Resolve product or selling-unit barcodes and print crisp Code 128 or QR labels.',
			icon: Barcode
		}
	};

	const activeTask = $derived.by<OperationTaskId>(() => {
		const param = ($page.url.searchParams.get('task') || 'overview') as OperationTaskId;
		if (!validTasks.has(param)) return 'overview';
		if ((param === 'adjust' || param === 'receive' || param === 'transfer') && !canWriteProducts) {
			return 'overview';
		}
		if ((param === 'split' || param === 'count') && !canWriteInventory) {
			return 'overview';
		}
		return param;
	});

	const isProductTask = $derived(
		activeTask === 'adjust' ||
			activeTask === 'receive' ||
			activeTask === 'transfer' ||
			activeTask === 'split'
	);
	const meta = $derived(taskMeta[activeTask]);
	const MetaIcon = $derived(meta.icon);

	const initialExpiry = $derived($page.url.searchParams.get('expiry') || '');
	const initialSku = $derived($page.url.searchParams.get('sku') || '');
	const initialCountId = $derived.by(() => {
		const raw = Number($page.url.searchParams.get('countId'));
		return Number.isFinite(raw) && raw > 0 ? raw : null;
	});

	function navigateTask(
		task: OperationTaskId,
		params?: {
			productId?: number;
			batchId?: number;
			expiry?: string;
			sku?: string;
			countId?: number;
		}
	) {
		const qs = new URLSearchParams();
		qs.set('task', task);
		if (params?.productId) qs.set('productId', String(params.productId));
		if (params?.batchId) qs.set('batchId', String(params.batchId));
		if (params?.expiry) qs.set('expiry', params.expiry);
		if (params?.sku) qs.set('sku', params.sku);
		if (params?.countId) qs.set('countId', String(params.countId));
		void goto(`/operations?${qs.toString()}`, { noScroll: true });
	}

	// ── Shared locations & selected product context ────────────────────────
	let locations = $state<Location[]>([]);
	const locationOptions = $derived(locations.map((l) => ({ value: String(l.ID), label: l.Name })));
	const lensLocationOptions = $derived([
		{ value: '', label: 'All locations' },
		...locationOptions
	]);
	const locationName = (id: string | number | undefined) =>
		locations.find((l) => String(l.ID) === String(id))?.Name ?? '—';

	let productId = $state('');
	let product = $state<Product | null>(null);
	let lensLocationId = $state('');
	let stockLoading = $state(false);
	let stock = $state<{ currentQuantity: number; batches: Batch[] } | null>(null);
	let productUnits = $state<ProductUnit[]>([]);
	let productMovements = $state<MovementRow[]>([]);
	let sidePanelTab = $state<'batches' | 'history'>('batches');

	const unitSymbol = $derived(
		(product as (Product & { BaseUnit?: { Symbol?: string }; BaseUnitSymbol?: string }) | null)
			?.BaseUnit?.Symbol ||
			(product as (Product & { BaseUnitSymbol?: string }) | null)?.BaseUnitSymbol ||
			'units'
	);

	const productUnitOptions = $derived([
		{ value: '', label: `Base (${unitSymbol})` },
		...productUnits.map((pu) => ({
			value: String(pu.UnitID),
			label: `${pu.Unit?.Name ?? pu.Unit?.Symbol ?? `Unit #${pu.UnitID}`} · ${Number(pu.Factor.toFixed(6))} ${unitSymbol}`
		}))
	]);

	function resolveSelectedUnit(unitIdStr: string): { factor: number; symbol: string } {
		if (!unitIdStr) return { factor: 1, symbol: unitSymbol };
		const match = productUnits.find((pu) => String(pu.UnitID) === unitIdStr);
		if (!match) return { factor: 1, symbol: unitSymbol };
		return {
			factor: match.Factor > 0 ? match.Factor : 1,
			symbol: match.Unit?.Symbol || match.Unit?.Name || unitSymbol
		};
	}
	const onHand = $derived(stock?.currentQuantity ?? 0);
	const sortedBatches = $derived(
		[...(stock?.batches ?? [])].sort(
			(a, b) => expiryState(a.ExpiryDate).days - expiryState(b.ExpiryDate).days
		)
	);
	const expiringCount = $derived(
		sortedBatches.filter((b) => expiryState(b.ExpiryDate).days <= 30).length
	);

	// Per-location quantity breakdown derived from all batches when lensLocationId is empty
	const stockByLocation = $derived.by(() => {
		const map = new Map<string, number>();
		for (const b of stock?.batches ?? []) {
			const key = String(b.LocationID || 0);
			map.set(key, (map.get(key) ?? 0) + (b.Quantity || 0));
		}
		return map;
	});

	const errMsg = (error: unknown, fallback: string) =>
		(error as { response?: { data?: { error?: string } } })?.response?.data?.error || fallback;

	async function loadProductContext(silent = true) {
		if (!productId) {
			stock = null;
			productMovements = [];
			return;
		}
		stockLoading = true;
		try {
			invalidateCache(`products:stock:${productId}`);
			const [st, mv, pus] = await Promise.all([
				productsApi.stock(Number(productId), {
					locationId: lensLocationId || undefined
				}),
				inventoryApi
					.movements({
						productId: Number(productId),
						locationId: lensLocationId ? Number(lensLocationId) : undefined,
						limit: 20
					})
					.catch(() => ({ movements: [], total: 0 })),
				unitsApi
					.productUnits(Number(productId), { includeCompatible: true })
					.catch(() => [] as ProductUnit[])
			]);
			stock = st;
			productMovements = mv.movements || [];
			productUnits = Array.isArray(pus) ? pus.filter((u) => u.IsActive !== false) : [];
			if (!silent) toast.success('Stock snapshot refreshed');
		} catch (error) {
			stock = null;
			toast.error('Failed to fetch product stock', {
				description: errMsg(error, 'Unable to load stock')
			});
		} finally {
			stockLoading = false;
		}
	}

	function selectProduct(next: Product) {
		product = next;
		productId = String(next.ID);
		split.batchId = '';
		adjust.unitId = '';
		receive.unitId = '';
		transfer.unitId = '';
		void loadProductContext();
	}

	async function selectProductById(id: number, preselectBatchId?: number) {
		if (!id) return;
		if (product && product.ID === id) {
			if (preselectBatchId) split.batchId = String(preselectBatchId);
			return;
		}
		try {
			const fetched = await productsApi.get(id);
			product = fetched;
			productId = String(fetched.ID);
			split.batchId = preselectBatchId ? String(preselectBatchId) : '';
			await loadProductContext();
		} catch {
			// Ignore missing product from stale URL param
		}
	}

	// React to URL deep-link params (?productId=...&batchId=...)
	let lastUrlProductKey = '';
	$effect(() => {
		const pid = Number($page.url.searchParams.get('productId'));
		const bid = Number($page.url.searchParams.get('batchId'));
		const key = `${pid}:${bid}`;
		if (pid > 0 && key !== lastUrlProductKey) {
			lastUrlProductKey = key;
			void selectProductById(pid, bid > 0 ? bid : undefined);
		}
	});

	// Reload stock when location lens changes
	let lastLensLocation = '';
	$effect(() => {
		if (lensLocationId !== lastLensLocation) {
			lastLensLocation = lensLocationId;
			if (productId) void loadProductContext();
		}
	});

	// ── Adjust Stock ───────────────────────────────────────────────────────
	const reasonsIn = [
		{ value: 'MANUAL', label: 'Manual correction', hint: 'Found stock or recount fix' },
		{ value: 'OPENING_STOCK', label: 'Opening stock', hint: 'Pre-system inventory · 3200 Equity' }
	];
	const reasonsOut = [
		{ value: 'MANUAL', label: 'Manual correction', hint: 'General stock reduction' },
		{ value: 'DAMAGED', label: 'Damaged / expired', hint: 'Spoiled or unsellable write-off' },
		{ value: 'SHRINKAGE', label: 'Shrinkage / loss', hint: 'Missing or unverified stock' },
		{ value: 'OWNER_USE', label: 'Owner use', hint: 'Posts to 3100 Owner Drawings' },
		{ value: 'FREE_SAMPLE', label: 'Free sample', hint: 'Posts to 5400 Marketing & Samples' }
	];
	const adjust = $state({
		type: 'STOCK_IN' as 'STOCK_IN' | 'STOCK_OUT',
		quantity: '',
		unitId: '',
		reasonCode: 'MANUAL',
		notes: ''
	});
	const adjustReasons = $derived(adjust.type === 'STOCK_IN' ? reasonsIn : reasonsOut);
	$effect(() => {
		if (!adjustReasons.some((r) => r.value === adjust.reasonCode)) adjust.reasonCode = 'MANUAL';
	});
	const adjustQty = $derived(Number(adjust.quantity));
	const adjustUnit = $derived(resolveSelectedUnit(adjust.unitId));
	const adjustBaseQty = $derived(
		adjustQty > 0 ? Math.round(adjustQty * adjustUnit.factor * 1000000) / 1000000 : 0
	);
	const adjustAfter = $derived(
		adjust.type === 'STOCK_IN' ? onHand + adjustBaseQty : onHand - adjustBaseQty
	);
	const adjustError = $derived(
		!product
			? 'Select a product above first'
			: !(adjustQty > 0)
				? 'Enter a quantity above zero'
				: adjust.type === 'STOCK_OUT' && adjustBaseQty > onHand + 1e-9
					? `Only ${fmtQty(onHand)} ${unitSymbol} on hand (need ${fmtQty(adjustBaseQty)} ${unitSymbol})`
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
				...(adjust.unitId ? { unitId: Number(adjust.unitId) } : {}),
				reasonCode: adjust.reasonCode,
				notes: adjust.notes
			});
			invalidateCache('dashboard:');
			toast.success('Stock adjustment posted', {
				description: `${product?.Name}: ${fmtQty(onHand)} → ${fmtQty(adjustAfter)} ${unitSymbol}`
			});
			adjust.quantity = '';
			adjust.notes = '';
			await loadProductContext();
		} catch (error) {
			toast.error('Stock adjustment failed', {
				description: errMsg(error, 'Unable to apply adjustment')
			});
		} finally {
			adjustBusy = false;
		}
	}

	// ── Receive Batch ──────────────────────────────────────────────────────
	const suggestBatchNumber = () =>
		`B-${new Date().toISOString().slice(2, 10).replace(/-/g, '')}-${Math.random().toString(36).slice(2, 6).toUpperCase()}`;
	const receive = $state({
		quantity: '',
		unitId: '',
		batchNumber: suggestBatchNumber(),
		fundingSource: 'adjustment' as 'adjustment' | 'opening_balance',
		expiryDate: '',
		unitCost: '',
		sellingPrice: '',
		mrp: '',
		serials: ''
	});
	const receiveQty = $derived(Number(receive.quantity));
	const receiveUnit = $derived(resolveSelectedUnit(receive.unitId));
	const receiveBaseQty = $derived(
		receiveQty > 0 ? Math.round(receiveQty * receiveUnit.factor * 1000000) / 1000000 : 0
	);
	const receiveError = $derived(
		!product
			? 'Select a product above first'
			: !(receiveQty > 0)
				? 'Enter a quantity above zero'
				: !receive.batchNumber.trim()
					? 'Batch number is required'
					: ''
	);
	let receiveBusy = $state(false);
	let lastReceivedBatch = $state<string | null>(null);

	async function submitReceive() {
		if (receiveError || receiveBusy) return;
		receiveBusy = true;
		const batchNo = receive.batchNumber.trim();
		try {
			await productsApi.createBatch(Number(productId), {
				quantity: receiveQty,
				...(receive.unitId ? { unitId: Number(receive.unitId) } : {}),
				batchNumber: batchNo,
				fundingSource: receive.fundingSource,
				...(receive.expiryDate ? { expiryDate: new Date(receive.expiryDate).toISOString() } : {}),
				...(Number(receive.unitCost) > 0 ? { unitCost: Number(receive.unitCost) } : {}),
				...(Number(receive.sellingPrice) > 0 ? { sellingPrice: Number(receive.sellingPrice) } : {}),
				...(Number(receive.mrp) > 0 ? { mrp: Number(receive.mrp) } : {}),
				...(receive.serials.trim()
					? { serialNumbers: receive.serials.split(/[\s,;]+/).map((x) => x.trim()).filter(Boolean) }
					: {})
			});
			invalidateCache('dashboard:');
			lastReceivedBatch = batchNo;
			toast.success('Batch received & posted to ledger', {
				description: `${fmtQty(receiveQty)} ${receiveUnit.symbol} (${fmtQty(receiveBaseQty)} ${unitSymbol}) added as batch ${batchNo}`
			});
			receive.quantity = '';
			receive.expiryDate = '';
			receive.unitCost = '';
			receive.sellingPrice = '';
			receive.mrp = '';
			receive.serials = '';
			receive.batchNumber = suggestBatchNumber();
			await loadProductContext();
		} catch (error) {
			toast.error('Failed to receive batch', { description: errMsg(error, 'Request failed') });
		} finally {
			receiveBusy = false;
		}
	}

	// ── Stock Transfers ────────────────────────────────────────────────────
	const transfer = $state({ sourceLocationId: '', destLocationId: '', quantity: '', unitId: '' });
	const transferQty = $derived(Number(transfer.quantity));
	const transferUnit = $derived(resolveSelectedUnit(transfer.unitId));
	const transferBaseQty = $derived(
		transferQty > 0 ? Math.round(transferQty * transferUnit.factor * 1000000) / 1000000 : 0
	);
	const sourceLocQty = $derived(
		transfer.sourceLocationId && !lensLocationId
			? (stockByLocation.get(transfer.sourceLocationId) ?? 0)
			: null
	);
	const destLocQty = $derived(
		transfer.destLocationId && !lensLocationId
			? (stockByLocation.get(transfer.destLocationId) ?? 0)
			: null
	);
	const transferError = $derived(
		!product
			? 'Select a product above first'
			: !transfer.sourceLocationId || !transfer.destLocationId
				? 'Select both source and destination locations'
				: transfer.sourceLocationId === transfer.destLocationId
					? 'Source and destination locations must differ'
					: !(transferQty > 0)
						? 'Enter a quantity above zero'
						: sourceLocQty !== null && transferBaseQty > sourceLocQty + 1e-9
							? `Only ${fmtQty(sourceLocQty)} ${unitSymbol} available at ${locationName(transfer.sourceLocationId)} (need ${fmtQty(transferBaseQty)} ${unitSymbol})`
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
				quantity: transferQty,
				...(transfer.unitId ? { unitId: Number(transfer.unitId) } : {})
			});
			toast.success('Stock transfer completed', {
				description: `${fmtQty(transferQty)} ${transferUnit.symbol} (${fmtQty(transferBaseQty)} ${unitSymbol}) moved ${locationName(transfer.sourceLocationId)} → ${locationName(transfer.destLocationId)}`
			});
			transfer.quantity = '';
			await loadProductContext();
		} catch (error) {
			toast.error('Transfer failed', {
				description: errMsg(error, 'Unable to complete transfer')
			});
		} finally {
			transferBusy = false;
		}
	}

	// ── Split Batch ────────────────────────────────────────────────────────
	const split = $state({ batchId: '', quantity: '', batchNumber: '', reason: '' });
	const splitSource = $derived(
		sortedBatches.find((b) => String(b.ID) === split.batchId) ?? null
	);
	const splitOptions = $derived(
		sortedBatches.map((b) => ({
			value: String(b.ID),
			label: `${b.BatchNumber} · ${fmtQty(b.Quantity)} ${unitSymbol}`
		}))
	);
	const splitQty = $derived(Number(split.quantity));
	const splitError = $derived(
		!product
			? 'Select a product above first'
			: !splitSource
				? 'Choose a source batch to cut from'
				: !(splitQty > 0)
					? 'Enter a quantity above zero'
					: splitQty >= splitSource.Quantity
						? `Must be less than ${fmtQty(splitSource.Quantity)} ${unitSymbol} in the source batch`
						: !split.batchNumber.trim()
							? 'New remnant batch number is required'
							: ''
	);
	let splitBusy = $state(false);
	let lastSplitBatch = $state<string | null>(null);

	function startSplit(batch: Batch) {
		split.batchId = String(batch.ID);
		split.batchNumber = `${batch.BatchNumber}-R1`;
		if (activeTask !== 'split') {
			navigateTask('split', { productId: Number(productId), batchId: batch.ID });
		}
	}

	$effect(() => {
		if (splitSource && !split.batchNumber) split.batchNumber = `${splitSource.BatchNumber}-R1`;
	});

	async function submitSplit() {
		if (splitError || splitBusy || !splitSource) return;
		splitBusy = true;
		const newNo = split.batchNumber.trim();
		try {
			await api.post(`/inventory/batches/${splitSource.ID}/split`, {
				quantity: splitQty,
				batchNumber: newNo,
				reason: split.reason
			});
			lastSplitBatch = newNo;
			toast.success('Remnant batch created', {
				description: `${newNo} (${fmtQty(splitQty)} ${unitSymbol}) split from ${splitSource.BatchNumber}`
			});
			Object.assign(split, { batchId: '', quantity: '', batchNumber: '', reason: '' });
			await loadProductContext();
		} catch (error) {
			toast.error('Unable to split batch', { description: errMsg(error, 'Request failed') });
		} finally {
			splitBusy = false;
		}
	}

	// ── Camera scanner ─────────────────────────────────────────────────────
	let scannerOpen = $state(false);
	let scanTarget = $state<'product' | 'labels'>('product');
	let lastLabelScan = $state('');

	function openScanner(target: 'product' | 'labels') {
		scanTarget = target;
		scannerOpen = true;
	}

	async function handleCameraScan(code: string) {
		const value = code.trim();
		if (scanTarget === 'labels') {
			lastLabelScan = value;
			return;
		}
		try {
			const resolved = await barcodeApi.resolve(value);
			selectProduct(resolved.product);
			toast.success(`Selected ${resolved.product.Name}`);
		} catch {
			toast.error(`No product matches "${value}"`);
		}
	}

	onMount(() => {
		if (auth.hasPermission('locations.read')) {
			locationsApi
				.list()
				.then((list) => (locations = Array.isArray(list) ? list : []))
				.catch(() => (locations = []));
		}
	});
</script>

{#snippet qtyField(
	id: string,
	label: string,
	bind: { get: () => string; set: (v: string) => void },
	hint?: string,
	displayUnit?: string
)}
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
			<span class="qty-unit">{displayUnit || unitSymbol}</span>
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

{#snippet impactPreview(before: number, after: number, show: boolean)}
	{#if product && show}
		<div class="preview" aria-live="polite">
			<span class="preview-label">Projected On Hand</span>
			<span class="num-mono text-muted-foreground">{fmtQty(before)}</span>
			<ArrowRight class="h-3.5 w-3.5 text-muted-foreground" />
			<span
				class="num-mono font-semibold"
				class:text-success={after > before}
				class:text-danger={after < before}
			>
				{fmtQty(after)}
			</span>
			<span class="text-muted-foreground">{unitSymbol}</span>
			{#if lensLocationId}
				<span class="ml-auto truncate text-xs text-muted-foreground">
					at {locationName(lensLocationId)}
				</span>
			{/if}
		</div>
	{/if}
{/snippet}

{#snippet submitRow(
	label: string,
	error: string,
	busy: boolean,
	onclick: () => void,
	tone: 'primary' | 'danger' = 'primary'
)}
	<div class="submit-row">
		<p class="min-h-5 text-xs" class:text-muted-foreground={!error} class:text-warning={!!error}>
			{error || 'Ready to post — recorded in stock history, audit trail & general ledger.'}
		</p>
		<Button
			type="button"
			class={tone === 'danger' ? 'btn-danger h-11 min-w-44 gap-2' : 'btn-soothe h-11 min-w-44 gap-2'}
			disabled={!!error || busy}
			{onclick}
		>
			{#if busy}<Loader2 class="h-4 w-4 animate-spin" />{/if}
			{label}
		</Button>
	</div>
{/snippet}

<div class="mx-auto w-full max-w-7xl space-y-6 py-2">
	<!-- Focused Task Header -->
	<header class="page-header" data-animate="fade-up">
		<div class="min-w-0">
			<div class="flex items-center gap-2 overline">
				<span class="inline-flex rounded-md bg-primary/10 p-1 text-primary">
					<MetaIcon class="h-3.5 w-3.5" />
				</span>
				{#if activeTask === 'overview'}
					<span>Inventory Control · Operations</span>
				{:else}
					<button
						type="button"
						onclick={() => navigateTask('overview')}
						class="hover:text-foreground hover:underline"
					>
						Operations
					</button>
					<span aria-hidden="true">/</span>
					<span class="text-foreground">{meta.label}</span>
				{/if}
			</div>
			<h1 class="page-title mt-2">{meta.label}</h1>
			<p class="page-sub">{meta.subtitle}</p>
		</div>

		<div class="flex flex-wrap items-center gap-2">
			{#if isProductTask}
				<Button
					type="button"
					variant="outline"
					class="h-10 gap-2"
					onclick={() => openScanner('product')}
				>
					<Camera class="h-4 w-4" />
					Scan Product
				</Button>
			{/if}
			{#if activeTask !== 'overview'}
				<Button
					type="button"
					variant="outline"
					class="h-10 gap-1.5 text-sm"
					onclick={() => navigateTask('overview')}
				>
					<LayoutDashboard class="h-4 w-4" />
					Control Tower
				</Button>
			{/if}
		</div>
	</header>

	<!-- ── Dedicated Full-Width Views (Overview, Batches, Cycle Count, Labels) ── -->
	{#if activeTask === 'overview'}
		<OperationsOverview
			{canWriteProducts}
			{canWriteInventory}
			onNavigate={(task, params) => navigateTask(task, params)}
		/>
	{:else if activeTask === 'batches'}
		<BatchExplorer
			{locations}
			{initialExpiry}
			focusProductId={Number($page.url.searchParams.get('productId')) || 0}
			focusBatchId={Number($page.url.searchParams.get('batchId')) || 0}
			{canWriteProducts}
			{canWriteInventory}
			onNavigate={(task, params) => navigateTask(task, params)}
		/>
	{:else if activeTask === 'count'}
		<CycleCountView
			{locations}
			{initialCountId}
			onGotoCatalog={() => void goto('/catalog')}
		/>
	{:else if activeTask === 'labels'}
		<LabelsStudio
			{initialSku}
			scannedCode={lastLabelScan}
			onOpenScanner={() => openScanner('labels')}
		/>
	{:else}
		<!-- ── Product-Centric Workspace (Adjust, Receive, Transfer, Split) ── -->

		<!-- 1. Unified Full-Width Product Context Bar -->
		<section class="panel p-5" aria-label="Selected product context" data-animate="fade-up">
			<div class="grid items-end gap-3 lg:grid-cols-[minmax(0,1.4fr)_minmax(0,0.8fr)_auto]">
				<div>
					<Label class="field-label">Product</Label>
					<div class="flex gap-2">
						<div class="picker min-w-0 flex-1">
							<ProductSelector
								bind:value={productId}
								placeholder="Search by product name or SKU…"
								className="h-11 w-full"
								onSelect={selectProduct}
							/>
						</div>
						<Button
							type="button"
							variant="outline"
							class="h-11 w-11 shrink-0 p-0"
							aria-label="Scan barcode"
							onclick={() => openScanner('product')}
						>
							<ScanLine class="h-4 w-4" />
						</Button>
					</div>
				</div>

				{#if locations.length > 0}
					<div>
						<Label class="field-label">Location Scope</Label>
						<Select
							bind:value={lensLocationId}
							options={lensLocationOptions}
							placeholder="All locations"
							style="h-11"
						/>
					</div>
				{/if}

				{#if product}
					<div class="flex items-center gap-2">
						<Button
							type="button"
							variant="outline"
							class="h-11 gap-1.5 text-xs"
							onclick={() => navigateTask('labels', { sku: product?.SKU })}
						>
							<Barcode class="h-4 w-4" />
							Label
						</Button>
						<a
							href="/products/{encodeURIComponent(product.SKU)}?tab=stock"
							class="inline-flex h-11 items-center gap-1.5 rounded-lg border border-border bg-card px-3 text-xs font-medium text-foreground transition-colors hover:bg-muted"
						>
							Stock & batches
							<ExternalLink class="h-3.5 w-3.5" />
						</a>
						<Button
							type="button"
							variant="ghost"
							class="h-11 w-11 shrink-0 p-0"
							aria-label="Refresh stock"
							onclick={() => void loadProductContext(false)}
							disabled={stockLoading}
						>
							<RefreshCw class={cn('h-4 w-4', stockLoading && 'animate-spin')} />
						</Button>
					</div>
				{/if}
			</div>

			{#if product}
				<div
					class="mt-4 grid grid-cols-2 divide-y divide-border/60 rounded-xl border border-border/70 bg-muted/25 sm:grid-cols-4 sm:divide-x sm:divide-y-0"
				>
					<div class="px-4 py-3">
						<p class="overline">Selected SKU</p>
						<p class="mt-1 truncate text-sm font-semibold text-foreground">{product.Name}</p>
						<p class="num-mono text-xs text-muted-foreground">{product.SKU}</p>
					</div>
					<div class="px-4 py-3">
						<p class="overline">On Hand</p>
						<p class="kpi-num mt-1 text-xl text-primary">
							{stockLoading && !stock ? '…' : fmtQty(onHand)}
						</p>
						<p class="text-xs text-muted-foreground">
							{unitSymbol}{lensLocationId ? ` · ${locationName(lensLocationId)}` : ''}
						</p>
					</div>
					<div class="px-4 py-3">
						<p class="overline">Active Batches</p>
						<p class="kpi-num mt-1 text-xl text-foreground">{sortedBatches.length}</p>
						<p class="text-xs text-muted-foreground">FEFO sorted</p>
					</div>
					<div class="px-4 py-3">
						<p class="overline">Expiring ≤ 30d</p>
						<p
							class="kpi-num mt-1 text-xl {expiringCount > 0
								? 'text-warning'
								: 'text-muted-foreground'}"
						>
							{expiringCount}
						</p>
						<p class="text-xs text-muted-foreground">
							{expiringCount > 0 ? 'Needs attention' : 'Healthy'}
						</p>
					</div>
				</div>
			{/if}
		</section>

		<!-- 2. Focused Workspace (Single clean empty state if no product selected) -->
		{#if !product}
			<section class="panel flex flex-col items-center gap-2.5 px-6 py-16 text-center" data-animate="fade-up">
				<span class="flex h-12 w-12 items-center justify-center rounded-xl bg-primary/10 text-primary">
					<Package class="h-6 w-6" />
				</span>
				<h2 class="text-base font-semibold text-foreground">Select a product to continue</h2>
				<p class="max-w-md text-sm text-muted-foreground">
					Search by name or SKU in the bar above, scan a barcode, or pick a batch directly from
					<button
						type="button"
						onclick={() => navigateTask('batches')}
						class="font-medium text-primary hover:underline"
					>
						Batches & Lots
					</button>.
				</p>
			</section>
		{:else}
			<div class="grid items-start gap-6 lg:grid-cols-[minmax(0,7fr)_minmax(0,5fr)]">
				<!-- Primary Action Form -->
				<section class="panel space-y-5 p-6" data-animate="fade-up">
					{#if activeTask === 'adjust'}
						<div class="seg" role="radiogroup" aria-label="Adjustment direction">
							<button
								type="button"
								role="radio"
								aria-checked={adjust.type === 'STOCK_IN'}
								class="seg-btn"
								class:seg-in={adjust.type === 'STOCK_IN'}
								onclick={() => (adjust.type = 'STOCK_IN')}
							>
								<ArrowDownToLine class="h-4 w-4" />
								Stock In (+)
							</button>
							<button
								type="button"
								role="radio"
								aria-checked={adjust.type === 'STOCK_OUT'}
								class="seg-btn"
								class:seg-out={adjust.type === 'STOCK_OUT'}
								onclick={() => (adjust.type = 'STOCK_OUT')}
							>
								<ArrowUpFromLine class="h-4 w-4" />
								Stock Out (−)
							</button>
						</div>

						<fieldset class="form-section space-y-3">
							<legend class="form-legend">Reason Code</legend>
							<div class="grid gap-2 sm:grid-cols-2" role="radiogroup" aria-label="Reason code">
								{#each adjustReasons as r (r.value)}
									<button
										type="button"
										role="radio"
										aria-checked={adjust.reasonCode === r.value}
										class="choice"
										class:choice-on={adjust.reasonCode === r.value}
										onclick={() => (adjust.reasonCode = r.value)}
									>
										<span class="font-medium text-foreground">{r.label}</span>
										<span>{r.hint}</span>
									</button>
								{/each}
							</div>
						</fieldset>

						<div class="grid gap-4 sm:grid-cols-2">
							{@render qtyField(
								'adj-qty',
								'Quantity',
								{
									get: () => adjust.quantity,
									set: (v) => (adjust.quantity = v)
								},
								adjust.unitId && adjustQty > 0
									? `Converts to ${fmtQty(adjustBaseQty)} ${unitSymbol} in stock`
									: undefined,
								adjustUnit.symbol
							)}
							{#if productUnits.length > 0}
								<div>
									<Label class="field-label">Unit</Label>
									<Select
										bind:value={adjust.unitId}
										options={productUnitOptions}
										placeholder={`Base (${unitSymbol})`}
										style="h-11"
									/>
								</div>
							{/if}
							<div class={productUnits.length > 0 ? 'sm:col-span-2' : ''}>
								<Label for="adj-notes" class="field-label">
									Note <span class="font-normal text-muted-foreground">(optional)</span>
								</Label>
								<Input
									id="adj-notes"
									placeholder="e.g. Recount after delivery check"
									bind:value={adjust.notes}
									class="h-11"
								/>
							</div>
						</div>

						{@render impactPreview(onHand, adjustAfter, adjustBaseQty > 0)}
						{@render submitRow(
							adjustQty > 0
								? `${adjust.type === 'STOCK_IN' ? 'Add' : 'Remove'} ${fmtQty(adjustQty)} ${adjustUnit.symbol}`
								: 'Apply Adjustment',
							adjustError,
							adjustBusy,
							submitAdjust,
							adjust.type === 'STOCK_OUT' ? 'danger' : 'primary'
						)}
					{:else if activeTask === 'receive'}
						<div class="grid gap-4 sm:grid-cols-2">
							{@render qtyField(
								'rcv-qty',
								'Quantity Received',
								{
									get: () => receive.quantity,
									set: (v) => (receive.quantity = v)
								},
								receive.unitId && receiveQty > 0
									? `Adds ${fmtQty(receiveBaseQty)} ${unitSymbol} to inventory`
									: undefined,
								receiveUnit.symbol
							)}
							{#if productUnits.length > 0}
								<div>
									<Label class="field-label">Receiving Unit</Label>
									<Select
										bind:value={receive.unitId}
										options={productUnitOptions}
										placeholder={`Base (${unitSymbol})`}
										style="h-11"
									/>
								</div>
							{/if}
							<div class={productUnits.length > 0 ? 'sm:col-span-2' : ''}>
								<Label for="rcv-batch" class="field-label">Batch Number</Label>
								<div class="flex gap-2">
									<Input id="rcv-batch" bind:value={receive.batchNumber} class="num-mono h-11 flex-1" />
									<Button
										type="button"
										variant="outline"
										class="h-11 w-11 shrink-0 p-0"
										aria-label="Generate batch number"
										onclick={() => (receive.batchNumber = suggestBatchNumber())}
									>
										<Wand2 class="h-4 w-4" />
									</Button>
								</div>
							</div>
						</div>

						<fieldset class="form-section space-y-3">
							<legend class="form-legend">Cost & shelf price for this batch</legend>
							<div class="grid gap-3 sm:grid-cols-3">
								<div>
									<Label for="rcv-cost" class="field-label">Buying cost / {receiveUnit.symbol}</Label>
									<Input id="rcv-cost" type="number" min="0" step="0.01" bind:value={receive.unitCost} placeholder="Product cost" class="num-mono h-11" />
								</div>
								<div>
									<Label for="rcv-price" class="field-label">Selling price / {receiveUnit.symbol}</Label>
									<Input id="rcv-price" type="number" min="0" step="0.01" bind:value={receive.sellingPrice} placeholder="Catalog price" class="num-mono h-11" />
								</div>
								<div>
									<Label for="rcv-mrp" class="field-label">Printed MRP / {receiveUnit.symbol}</Label>
									<Input id="rcv-mrp" type="number" min="0" step="0.01" bind:value={receive.mrp} placeholder="Optional" class="num-mono h-11" />
								</div>
							</div>
							<p class="text-xs text-muted-foreground">
								Leave the selling price empty to keep the catalog price. With batch pricing on, this batch sells at its own price until it runs out; the MRP is never exceeded.
							</p>
							<div>
								<Label for="rcv-serials" class="field-label">Serial / IMEI numbers (optional)</Label>
								<Input id="rcv-serials" bind:value={receive.serials} placeholder="Scan, separated by commas or spaces" class="h-11 font-mono" />
							</div>
						</fieldset>

						<fieldset class="form-section space-y-3">
							<legend class="form-legend">Accounting Funding Source</legend>
							<div class="grid gap-2 sm:grid-cols-2" role="radiogroup" aria-label="Funding source">
								<button
									type="button"
									role="radio"
									aria-checked={receive.fundingSource === 'adjustment'}
									class="choice"
									class:choice-on={receive.fundingSource === 'adjustment'}
									onclick={() => (receive.fundingSource = 'adjustment')}
								>
									<span class="font-medium text-foreground">New Stock Adjustment</span>
									<span>Posts DR 1200 Inventory · CR Inventory Gain</span>
								</button>
								<button
									type="button"
									role="radio"
									aria-checked={receive.fundingSource === 'opening_balance'}
									class="choice"
									class:choice-on={receive.fundingSource === 'opening_balance'}
									onclick={() => (receive.fundingSource = 'opening_balance')}
								>
									<span class="font-medium text-foreground">Opening Shelf Stock</span>
									<span>Posts DR 1200 Inventory · CR 3200 Opening Equity</span>
								</button>
							</div>
						</fieldset>

						<div class="sm:max-w-xs">
							<Label for="rcv-exp" class="field-label">
								Expiry Date <span class="font-normal text-muted-foreground">(optional)</span>
							</Label>
							<DateInput
								id="rcv-exp"
								bind:value={receive.expiryDate}
								size="lg"
								placeholder="No expiry"
								presets={[{ label: '+30 days', days: 30 }, { label: '+6 months', days: 182 }, { label: '+1 year', days: 365 }]}
							/>
						</div>

						{@render impactPreview(onHand, onHand + receiveBaseQty, receiveBaseQty > 0)}
						{@render submitRow(
							receiveQty > 0 ? `Receive ${fmtQty(receiveQty)} ${receiveUnit.symbol}` : 'Receive Batch',
							receiveError,
							receiveBusy,
							submitReceive
						)}

						{#if lastReceivedBatch}
							<div
								class="flex items-center justify-between gap-3 rounded-lg border border-success/30 bg-success/5 px-4 py-2.5 text-xs"
							>
								<span class="text-foreground">
									Posted batch <strong class="num-mono">{lastReceivedBatch}</strong>. Need a shelf
									barcode?
								</span>
								<Button
									type="button"
									variant="outline"
									size="sm"
									class="h-7 gap-1 text-xs"
									onclick={() => navigateTask('labels', { sku: product?.SKU })}
								>
									<Barcode class="h-3.5 w-3.5" />
									Print Label
								</Button>
							</div>
						{/if}
					{:else if activeTask === 'transfer'}
						{#if locations.length < 2}
							<div class="flex flex-col items-center gap-2 py-10 text-center text-muted-foreground">
								<MapPin class="h-6 w-6" />
								<p class="font-medium text-foreground">At least two locations required</p>
								<p class="max-w-sm text-xs">
									Add a second branch or store room in Catalog → Locations to transfer stock between
									locations.
								</p>
								<Button
									type="button"
									variant="outline"
									size="sm"
									class="mt-2"
									onclick={() => void goto('/catalog')}
								>
									Open Catalog
								</Button>
							</div>
						{:else}
							<div class="grid items-end gap-3 sm:grid-cols-[minmax(0,1fr)_auto_minmax(0,1fr)]">
								<div>
									<Label class="field-label">Source Location</Label>
									<Select
										bind:value={transfer.sourceLocationId}
										options={locationOptions}
										placeholder="Move from…"
										style="h-11"
									/>
									{#if sourceLocQty !== null}
										<p class="field-hint mt-1">
											Available: <strong class="num-mono text-foreground">{fmtQty(sourceLocQty)}</strong>
											{unitSymbol}
										</p>
									{/if}
								</div>
								<Button
									type="button"
									variant="outline"
									class="mb-1 h-11 w-11 justify-self-center p-0"
									aria-label="Swap locations"
									onclick={swapLocations}
								>
									<ArrowRightLeft class="h-4 w-4" />
								</Button>
								<div>
									<Label class="field-label">Destination Location</Label>
									<Select
										bind:value={transfer.destLocationId}
										options={locationOptions}
										placeholder="Move to…"
										style="h-11"
									/>
									{#if destLocQty !== null}
										<p class="field-hint mt-1">
											Current: <strong class="num-mono text-foreground">{fmtQty(destLocQty)}</strong>
											{unitSymbol}
										</p>
									{/if}
								</div>
							</div>

							<div class="grid gap-4 sm:grid-cols-2">
								{@render qtyField(
									'trf-qty',
									'Quantity to Move',
									{
										get: () => transfer.quantity,
										set: (v) => (transfer.quantity = v)
									},
									transfer.unitId && transferQty > 0
										? `Moves ${fmtQty(transferBaseQty)} ${unitSymbol}`
										: undefined,
									transferUnit.symbol
								)}
								{#if productUnits.length > 0}
									<div>
										<Label class="field-label">Transfer Unit</Label>
										<Select
											bind:value={transfer.unitId}
											options={productUnitOptions}
											placeholder={`Base (${unitSymbol})`}
											style="h-11"
										/>
									</div>
								{/if}
							</div>

							{#if !transferError}
								<div class="preview">
									<span class="preview-label">Transfer Route</span>
									<span class="font-medium text-foreground">
										{locationName(transfer.sourceLocationId)}
									</span>
									<ArrowRight class="h-3.5 w-3.5 text-muted-foreground" />
									<span class="font-medium text-foreground">
										{locationName(transfer.destLocationId)}
									</span>
									<span class="ml-auto num-mono font-semibold text-primary">
										{fmtQty(transferQty)} {transferUnit.symbol}
										{#if transfer.unitId && transferUnit.factor !== 1}
											<span class="text-xs font-normal text-muted-foreground">
												({fmtQty(transferBaseQty)} {unitSymbol})
											</span>
										{/if}
									</span>
								</div>
							{/if}

							{@render submitRow(
								transferQty > 0 ? `Transfer ${fmtQty(transferQty)} ${transferUnit.symbol}` : 'Create Transfer',
								transferError,
								transferBusy,
								submitTransfer
							)}
						{/if}
					{:else if activeTask === 'split'}
						{#if sortedBatches.length === 0}
							<div class="flex flex-col items-center gap-2 py-10 text-center text-muted-foreground">
								<Layers class="h-6 w-6" />
								<p class="font-medium text-foreground">No active batches to split</p>
								<p class="text-xs">Receive stock for this product first, then split into remnants.</p>
							</div>
						{:else}
							<div class="grid gap-4 sm:grid-cols-2">
								<div>
									<Label class="field-label">Source Batch</Label>
									<Select
										bind:value={split.batchId}
										options={splitOptions}
										placeholder="Choose a batch"
										style="h-11"
									/>
								</div>
								{@render qtyField(
									'split-qty',
									'Quantity to Cut',
									{
										get: () => split.quantity,
										set: (v) => (split.quantity = v)
									},
									splitSource
										? `Up to ${fmtQty(splitSource.Quantity)} ${unitSymbol} available`
										: undefined
								)}
							</div>

							<div class="grid gap-4 sm:grid-cols-2">
								<div>
									<Label for="split-no" class="field-label">New Remnant Batch #</Label>
									<Input
										id="split-no"
										bind:value={split.batchNumber}
										class="num-mono h-11"
										placeholder="e.g. B-2611-R1"
									/>
								</div>
								<div>
									<Label for="split-reason" class="field-label">
										Reason <span class="font-normal text-muted-foreground">(optional)</span>
									</Label>
									<Input
										id="split-reason"
										bind:value={split.reason}
										class="h-11"
										placeholder="Cut wire length, opened coil remnant…"
									/>
								</div>
							</div>

							{#if splitSource && splitQty > 0 && splitQty < splitSource.Quantity}
								<div class="preview">
									<span class="preview-label">Split Preview</span>
									<span class="num-mono">{splitSource.BatchNumber}:</span>
									<span class="num-mono font-semibold">
										{fmtQty(splitSource.Quantity - splitQty)}
									</span>
									<span class="text-muted-foreground">+</span>
									<span class="num-mono">{split.batchNumber || 'new'}:</span>
									<span class="num-mono font-semibold text-primary">
										{fmtQty(splitQty)} {unitSymbol}
									</span>
								</div>
							{/if}

							{@render submitRow(
								splitQty > 0 ? `Split Off ${fmtQty(splitQty)} ${unitSymbol}` : 'Create Split',
								splitError,
								splitBusy,
								submitSplit
							)}

							{#if lastSplitBatch}
								<div
									class="flex items-center justify-between gap-3 rounded-lg border border-success/30 bg-success/5 px-4 py-2.5 text-xs"
								>
									<span class="text-foreground">
										Created remnant batch <strong class="num-mono">{lastSplitBatch}</strong>.
									</span>
									<Button
										type="button"
										variant="outline"
										size="sm"
										class="h-7 gap-1 text-xs"
										onclick={() => navigateTask('labels', { sku: product?.SKU })}
									>
										<Barcode class="h-3.5 w-3.5" />
										Print Label
									</Button>
								</div>
							{/if}
						{/if}
					{/if}
				</section>

				<!-- Right Context Panel: Live Product Batches & Product Movement History -->
				<aside class="panel overflow-hidden" aria-label="Product batches and history" data-animate="fade-up">
					<div class="flex items-center justify-between border-b border-border/70 px-4 py-3">
						<div class="inline-flex rounded-lg border border-border/70 bg-muted/40 p-0.5 text-xs">
							<button
								type="button"
								onclick={() => (sidePanelTab = 'batches')}
								class={cn(
									'inline-flex items-center gap-1.5 rounded-md px-2.5 py-1 font-medium transition-colors',
									sidePanelTab === 'batches'
										? 'bg-card text-foreground shadow-xs'
										: 'text-muted-foreground hover:text-foreground'
								)}
							>
								<Layers class="h-3.5 w-3.5" />
								Batches ({sortedBatches.length})
							</button>
							<button
								type="button"
								onclick={() => (sidePanelTab = 'history')}
								class={cn(
									'inline-flex items-center gap-1.5 rounded-md px-2.5 py-1 font-medium transition-colors',
									sidePanelTab === 'history'
										? 'bg-card text-foreground shadow-xs'
										: 'text-muted-foreground hover:text-foreground'
								)}
							>
								<History class="h-3.5 w-3.5" />
								History ({productMovements.length})
							</button>
						</div>
						<button
							type="button"
							onclick={() => navigateTask('batches')}
							class="text-xs font-medium text-primary hover:underline"
						>
							All batches
						</button>
					</div>

					<div class="custom-scrollbar max-h-[28rem] overflow-y-auto p-4">
						{#if sidePanelTab === 'batches'}
							{#if stockLoading && !stock}
								<div class="space-y-2">
									<div class="skeleton h-14 w-full"></div>
									<div class="skeleton h-14 w-full"></div>
								</div>
							{:else if sortedBatches.length === 0}
								<div class="py-10 text-center text-xs text-muted-foreground">
									No active batches for this product yet.
								</div>
							{:else}
								<ul class="space-y-2">
									{#each sortedBatches as batch (batch.ID)}
										{@const exp = expiryState(batch.ExpiryDate)}
										<li
											class="batch"
											class:batch-active={split.batchId === String(batch.ID) &&
												activeTask === 'split'}
										>
											<div class="min-w-0">
												<p class="num-mono truncate text-sm font-medium text-foreground">
													{batch.BatchNumber}
												</p>
												<p class="mt-0.5 flex flex-wrap items-center gap-2 text-xs text-muted-foreground">
													<span>{locationName(batch.LocationID)}</span>
													<span class="inline-flex items-center gap-1 tone-{exp.tone}">
														<CalendarClock class="h-3 w-3" />
														{exp.label}
													</span>
												</p>
											</div>
											<div class="flex items-center gap-2">
												<span class="num-mono text-sm font-semibold text-foreground">
													{fmtQty(batch.Quantity)}
												</span>
												{#if canWriteInventory}
													<Button
														type="button"
														variant="ghost"
														class="h-7 gap-1 px-2 text-xs"
														onclick={() => startSplit(batch)}
													>
														<Scissors class="h-3 w-3" />
														Split
													</Button>
												{/if}
											</div>
										</li>
									{/each}
								</ul>
							{/if}
						{:else if productMovements.length === 0}
							<div class="py-10 text-center text-xs text-muted-foreground">
								No movements recorded for this product yet.
							</div>
						{:else}
							<ul class="divide-y divide-border/60">
								{#each productMovements as mv (mv.ID)}
									{@const badge = movementBadge(mv.Type, mv.ReasonCode)}
									<li class="flex items-center justify-between gap-3 py-2.5 text-xs">
										<div class="min-w-0">
											<div class="flex items-center gap-1.5">
												<span class={badge.className}>{badge.label}</span>
												<span class="truncate font-medium text-foreground">
													{reasonLabel(mv.ReasonCode)}
												</span>
											</div>
											<p class="mt-0.5 text-muted-foreground">
												{mv.LocationName || 'Default'}
												{#if mv.AdjustedByName}· {mv.AdjustedByName}{/if}
												· <TimeAgo date={mv.AdjustedAt} />
											</p>
										</div>
										<span
											class={cn(
												'num-mono shrink-0 font-semibold',
												mv.Type === 'STOCK_IN' ? 'text-success' : 'text-foreground'
											)}
										>
											{badge.sign}{fmtQty(mv.Quantity)} {unitSymbol}
										</span>
									</li>
								{/each}
							</ul>
						{/if}
					</div>
				</aside>
			</div>
		{/if}
	{/if}
</div>

<CameraScanner
	bind:open={scannerOpen}
	continuous={false}
	title={scanTarget === 'labels' ? 'Scan a barcode to look up' : 'Scan a product'}
	onscan={(code) => void handleCameraScan(code)}
/>

<style>
	.picker :global(button[role='combobox']) {
		width: 100%;
	}

	.batch {
		display: flex;
		align-items: center;
		justify-content: space-between;
		gap: 0.75rem;
		padding: 0.625rem 0.75rem;
		border-radius: var(--radius-md);
		box-shadow: inset 0 0 0 1px hsl(var(--border) / 0.8);
		transition:
			box-shadow 160ms ease-out,
			background-color 160ms ease-out;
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
		transition:
			background-color 160ms ease-out,
			color 160ms ease-out,
			box-shadow 160ms ease-out;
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
		box-shadow:
			inset 0 0 0 1px hsl(var(--ring)),
			0 0 0 3px hsl(var(--ring) / 0.15);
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
		transition:
			box-shadow 160ms ease-out,
			background-color 160ms ease-out;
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

	@media (prefers-reduced-motion: reduce) {
		.skeleton {
			animation: none;
		}
		.seg-btn,
		.batch,
		.choice {
			transition: none;
		}
	}
</style>
