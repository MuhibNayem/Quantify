<script lang="ts">
	import { untrack } from 'svelte';
	import { SvelteMap } from 'svelte/reactivity';
	import { superForm } from 'sveltekit-superforms';
	import { zod4 } from 'sveltekit-superforms/adapters';
	import { productSchema } from '$lib/schemas/product';
	import { barcodeApi, financeApi, productsApi, subCategoriesApi, unitsApi } from '$lib/api/resources';
	import { generateInStoreEan13, parseScan, type ParsedCode } from '$lib/scanner/codes';
	import { scanFeedback, scanInput } from '$lib/scanner/wedge';
	import CameraScanner from '$lib/components/ui/camera-scanner.svelte';
	import { categoryMappingsApi, lookupBarcode, type GlobalProduct, type LocalCategoryMatch } from '$lib/catalog/lookup';
	import type {
		Category,
		Location,
		Product,
		ProductUnit,
		SubCategory,
		Supplier,
		TaxClass,
		Unit,
		UnitDimension
	} from '$lib/types';
	import type { CatalogTab } from '$lib/catalog/detailSections';
	import { toast } from 'svelte-sonner';
	import { t } from '$lib/i18n';
	import { settings } from '$lib/stores/settings';
	import { formatCurrency } from '$lib/utils';
	import { Input } from '$lib/components/ui/input';
	import { settings as systemSettings } from '$lib/stores/settings';
	import { Button } from '$lib/components/ui/button';
	import { Switch } from '$lib/components/ui/switch';
	import { Select } from '$lib/components/ui/select';
	import FormDrawer from '$lib/components/ui/form-drawer.svelte';
	import { Loader2, Package, Plus, Sparkles, Trash2, ScanBarcode, CircleCheck, CircleAlert, Globe, FolderPlus, ExternalLink } from 'lucide-svelte';

	type Props = {
		open?: boolean;
		editing: Product | null;
		categories: Category[];
		suppliers: Supplier[];
		locations: Location[];
		products: Product[];
		onsaved: () => void;
		oncancel?: () => void;
		onNavigate?: (tab: CatalogTab) => void;
		/** Prefill the barcode when creating from a scan. */
		initialBarcode?: string;
		/** Reload the category list after a category is created here. */
		onrefreshcategories?: () => Promise<void>;
	};

	type ProductWithUnits = Product & {
		BaseUnitID?: number;
		AllowFractional?: boolean;
		WarrantyDays?: number;
		WarrantyType?: string;
		WarrantyProvider?: string;
		WarrantyTerms?: string;
		SerialTracking?: string;
	};

	let {
		open = $bindable(false),
		editing = null,
		categories = [],
		suppliers = [],
		locations = [],
		products = [],
		onsaved,
		oncancel,
		onNavigate,
		initialBarcode = '',
		onrefreshcategories
	}: Props = $props();

	// ----- global product lookup (unknown barcodes) -----
	let globalInfo = $state<GlobalProduct | null>(null);
	let localMatch = $state<LocalCategoryMatch | null>(null);
	let lookingUp = $state(false);
	let lookupNote = $state('');
	let filledFields = $state<string[]>([]);
	let rememberMapping = $state(true);
	let creatingCategory = $state(false);
	let lookupSeq = 0;
	let lastLookedUp = '';
	// Optional Opening Stock (when creating a new product — eliminates separate Receive Batch step)
	let openingQty = $state<string>('');
	let openingUnitCost = $state<string>('');
	let openingBatchNumber = $state<string>('');
	let openingExpiryDate = $state<string>('');

	function resetLookup() {
		globalInfo = null;
		localMatch = null;
		lookupNote = '';
		filledFields = [];
		lastLookedUp = '';
	}

	async function runLookup(code: string) {
		if (editing || !/^\d{8,14}$/.test(code) || code === lastLookedUp) return;
		lastLookedUp = code;
		const seq = ++lookupSeq;
		lookingUp = true;
		lookupNote = '';
		try {
			const res = await lookupBarcode(code);
			if (seq !== lookupSeq) return;
			if (res.disabled) {
				lookupNote = 'Online product lookup is turned off in Settings.';
				return;
			}
			if (!res.product?.found) {
				globalInfo = null;
				lookupNote = 'Not found in global product databases. Enter the details below.';
				return;
			}
			globalInfo = res.product;
			localMatch = res.local;
			await applyGlobal(res.product, res.local);
		} catch {
			if (seq === lookupSeq) lookupNote = 'Product lookup is unavailable right now.';
		} finally {
			if (seq === lookupSeq) lookingUp = false;
		}
	}

	/** Fill only fields the user hasn't typed into. */
	async function applyGlobal(g: GlobalProduct, local: LocalCategoryMatch) {
		const filled: string[] = [];
		if (!$form.name.trim() && g.name) { $form.name = g.name; filled.push('name'); }
		if (!($form.brand ?? '').trim() && g.brand) { $form.brand = g.brand; filled.push('brand'); }
		if (!$form.sku.trim() && g.suggestedSku) { $form.sku = g.suggestedSku; filled.push('SKU'); }
		if (!($form.description ?? '').trim()) {
			const desc = [g.description, g.size ? `Pack size: ${g.size}` : ''].filter(Boolean).join('. ');
			if (desc) { $form.description = desc; filled.push('description'); }
		}
		if (!($form.imageUrls ?? '').trim() && g.imageUrl) { $form.imageUrls = g.imageUrl; filled.push('image'); }
		if (!$form.categoryId && local.categoryId) {
			$form.categoryId = String(local.categoryId);
			await loadSubCategories(local.categoryId);
			if (local.subCategoryId) $form.subCategoryId = String(local.subCategoryId);
			filled.push(local.subCategoryId ? 'category & sub-category' : 'category');
		}
		filledFields = filled;
	}

	/** Create (or reuse) the category / sub-category the global data suggests, and remember it. */
	async function createFromGlobal() {
		if (!localMatch?.mappingId) return;
		creatingCategory = true;
		try {
			const body = localMatch.categoryId
				? { categoryId: localMatch.categoryId, subCategoryName: localMatch.createSubCategoryName }
				: { categoryName: localMatch.createCategoryName, subCategoryName: localMatch.createSubCategoryName };
			const saved = await categoryMappingsApi.save(localMatch.mappingId, body);
			await onrefreshcategories?.();
			if (saved.CategoryID) {
				$form.categoryId = String(saved.CategoryID);
				await loadSubCategories(saved.CategoryID);
				$form.subCategoryId = saved.SubCategoryID ? String(saved.SubCategoryID) : '';
			}
			localMatch = {
				...localMatch,
				source: 'mapping',
				categoryId: saved.CategoryID ?? undefined,
				categoryName: saved.Category?.Name,
				subCategoryId: saved.SubCategoryID ?? undefined,
				subCategoryName: saved.SubCategory?.Name,
				createCategoryName: undefined,
				createSubCategoryName: undefined
			};
			toast.success('Category set up', { description: 'Future scans in this category will fill it in automatically.' });
		} catch (e) {
			toast.error('Could not create the category', { description: apiErrorMessage(e, 'Try again or pick one manually') });
		} finally {
			creatingCategory = false;
		}
	}

	/** After saving, remember the chosen category for this global category. */
	async function rememberChoice() {
		if (!rememberMapping || !localMatch?.mappingId || !$form.categoryId) return;
		const cat = Number($form.categoryId);
		const sub = $form.subCategoryId ? Number($form.subCategoryId) : null;
		if (localMatch.source === 'mapping' && localMatch.categoryId === cat && (localMatch.subCategoryId ?? null) === sub) return;
		try {
			await categoryMappingsApi.save(localMatch.mappingId, { categoryId: cat, subCategoryId: sub });
		} catch {
			/* best effort: the product itself is saved */
		}
	}

	// ----- barcode scanning & checks -----
	let cameraOpen = $state(false);
	let barcodeInfo = $state<ParsedCode | null>(null);
	let barcodeOwner = $state<{ id: number; name: string; viaUnit: boolean } | null>(null);
	let checkingBarcode = $state(false);
	let barcodeSeq = 0;
	let barcodeTimer: ReturnType<typeof setTimeout> | null = null;

	function applyScannedBarcode(raw: string) {
		const parsed = parseScan(raw);
		$form.barCodeUPC = parsed.code;
		scanFeedback(parsed.checksumOk !== false);
		void checkBarcode(parsed.code);
		// Move on to the next field, like a till.
		setTimeout(() => document.getElementById('prod-name')?.focus(), 0);
	}

	async function checkBarcode(code: string) {
		const seq = ++barcodeSeq;
		const clean = code.trim();
		barcodeInfo = clean ? parseScan(clean) : null;
		barcodeOwner = null;
		if (!clean) return;
		checkingBarcode = true;
		try {
			const res = await barcodeApi.resolve(clean);
			if (seq !== barcodeSeq) return;
			if (res?.product && res.product.ID !== editing?.ID) {
				barcodeOwner = { id: res.product.ID, name: res.product.Name, viaUnit: !!res.unit };
			}
		} catch {
			/* 404 = free to use */
		} finally {
			if (seq === barcodeSeq) checkingBarcode = false;
		}
		if (seq === barcodeSeq && !barcodeOwner && barcodeInfo?.checksumOk !== false) void runLookup(barcodeInfo?.code ?? clean);
	}

	function onBarcodeInput() {
		if (barcodeTimer) clearTimeout(barcodeTimer);
		const value = $form.barCodeUPC;
		barcodeTimer = setTimeout(() => void checkBarcode(value), 400);
	}

	// Scanners finish with Enter; scanInput turns that into a scan (instead of
	// submitting the half-filled form) and repairs codes typed through non-US
	// keyboard layouts.
	let barcodeEl = $state<HTMLInputElement | null>(null);
	$effect(() => {
		if (!barcodeEl) return;
		const action = scanInput(barcodeEl, (code) => applyScannedBarcode(code));
		return () => action.destroy();
	});

	let subCategories = $state<SubCategory[]>([]);
	let subCategoryReqSeq = 0;

	let units = $state<Unit[]>([]);
	let dimensions = $state<UnitDimension[]>([]);
	let productUnits = $state<ProductUnit[]>([]);
	let baseUnitId = $state<string>('');
	let allowFractional = $state(false);
	let taxClasses = $state<TaxClass[]>([]);
	let taxClassId = $state<string>('');
	// Warranty & serial policy
	let warrantyValue = $state<number>(0);
	let warrantyUnit = $state<'days' | 'months' | 'years'>('months');
	let warrantyType = $state<string>('replacement');
	let warrantyProvider = $state<string>('shop');
	let warrantyTerms = $state('');
	let serialTracking = $state<string>('none');
	const warrantyDays = $derived(
		Math.max(0, Math.round((Number(warrantyValue) || 0) * (warrantyUnit === 'years' ? 365 : warrantyUnit === 'months' ? 30 : 1)))
	);
	function setWarrantyFromDays(days: number) {
		if (days > 0 && days % 365 === 0) {
			warrantyValue = days / 365;
			warrantyUnit = 'years';
		} else if (days > 0 && days % 30 === 0) {
			warrantyValue = days / 30;
			warrantyUnit = 'months';
		} else {
			warrantyValue = days;
			warrantyUnit = 'days';
		}
	}
	let saving = $state(false);

	let newUnitId = $state('');
	let newFactor = $state<number | undefined>(undefined);
	let newPrice = $state<number | undefined>(undefined);
	let newPurchasePrice = $state<number | undefined>(undefined);
	let newBarcode = $state('');
	let newIsActive = $state(true);
	let savingUnit = $state(false);
	let editingUnitId = $state<number | null>(null);
	let applyingPreset = $state(false);

	let showCustomUnitForm = $state(false);
	let customUnitCode = $state('');
	let customUnitName = $state('');
	let customUnitSymbol = $state('');
	let customUnitDimensionCode = $state('packaging');
	let customUnitFactor = $state<number>(1);
	let creatingCustomUnit = $state(false);

	const formId = 'catalog-product-form';
	const inputClass =
		'glass-input h-10 w-full px-3 text-sm text-foreground placeholder:text-muted-foreground';
	const btnSecondary = 'btn-soft h-10 px-4 text-sm font-medium';

	const baseUnit = $derived(units.find((u) => String(u.ID) === baseUnitId));

	const dimensionGroups = $derived.by(() => {
		const map = new SvelteMap<number, { name: string; units: Unit[] }>();
		for (const unit of units) {
			const name = unit.Dimension?.Name ?? 'Other';
			const group = map.get(unit.DimensionID);
			if (group) {
				group.units.push(unit);
			} else {
				map.set(unit.DimensionID, { name, units: [unit] });
			}
		}
		return [...map.values()];
	});

	const categoryOptions = $derived([
		{ value: '', label: $t('catalog.products.form.select_category') },
		...categories.map((c) => ({ value: String(c.ID), label: c.Name }))
	]);

	const supplierOptions = $derived([
		{ value: '', label: $t('catalog.products.form.select_supplier') },
		...suppliers.map((s) => ({ value: String(s.ID), label: s.Name }))
	]);

	const locationOptions = $derived([
		{ value: '', label: $t('catalog.products.form.default_location') },
		...locations.map((l) => ({ value: String(l.ID), label: l.Name }))
	]);

	const taxClassOptions = $derived([
		{ value: '', label: 'Global Default Tax' },
		...taxClasses.map((tc) => ({
			value: String(tc.ID),
			label: `${tc.Name} (${tc.Rate}% ${tc.IsInclusive ? 'Incl.' : 'Excl.'})`
		}))
	]);

	const statusOptions = [
		{ value: 'Active', label: 'Active' },
		{ value: 'Archived', label: 'Archived' },
		{ value: 'Discontinued', label: 'Discontinued' }
	];

	const baseUnitOptions = $derived([
		{ value: '', label: 'Select base unit' },
		...dimensionGroups.flatMap((group) =>
			group.units.map((u) => ({
				value: String(u.ID),
				label: `${group.name} · ${u.Name} (${u.Symbol})`
			}))
		)
	]);

	const sellingUnitOptions = $derived([
		{ value: '', label: 'Select unit' },
		...dimensionGroups.flatMap((group) =>
			group.units.map((u) => ({
				value: String(u.ID),
				label: `${group.name} · ${u.Name} (${u.Symbol})`
			}))
		)
	]);

	const dimensionOptions = $derived([
		{ value: 'packaging', label: 'Packaging / Container (maps to any base unit)' },
		...dimensions
			.filter((d) => d.Code !== 'packaging')
			.map((d) => ({ value: d.Code, label: d.Name }))
	]);

	function apiErrorMessage(error: unknown, fallback: string): string {
		const respErr = error as { response?: { data?: { error?: string; message?: string } } };
		return respErr?.response?.data?.error || respErr?.response?.data?.message || fallback;
	}

	const loadSubCategories = async (categoryId: number) => {
		if (!categoryId || !Number.isFinite(categoryId) || categoryId <= 0) {
			subCategories = [];
			return;
		}
		const preloaded = (
			categories.find((c) => c.ID === categoryId)?.SubCategories ?? []
		).filter((sc): sc is SubCategory => Boolean(sc && typeof sc === 'object' && sc.ID));
		subCategories = preloaded;
		const reqId = ++subCategoryReqSeq;
		try {
			const list = await subCategoriesApi.list(categoryId);
			if (reqId !== subCategoryReqSeq) return;
			subCategories = Array.isArray(list)
				? list.filter((sc): sc is SubCategory => Boolean(sc && typeof sc === 'object' && sc.ID))
				: preloaded;
		} catch (error: unknown) {
			if (reqId !== subCategoryReqSeq) return;
			subCategories = preloaded;
			const status = (error as { response?: { status?: number } })?.response?.status;
			if (status !== 403 && status !== 404 && preloaded.length === 0) {
				console.warn('Unable to refresh sub-categories for category', categoryId, error);
			}
		}
	};

	const loadUnits = async () => {
		try {
			const [list, dims] = await Promise.all([unitsApi.list(), unitsApi.dimensions()]);
			units = Array.isArray(list) ? list : [];
			dimensions = Array.isArray(dims) ? dims : [];
		} catch (error: unknown) {
			toast.error('Failed to Load Units', {
				description: apiErrorMessage(error, 'Unable to load units')
			});
		}
		try {
			const tcRes = await financeApi.taxClasses();
			taxClasses = (tcRes.taxClasses || []).filter((t) => t.IsActive !== false);
		} catch {
			// Optional when user lacks catalog/tax permission.
		}
	};

	// In-store EAN-13 (2xx prefix, valid check digit) for items without a maker barcode.
	const generateBarcode = () => {
		$form.barCodeUPC = generateInStoreEan13();
		void checkBarcode($form.barCodeUPC);
	};

	const createCustomUnit = async () => {
		const code = customUnitCode.trim();
		const name = customUnitName.trim();
		if (!code || !name) {
			toast.error('Unit code and name are required');
			return;
		}
		creatingCustomUnit = true;
		try {
			const created = await unitsApi.create({
				code,
				name,
				symbol: customUnitSymbol.trim() || code,
				dimensionCode: customUnitDimensionCode || 'packaging',
				factor: customUnitDimensionCode === 'packaging' ? 1 : customUnitFactor || 1
			});
			toast.success(`Custom unit "${created.Name}" created`);
			await loadUnits();
			onNewUnitSelect(String(created.ID));
			customUnitCode = '';
			customUnitName = '';
			customUnitSymbol = '';
			customUnitDimensionCode = 'packaging';
			customUnitFactor = 1;
			showCustomUnitForm = false;
		} catch (error: unknown) {
			const backendMessage = apiErrorMessage(error, 'Unable to create custom unit');
			toast.error('Failed to Create Custom Unit', { description: backendMessage });
		} finally {
			creatingCustomUnit = false;
		}
	};

	const loadProductUnits = async (productId: number) => {
		try {
			const list = await unitsApi.productUnits(productId);
			productUnits = Array.isArray(list) ? list : [];
		} catch {
			productUnits = [];
		}
	};

	const resetNewUnit = () => {
		newUnitId = '';
		newFactor = undefined;
		newPrice = undefined;
		newPurchasePrice = undefined;
		newBarcode = '';
		newIsActive = true;
		editingUnitId = null;
	};

	const editSellingUnit = (pu: ProductUnit) => {
		editingUnitId = pu.UnitID;
		newUnitId = String(pu.UnitID);
		newFactor = pu.Factor;
		newPrice = pu.Price > 0 ? pu.Price : undefined;
		newPurchasePrice = pu.PurchasePrice > 0 ? pu.PurchasePrice : undefined;
		newBarcode = pu.Barcode || '';
		newIsActive = pu.IsActive !== false;
	};

	const applyDimensionPreset = async (codes: Array<{ code: string; factor?: number }>) => {
		if (!editing || !baseUnit || applyingPreset) return;
		applyingPreset = true;
		let added = 0;
		try {
			for (const spec of codes) {
				const target = units.find((u) => u.Code === spec.code);
				if (!target || target.ID === baseUnit.ID) continue;
				if (productUnits.some((pu) => pu.UnitID === target.ID)) continue;
				const factor =
					spec.factor ??
					(baseUnit.Factor > 0 ? Math.round((target.Factor / baseUnit.Factor) * 1000000) / 1000000 : 1);
				if (!(factor > 0)) continue;
				await unitsApi.saveProductUnit(editing.ID, {
					unitId: target.ID,
					factor,
					price: 0,
					purchasePrice: 0,
					barcode: '',
					isActive: true
				});
				added++;
			}
			await loadProductUnits(editing.ID);
			if (added > 0) toast.success(`Added ${added} dynamic unit${added === 1 ? '' : 's'}`);
			else toast.info('Preset units are already configured');
		} catch (error: unknown) {
			toast.error('Failed to add preset units', {
				description: apiErrorMessage(error, 'Unable to apply unit preset')
			});
		} finally {
			applyingPreset = false;
		}
	};

	const onNewUnitSelect = (unitIdStr: string) => {
		newUnitId = unitIdStr;
		const selected = units.find((u) => String(u.ID) === unitIdStr);
		if (!selected) return;
		if (selected.Dimension?.Code === 'packaging') {
			if (!newFactor || newFactor <= 0) newFactor = 1;
			return;
		}
		if (baseUnit && selected.DimensionID === baseUnit.DimensionID && baseUnit.Factor) {
			newFactor = Math.round((selected.Factor / baseUnit.Factor) * 1000000) / 1000000;
		}
	};

	const saveSellingUnit = async () => {
		if (!editing || !newUnitId) return;
		savingUnit = true;
		try {
			await unitsApi.saveProductUnit(editing.ID, {
				unitId: Number(newUnitId),
				factor: newFactor ?? 0,
				price: newPrice ?? 0,
				purchasePrice: newPurchasePrice ?? 0,
				barcode: newBarcode.trim(),
				isActive: newIsActive
			});
			toast.success('Selling unit saved');
			resetNewUnit();
			await loadProductUnits(editing.ID);
		} catch (error: unknown) {
			toast.error('Failed to Save Selling Unit', {
				description: apiErrorMessage(error, 'Unable to save selling unit')
			});
		} finally {
			savingUnit = false;
		}
	};

	const deleteSellingUnit = async (unitId: number) => {
		if (!editing) return;
		try {
			await unitsApi.deleteProductUnit(editing.ID, unitId);
			toast.success('Selling unit removed');
			await loadProductUnits(editing.ID);
		} catch (error: unknown) {
			toast.error('Failed to Remove Selling Unit', {
				description: apiErrorMessage(error, 'Unable to remove selling unit')
			});
		}
	};

	const { form, errors, enhance, reset } = superForm(
		{
			sku: '',
			name: '',
			description: '',
			categoryId: '',
			subCategoryId: '',
			supplierId: '',
			locationId: '',
			purchasePrice: undefined as number | undefined,
			sellingPrice: undefined as number | undefined,
			status: 'Active',
			barCodeUPC: '',
			brand: '',
			imageUrls: ''
		},
		{
			validators: zod4(productSchema),
			onSubmit: async ({ cancel }) => {
				cancel();
				const data = $form;

				// Check the whole catalog (and selling-unit barcodes), not just the loaded page.
				await checkBarcode(data.barCodeUPC);
				if (barcodeOwner) {
					toast.error('This barcode is already in use', {
						description: `"${data.barCodeUPC}" belongs to ${barcodeOwner.name}${barcodeOwner.viaUnit ? ' (as a selling-unit barcode)' : ''}.`
					});
					document.getElementById('prod-barcode')?.focus();
					return;
				}

				const parsedOpeningQty = parseFloat(String(openingQty ?? '').trim());
				const parsedOpeningCost = parseFloat(String(openingUnitCost ?? '').trim());
				const openingStockPayload =
					!editing && Number.isFinite(parsedOpeningQty) && parsedOpeningQty > 0
						? {
								quantity: parsedOpeningQty,
								locationId: data.locationId ? Number(data.locationId) : undefined,
								unitCost: Number.isFinite(parsedOpeningCost)
									? parsedOpeningCost
									: data.purchasePrice || 0,
								batchNumber: String(openingBatchNumber ?? '').trim() || undefined,
								expiryDate: String(openingExpiryDate ?? '').trim() || undefined
							}
						: undefined;

				const payload = {
					sku: data.sku,
					name: data.name,
					description: data.description,
					categoryId: data.categoryId ? Number(data.categoryId) : undefined,
					subCategoryId: data.subCategoryId
						? Number(data.subCategoryId)
						: editing
							? 0
							: undefined,
					supplierId: data.supplierId ? Number(data.supplierId) : undefined,
					locationId: data.locationId ? Number(data.locationId) : undefined,
					purchasePrice: data.purchasePrice || undefined,
					sellingPrice: data.sellingPrice || undefined,
					status: data.status,
					BarcodeUPC: data.barCodeUPC.trim(),
					brand: (data.brand ?? '').trim(),
					imageUrls: (data.imageUrls ?? '').trim(),
					baseUnitId: baseUnitId ? Number(baseUnitId) : editing ? 0 : undefined,
					allowFractional,
					taxClassId: taxClassId ? Number(taxClassId) : editing ? 0 : undefined,
					warrantyDays,
					warrantyType: warrantyDays > 0 ? warrantyType : '',
					warrantyProvider: warrantyDays > 0 ? warrantyProvider : '',
					warrantyTerms: warrantyTerms.trim(),
					serialTracking,
					openingStock: openingStockPayload
				};

				saving = true;
				try {
					if (editing) {
						await productsApi.update(editing.ID, payload);
					} else {
						await productsApi.create(payload);
					}
					toast.success($t('catalog.toasts.product_saved'));
					if (!editing) await rememberChoice();
					resetLookup();
					reset();
					openingQty = '';
					openingUnitCost = '';
					openingBatchNumber = '';
					openingExpiryDate = '';
					subCategories = [];
					open = false;
					onsaved();
				} catch (error: unknown) {
					toast.error($t('catalog.toasts.product_save_fail'), {
						description: apiErrorMessage(error, 'Unable to save product')
					});
				} finally {
					saving = false;
				}
			}
		}
	);

	const availableSubCategories = $derived(
		subCategories.filter((sc) => sc && sc.CategoryID === Number($form.categoryId))
	);

	const subCategoryPlaceholder = $derived(
		!$form.categoryId
			? 'No sub-category (optional)'
			: availableSubCategories.length === 0
				? 'No sub-categories in this category (optional)'
				: `${$t('catalog.products.form.select_sub_category')} (optional)`
	);

	const subCategoryOptions = $derived([
		{ value: '', label: subCategoryPlaceholder },
		...availableSubCategories.map((sc) => ({ value: String(sc.ID), label: sc.Name }))
	]);

	const marginPreview = $derived.by(() => {
		const buy = Number($form.purchasePrice);
		const sell = Number($form.sellingPrice);
		if (!Number.isFinite(sell) || sell <= 0) return null;
		const cost = Number.isFinite(buy) && buy > 0 ? buy : 0;
		const profit = sell - cost;
		const marginPct = (profit / sell) * 100;
		return { profit, marginPct };
	});

	$effect(() => {
		loadUnits();
	});

	$effect(() => {
		const list = units;
		const current = editing;
		untrack(() => {
			if (list.length && !current && !baseUnitId) {
				const fallback =
					list.find((u) => u.Name.toLowerCase() === 'each') ?? list.find((u) => u.IsBase);
				if (fallback) baseUnitId = String(fallback.ID);
			}
		});
	});

	$effect(() => {
		const current = editing;
		const isOpen = open;
		untrack(() => {
			if (!isOpen) return;
			if (current) {
				const withUnits = current as ProductWithUnits;
				$form.sku = current.SKU;
				$form.name = current.Name;
				$form.description = current.Description ?? '';
				$form.categoryId = current.CategoryID ? String(current.CategoryID) : '';
				$form.subCategoryId = current.SubCategoryID ? String(current.SubCategoryID) : '';
				$form.supplierId = current.SupplierID ? String(current.SupplierID) : '';
				$form.locationId = current.LocationID ? String(current.LocationID) : '';
				$form.purchasePrice = current.PurchasePrice;
				$form.sellingPrice = current.SellingPrice;
				$form.status = current.Status ?? 'Active';
				$form.barCodeUPC = current.BarcodeUPC ?? '';
				$form.brand = current.Brand ?? '';
				$form.imageUrls = current.ImageURLs ?? '';
				resetLookup();
				barcodeInfo = current.BarcodeUPC ? parseScan(current.BarcodeUPC) : null;
				barcodeOwner = null;
				baseUnitId = withUnits.BaseUnitID ? String(withUnits.BaseUnitID) : '';
				allowFractional = Boolean(withUnits.AllowFractional);
				taxClassId = current.TaxClassID ? String(current.TaxClassID) : '';
				setWarrantyFromDays(withUnits.WarrantyDays ?? 0);
				warrantyType = withUnits.WarrantyType || 'replacement';
				warrantyProvider = withUnits.WarrantyProvider || 'shop';
				warrantyTerms = withUnits.WarrantyTerms ?? '';
				serialTracking = withUnits.SerialTracking || 'none';
				resetNewUnit();
				if (current.CategoryID) {
					loadSubCategories(current.CategoryID);
				} else {
					subCategories = [];
				}
				loadProductUnits(current.ID);
			} else {
				reset();
				subCategories = [];
				productUnits = [];
				resetLookup();
				if (initialBarcode) {
					$form.barCodeUPC = parseScan(initialBarcode).code;
					void checkBarcode($form.barCodeUPC);
					setTimeout(() => document.getElementById('prod-name')?.focus(), 150);
				} else {
					barcodeInfo = null;
					barcodeOwner = null;
				}
				allowFractional = false;
				taxClassId = '';
				setWarrantyFromDays(Number($systemSettings.warranty_default_days) || 0);
				warrantyType = 'replacement';
				warrantyProvider = 'shop';
				warrantyTerms = '';
				serialTracking = 'none';
				const fallback =
					units.find((u) => u.Name.toLowerCase() === 'each') ?? units.find((u) => u.IsBase);
				baseUnitId = fallback ? String(fallback.ID) : '';
				resetNewUnit();
			}
		});
	});
</script>

<FormDrawer
	bind:open
	size="xl"
	overline="Catalog · Product"
	title={editing ? $t('catalog.products.form.update_title') : $t('catalog.products.form.create_title')}
	subtitle={$t('catalog.products.form.subtitle')}
	icon={Package}
>
	<div class="space-y-6">
		<form id={formId} method="POST" use:enhance class="space-y-5">
			<!-- Section 1: Product Identity -->
			<fieldset class="form-section space-y-4">
				<legend class="form-legend">Product Identity</legend>

				<div class="grid grid-cols-1 gap-4 sm:grid-cols-2">
					<div>
						<label for="prod-sku" class="field-label">
							{$t('catalog.products.form.sku')} <span class="text-danger" aria-hidden="true">*</span>
						</label>
						<Input
							id="prod-sku"
							name="sku"
							required
							autocorrect="off"
							autocapitalize="none"
							spellcheck="false"
							class="{inputClass} num-mono"
							placeholder="e.g. WIRE-2.5MM-RED"
							aria-invalid={$errors.sku ? 'true' : undefined}
							bind:value={$form.sku}
						/>
						{#if $errors.sku}
							<p class="mt-1 text-xs font-medium text-danger" role="alert">{$errors.sku}</p>
						{/if}
					</div>

					<div>
						<label for="prod-barcode" class="field-label">
							{$t('catalog.products.form.barcode')}
							<span class="text-danger" aria-hidden="true">*</span>
						</label>
						<div class="flex items-center gap-2">
							<Input
								id="prod-barcode"
								name="barCodeUPC"
								required
								autocorrect="off"
								autocapitalize="none"
								spellcheck="false"
								class="{inputClass} num-mono flex-1"
								placeholder="Scan or type the barcode"
								aria-invalid={$errors.barCodeUPC || barcodeOwner ? 'true' : undefined}
								aria-describedby="prod-barcode-status"
								bind:value={$form.barCodeUPC}
								bind:ref={barcodeEl}
								oninput={onBarcodeInput}
							/>
							<Button
								type="button"
								variant="outline"
								size="sm"
								class="h-10 shrink-0 gap-1 px-2.5 text-xs"
								onclick={() => (cameraOpen = true)}
								title="Scan with the camera"
								aria-label="Scan barcode with camera"
							>
								<ScanBarcode class="h-4 w-4 text-primary" />
							</Button>
							<Button
								type="button"
								variant="outline"
								size="sm"
								class="h-10 shrink-0 gap-1 px-2.5 text-xs"
								onclick={generateBarcode}
								title="Generate an in-store barcode (for items without a maker barcode)"
								aria-label="Generate an in-store barcode"
							>
								<Sparkles class="h-4 w-4 text-primary" />
							</Button>
						</div>
						<p id="prod-barcode-status" class="mt-1 min-h-4 text-xs" aria-live="polite">
							{#if checkingBarcode}
								<span class="text-muted-foreground">Checking…</span>
							{:else if barcodeOwner}
								<span class="inline-flex items-center gap-1 font-medium text-danger">
									<CircleAlert class="h-3.5 w-3.5" /> Already used by {barcodeOwner.name}{barcodeOwner.viaUnit ? ' (selling unit)' : ''}
								</span>
							{:else if barcodeInfo?.checksumOk === false}
								<span class="inline-flex items-center gap-1 text-warning">
									<CircleAlert class="h-3.5 w-3.5" /> {barcodeInfo.symbology} check digit doesn't match. Re-scan or check the number.
								</span>
							{:else if barcodeInfo}
								<span class="inline-flex items-center gap-1 text-success">
									<CircleCheck class="h-3.5 w-3.5" /> {barcodeInfo.symbology}{barcodeInfo.checksumOk ? ' · valid' : ''}{barcodeInfo.issuer ? ` · ${barcodeInfo.issuer}` : ''} · not used by any other product
								</span>
							{:else}
								<span class="text-muted-foreground">Scan with a handheld scanner, use the camera, or generate one.</span>
							{/if}
						</p>
						{#if $errors.barCodeUPC}
							<p class="mt-1 text-xs font-medium text-danger" role="alert">
								{$errors.barCodeUPC}
							</p>
						{/if}
					</div>
				</div>

				{#if lookingUp}
					<div class="gl-panel gl-loading" aria-live="polite">
						<Loader2 class="h-4 w-4 animate-spin text-primary" />
						<span class="text-sm">Looking this barcode up in global product databases…</span>
					</div>
				{:else if globalInfo}
					<div class="gl-panel" aria-live="polite">
						{#if globalInfo.imageUrl}
							<img src={globalInfo.imageUrl} alt="" class="gl-img" referrerpolicy="no-referrer" />
						{:else}
							<span class="gl-img grid place-items-center"><Globe class="h-5 w-5 text-primary" /></span>
						{/if}
						<div class="min-w-0 flex-1 space-y-1.5">
							<p class="text-sm">
								<span class="font-semibold">Found: {globalInfo.name}</span>
								{#if globalInfo.brand}<span class="text-muted-foreground"> · {globalInfo.brand}</span>{/if}
								{#if globalInfo.size}<span class="text-muted-foreground"> · {globalInfo.size}</span>{/if}
							</p>
							{#if filledFields.length}
								<p class="text-xs text-success">Filled in {filledFields.join(', ')}. Review before saving.</p>
							{/if}
							{#if globalInfo.globalCategory}
								<div class="gl-cat">
									<span class="text-xs text-muted-foreground">Global category</span>
									<span class="text-xs font-medium">{globalInfo.globalCategory}{#if globalInfo.globalSubCategory} › {globalInfo.globalSubCategory}{/if}</span>
									{#if localMatch?.source === 'mapping'}
										<span class="gl-tag gl-tag-ok">→ {localMatch.categoryName}{#if localMatch.subCategoryName} › {localMatch.subCategoryName}{/if} · saved mapping</span>
									{:else if localMatch?.categoryId && !localMatch.createSubCategoryName}
										<span class="gl-tag">→ {localMatch.categoryName}{#if localMatch.subCategoryName} › {localMatch.subCategoryName}{/if}</span>
									{/if}
								</div>
								{#if localMatch && localMatch.source !== 'mapping' && (localMatch.createCategoryName || localMatch.createSubCategoryName)}
									<button type="button" class="gl-create" onclick={createFromGlobal} disabled={creatingCategory}>
										{#if creatingCategory}<Loader2 class="h-3.5 w-3.5 animate-spin" />{:else}<FolderPlus class="h-3.5 w-3.5" />{/if}
										{#if localMatch.categoryId}
											Create sub-category “{localMatch.createSubCategoryName}” in {localMatch.categoryName}
										{:else}
											Create “{localMatch.createCategoryName}{localMatch.createSubCategoryName ? ` › ${localMatch.createSubCategoryName}` : ''}”
										{/if}
									</button>
								{/if}
								{#if localMatch?.mappingId && localMatch.source !== 'mapping'}
									<label class="flex items-center gap-2 text-xs text-muted-foreground">
										<input type="checkbox" bind:checked={rememberMapping} class="rounded border-border" />
										Remember my category choice for future scans in “{globalInfo.globalSubCategory || globalInfo.globalCategory}”
									</label>
								{/if}
							{/if}
							<p class="flex flex-wrap gap-x-2 text-[0.6875rem] text-muted-foreground">
								Source:
								{#each globalInfo.sources as src (src.name)}
									<a href={src.url} target="_blank" rel="noopener noreferrer" class="inline-flex items-center gap-0.5 hover:text-primary">{src.name}<ExternalLink class="h-2.5 w-2.5" /></a>
								{/each}
							</p>
						</div>
					</div>
				{:else if lookupNote}
					<div class="gl-note flex flex-wrap items-center justify-between gap-2">
						<span>{lookupNote}</span>
						{#if $form.barCodeUPC}
							<a
								href={`https://www.google.com/search?q=${encodeURIComponent($form.barCodeUPC)}`}
								target="_blank"
								rel="noopener noreferrer"
								class="inline-flex shrink-0 items-center gap-1 font-semibold text-primary hover:underline"
							>
								Look up online <ExternalLink class="h-3 w-3" />
							</a>
						{/if}
					</div>
				{/if}

				<div>
					<label for="prod-name" class="field-label">
						{$t('catalog.products.form.name')} <span class="text-danger" aria-hidden="true">*</span>
					</label>
					<Input
						id="prod-name"
						name="name"
						required
						class={inputClass}
						placeholder="e.g. BRB PVC Insulated Copper Cable 2.5mm"
						aria-invalid={$errors.name ? 'true' : undefined}
						bind:value={$form.name}
					/>
					{#if $errors.name}
						<p class="mt-1 text-xs font-medium text-danger" role="alert">{$errors.name}</p>
					{/if}
				</div>

				<div class="flex items-end gap-3">
					<div class="min-w-0 flex-1">
						<label for="prod-brand" class="field-label">Brand</label>
						<Input id="prod-brand" name="brand" class={inputClass} placeholder="e.g. Vaseline" bind:value={$form.brand} />
					</div>
					{#if $form.imageUrls}
						<div class="flex shrink-0 items-center gap-2">
							<img src={$form.imageUrls} alt="Product" class="h-10 w-10 rounded-md border border-border object-contain bg-white" referrerpolicy="no-referrer" />
							<button type="button" class="text-xs text-muted-foreground hover:text-danger" onclick={() => ($form.imageUrls = '')}>Remove image</button>
						</div>
					{/if}
				</div>

				<div>
					<label for="prod-desc" class="field-label">{$t('catalog.products.form.description')}</label>
					<textarea
						id="prod-desc"
						name="description"
						rows="2"
						class="glass-textarea w-full px-3 py-2 text-sm text-foreground placeholder:text-muted-foreground"
						placeholder="Specifications, pack size, warranty notes..."
						bind:value={$form.description}
					></textarea>
				</div>
			</fieldset>

			<!-- Section 2: Classification & Sourcing -->
			<fieldset class="form-section space-y-4">
				<legend class="form-legend">Classification & Sourcing</legend>

				<div class="grid grid-cols-1 gap-4 sm:grid-cols-2">
					<div>
						<label class="field-label">Category <span class="text-danger" aria-hidden="true">*</span></label>
						<Select
							bind:value={$form.categoryId}
							options={categoryOptions}
							placeholder={$t('catalog.products.form.select_category')}
							style="h-10"
							onchange={(val) => {
								$form.subCategoryId = '';
								loadSubCategories(Number(val));
							}}
						/>
						{#if $errors.categoryId}
							<p class="mt-1 text-xs font-medium text-danger" role="alert">{$errors.categoryId}</p>
						{/if}
					</div>

					<div>
						<div class="mb-1.5 flex items-center justify-between gap-2">
							<label class="field-label mb-0">Sub-Category</label>
							{#if onNavigate}
								<button
									type="button"
									class="text-[11px] font-semibold text-primary hover:underline"
									onclick={() => {
										open = false;
										onNavigate('sub-categories');
									}}
								>
									+ Manage
								</button>
							{/if}
						</div>
						<Select
							bind:value={$form.subCategoryId}
							options={subCategoryOptions}
							placeholder={subCategoryPlaceholder}
							style="h-10"
						/>
					</div>

					<div>
						<label class="field-label">Supplier <span class="text-danger" aria-hidden="true">*</span></label>
						<Select
							bind:value={$form.supplierId}
							options={supplierOptions}
							placeholder={$t('catalog.products.form.select_supplier')}
							style="h-10"
						/>
						{#if $errors.supplierId}
							<p class="mt-1 text-xs font-medium text-danger" role="alert">{$errors.supplierId}</p>
						{/if}
					</div>

					<div>
						<label class="field-label">Default Location <span class="text-danger" aria-hidden="true">*</span></label>
						<Select
							bind:value={$form.locationId}
							options={locationOptions}
							placeholder={$t('catalog.products.form.default_location')}
							style="h-10"
						/>
						{#if $errors.locationId}
							<p class="mt-1 text-xs font-medium text-danger" role="alert">{$errors.locationId}</p>
						{/if}
					</div>
				</div>

				<div>
					<label class="field-label">Catalog Status</label>
					<Select
						bind:value={$form.status}
						options={statusOptions}
						placeholder="Active"
						style="h-10"
					/>
				</div>
			</fieldset>

			<!-- Section 3: Pricing & Tax -->
			<fieldset class="form-section space-y-4">
				<div class="flex flex-wrap items-center justify-between gap-2">
					<legend class="form-legend mb-0">Pricing & Tax</legend>
					{#if marginPreview}
						<span
							class="badge-{marginPreview.profit >= 0 ? 'success' : 'danger'} num-mono text-[11px]"
						>
							Margin: {formatCurrency(marginPreview.profit)} ({marginPreview.marginPct.toFixed(1)}%)
						</span>
					{/if}
				</div>

				<div class="grid grid-cols-1 gap-4 sm:grid-cols-2">
					<div>
						<label for="prod-purchase-price" class="field-label">
							{$t('catalog.products.form.purchase_price')}
						</label>
						<div class="relative">
							<span
								class="pointer-events-none absolute top-1/2 left-3 -translate-y-1/2 text-xs font-semibold text-muted-foreground"
							>
								{$settings.currency_symbol}
							</span>
							<Input
								id="prod-purchase-price"
								name="purchasePrice"
								type="number"
								inputmode="decimal"
								min="0"
								step="any"
								class="{inputClass} num-mono pl-9"
								placeholder="0.00"
								bind:value={$form.purchasePrice}
							/>
						</div>
						{#if $errors.purchasePrice}
							<p class="mt-1 text-xs font-medium text-danger" role="alert">
								{$errors.purchasePrice}
							</p>
						{/if}
					</div>

					<div>
						<label for="prod-selling-price" class="field-label">
							{$t('catalog.products.form.selling_price')}
							<span class="text-danger" aria-hidden="true">*</span>
						</label>
						<div class="relative">
							<span
								class="pointer-events-none absolute top-1/2 left-3 -translate-y-1/2 text-xs font-semibold text-muted-foreground"
							>
								{$settings.currency_symbol}
							</span>
							<Input
								id="prod-selling-price"
								name="sellingPrice"
								type="number"
								inputmode="decimal"
								min="0"
								step="any"
								required
								class="{inputClass} num-mono pl-9 font-semibold"
								placeholder="0.00"
								bind:value={$form.sellingPrice}
							/>
						</div>
						{#if $errors.sellingPrice}
							<p class="mt-1 text-xs font-medium text-danger" role="alert">
								{$errors.sellingPrice}
							</p>
						{/if}
					</div>
				</div>

				<div>
					<label class="field-label">Tax Profile</label>
					<Select
						bind:value={taxClassId}
						options={taxClassOptions}
						placeholder="Global Default Tax"
						style="h-10"
					/>
				</div>
			</fieldset>

			<!-- Section 4: Units of Measure -->
			<fieldset class="form-section space-y-4">
				<legend class="form-legend">Units of Measure</legend>
				<div>
					<label class="field-label">Base Stock Unit</label>
					<Select
						bind:value={baseUnitId}
						options={baseUnitOptions}
						placeholder="Select base unit"
						style="h-10"
					/>
					<p class="field-hint">The unit stock levels are tracked in (e.g. Pieces, Meters, Feet).</p>
				</div>

				<div
					class="flex items-center justify-between gap-3 rounded-lg border border-border/60 bg-background/40 px-3.5 py-3"
				>
					<div class="space-y-0.5">
						<label
							class="cursor-pointer text-sm font-medium text-foreground"
							for="allow-fractional"
						>
							Allow fractional quantities
						</label>
						<p class="text-xs text-muted-foreground">Enable decimal checkout for wire, cable, or weight.</p>
					</div>
					<Switch id="allow-fractional" bind:checked={allowFractional} />
				</div>
			</fieldset>

			<!-- Section 5: Warranty & Serials -->
			<fieldset class="form-section space-y-4">
				<legend class="form-legend">Warranty & Serial Numbers</legend>
				<div class="grid gap-3 sm:grid-cols-[1fr_auto]">
					<div>
						<label class="field-label" for="warranty-period">Warranty period</label>
						<div class="flex gap-2">
							<Input id="warranty-period" type="number" min="0" step="1" class="h-10 w-28" bind:value={warrantyValue} />
							<Select
								bind:value={warrantyUnit}
								options={[
									{ value: 'days', label: 'Days' },
									{ value: 'months', label: 'Months' },
									{ value: 'years', label: 'Years' }
								]}
								style="h-10"
							/>
						</div>
						<p class="field-hint">{warrantyDays > 0 ? `Every unit sold gets a certificate valid for ${warrantyDays} days.` : '0 = no warranty.'}</p>
					</div>
				</div>
				{#if warrantyDays > 0}
					<div class="grid gap-3 sm:grid-cols-2">
						<div>
							<label class="field-label">Warranty type</label>
							<Select
								bind:value={warrantyType}
								options={[
									{ value: 'replacement', label: 'Replacement' },
									{ value: 'repair', label: 'Repair / service' },
									{ value: 'replacement_then_repair', label: 'Replacement, then repair' }
								]}
								style="h-10"
							/>
						</div>
						<div>
							<label class="field-label">Honoured by</label>
							<Select
								bind:value={warrantyProvider}
								options={[
									{ value: 'shop', label: 'Shop warranty' },
									{ value: 'brand', label: 'Brand / manufacturer' },
									{ value: 'supplier', label: 'Supplier / distributor' }
								]}
								style="h-10"
							/>
						</div>
					</div>
					<div>
						<label class="field-label" for="warranty-terms">Terms (optional)</label>
						<textarea
							id="warranty-terms"
							bind:value={warrantyTerms}
							rows="2"
							class="w-full rounded-lg border border-input bg-background p-2 text-sm"
							placeholder="e.g. Covers manufacturing defects; not physical or liquid damage."
						></textarea>
					</div>
				{/if}
				<div>
					<label class="field-label">Serial / IMEI tracking</label>
					<Select
						bind:value={serialTracking}
						options={[
							{ value: 'none', label: 'Not tracked' },
							{ value: 'optional', label: 'Optional — scan if available' },
							{ value: 'required', label: 'Required — one per unit at the till' }
						]}
						style="h-10"
					/>
					<p class="field-hint">Use “Required” for phones, laptops and appliances so each unit's warranty can be found by its serial or IMEI.</p>
				</div>
			</fieldset>

			{#if !editing}
				<fieldset class="form-section space-y-4">
					<legend class="form-legend">Opening Stock (Optional)</legend>
					<p class="text-xs text-muted-foreground">
						Already have units on the shelf? Enter an opening quantity here to post the initial FIFO batch automatically when you save — ready to sell at POS immediately.
					</p>
					<div class="grid grid-cols-1 gap-4 sm:grid-cols-2">
						<div>
							<label class="field-label" for="prod-opening-qty">Initial On-Hand Quantity</label>
							<Input
								id="prod-opening-qty"
								type="number"
								step="any"
								min="0"
								bind:value={openingQty}
								placeholder="e.g. 25"
							/>
						</div>
						<div>
							<label class="field-label" for="prod-opening-cost">Opening Unit Cost</label>
							<Input
								id="prod-opening-cost"
								type="number"
								step="any"
								min="0"
								bind:value={openingUnitCost}
								placeholder={$form.purchasePrice ? `Defaults to ${$form.purchasePrice}` : 'Defaults to Purchase Price'}
							/>
						</div>
						<div>
							<label class="field-label" for="prod-opening-batch">Batch / Lot Code (optional)</label>
							<Input
								id="prod-opening-batch"
								type="text"
								bind:value={openingBatchNumber}
								placeholder="Auto-generated if blank"
							/>
						</div>
						<div>
							<label class="field-label" for="prod-opening-expiry">Expiry Date (optional)</label>
							<Input
								id="prod-opening-expiry"
								type="date"
								bind:value={openingExpiryDate}
							/>
						</div>
					</div>
				</fieldset>
			{/if}
		</form>

		<!-- Selling & Purchasing Units Section (when editing existing product) -->
		{#if editing}
			<fieldset class="form-section space-y-4">
				<div class="flex flex-wrap items-center justify-between gap-2">
					<legend class="form-legend mb-0">Dynamic Selling & Purchasing Units ({productUnits.length})</legend>
					{#if baseUnit?.Dimension?.Code === 'length'}
						<div class="flex flex-wrap items-center gap-1.5">
							<Button
								type="button"
								size="sm"
								variant="outline"
								class="h-7 px-2 text-[11px]"
								disabled={applyingPreset}
								onclick={() =>
									applyDimensionPreset([
										{ code: 'millimeter' },
										{ code: 'centimeter' },
										{ code: 'foot' }
									])}
							>
								+ mm / cm / ft
							</Button>
							<Button
								type="button"
								size="sm"
								variant="outline"
								class="h-7 px-2 text-[11px]"
								disabled={applyingPreset}
								onclick={() =>
									applyDimensionPreset([
										{ code: 'coil', factor: 100 },
										{ code: 'roll', factor: 50 }
									])}
							>
								+ Coil (100) & Roll (50)
							</Button>
						</div>
					{:else if baseUnit?.Dimension?.Code === 'mass'}
						<Button
							type="button"
							size="sm"
							variant="outline"
							class="h-7 px-2 text-[11px]"
							disabled={applyingPreset}
							onclick={() =>
								applyDimensionPreset([{ code: 'gram' }, { code: 'pound' }])}
						>
							+ g / lb
						</Button>
					{:else if baseUnit?.Dimension?.Code === 'volume'}
						<Button
							type="button"
							size="sm"
							variant="outline"
							class="h-7 px-2 text-[11px]"
							disabled={applyingPreset}
							onclick={() => applyDimensionPreset([{ code: 'milliliter' }])}
						>
							+ mL
						</Button>
					{/if}
				</div>
				<p class="text-xs text-muted-foreground">
					Configure packaging (e.g. 1 coil = 100 {baseUnit?.Symbol ?? 'm'}), custom unit prices, or barcodes.
					{#if baseUnit?.Dimension?.Code && ['length', 'mass', 'volume', 'area'].includes(baseUnit.Dimension.Code)}
						Physical units in <strong>{baseUnit.Dimension.Name}</strong> also auto-convert across POS, POs & stock ops.
					{/if}
				</p>

				{#if productUnits.length > 0}
					<div class="custom-scrollbar overflow-x-auto rounded-lg border border-border/70">
						<table class="glass-table min-w-[34rem]">
							<thead>
								<tr>
									<th>Unit</th>
									<th class="text-right">Factor</th>
									<th class="text-right">Sell Price</th>
									<th class="text-right">Cost Price</th>
									<th>Barcode</th>
									<th class="w-24 text-right">Actions</th>
								</tr>
							</thead>
							<tbody>
								{#each productUnits as pu (pu.UnitID)}
									<tr>
										<td>
											<span class="text-sm font-medium text-foreground">{pu.Unit?.Name ?? '—'}</span>
											<span class="text-xs text-muted-foreground"> ({pu.Unit?.Symbol ?? ''})</span>
										</td>
										<td class="col-num">
											{pu.Factor}
											{#if baseUnit?.Symbol}
												<span class="text-[11px] text-muted-foreground">{baseUnit.Symbol}</span>
											{/if}
										</td>
										<td class="col-num">
											{#if pu.Price > 0}
												{formatCurrency(pu.Price)}
											{:else}
												<span class="text-xs text-muted-foreground">
													Auto ({formatCurrency((Number($form.sellingPrice) || 0) * pu.Factor)})
												</span>
											{/if}
										</td>
										<td class="col-num">
											{#if pu.PurchasePrice > 0}
												{formatCurrency(pu.PurchasePrice)}
											{:else}
												<span class="text-xs text-muted-foreground">
													Auto ({formatCurrency((Number($form.purchasePrice) || 0) * pu.Factor)})
												</span>
											{/if}
										</td>
										<td class="num-mono text-xs text-muted-foreground">{pu.Barcode || '—'}</td>
										<td class="text-right">
											<div class="inline-flex items-center gap-1">
												<Button
													type="button"
													size="sm"
													variant="ghost"
													class="h-7 px-2 text-xs text-primary hover:bg-primary/10"
													onclick={() => editSellingUnit(pu)}
												>
													Edit
												</Button>
												<Button
													type="button"
													size="sm"
													variant="ghost"
													class="h-7 w-7 p-0 text-danger hover:bg-danger/10"
													aria-label="Delete selling unit"
													onclick={() => deleteSellingUnit(pu.UnitID)}
												>
													<Trash2 class="h-3.5 w-3.5" />
												</Button>
											</div>
										</td>
									</tr>
								{/each}
							</tbody>
						</table>
					</div>
				{/if}

				<div class="space-y-3 rounded-xl border border-border/70 bg-background/45 p-3.5">
					<div class="flex items-center justify-between gap-2">
						<span class="text-xs font-semibold text-foreground">
							{editingUnitId ? 'Edit Unit Configuration' : 'Add Selling / Purchase Unit'}
						</span>
						<div class="flex items-center gap-3">
							{#if editingUnitId}
								<button
									type="button"
									class="text-xs font-medium text-muted-foreground hover:text-foreground"
									onclick={resetNewUnit}
								>
									Cancel edit
								</button>
							{/if}
							<button
								type="button"
								class="text-xs font-semibold text-primary hover:underline"
								onclick={() => (showCustomUnitForm = !showCustomUnitForm)}
							>
								{showCustomUnitForm ? 'Hide custom unit' : '+ Create custom unit'}
							</button>
						</div>
					</div>

					{#if showCustomUnitForm}
						<div class="space-y-3 rounded-lg border border-border/70 bg-muted/40 p-3">
							<div class="grid grid-cols-1 gap-2 sm:grid-cols-3">
								<Input
									class="{inputClass} h-9 text-xs"
									placeholder="Code (coil_100)"
									bind:value={customUnitCode}
								/>
								<Input
									class="{inputClass} h-9 text-xs"
									placeholder="Name (100m Coil)"
									bind:value={customUnitName}
								/>
								<Input
									class="{inputClass} h-9 text-xs"
									placeholder="Symbol (coil)"
									bind:value={customUnitSymbol}
								/>
							</div>
							<div class="grid grid-cols-1 gap-2 sm:grid-cols-2">
								<Select
									bind:value={customUnitDimensionCode}
									options={dimensionOptions}
									style="h-9 text-xs"
								/>
								{#if customUnitDimensionCode !== 'packaging'}
									<Input
										type="number"
										min="0"
										step="any"
										class="{inputClass} num-mono h-9 text-xs"
										placeholder="Dimension factor"
										bind:value={customUnitFactor}
									/>
								{/if}
							</div>
							<div class="flex justify-end gap-2">
								<Button
									type="button"
									size="sm"
									variant="secondary"
									class="h-8 px-3 text-xs"
									onclick={() => (showCustomUnitForm = false)}
								>
									Cancel
								</Button>
								<Button
									type="button"
									size="sm"
									class="btn-soothe h-8 px-3 text-xs font-semibold"
									disabled={creatingCustomUnit || !customUnitCode.trim() || !customUnitName.trim()}
									onclick={createCustomUnit}
								>
									{creatingCustomUnit ? 'Creating...' : 'Create unit'}
								</Button>
							</div>
						</div>
					{/if}

					<Select
						value={newUnitId}
						options={sellingUnitOptions}
						placeholder="Select unit"
						style="h-10"
						onchange={(val) => onNewUnitSelect(val)}
					/>

					<div class="grid grid-cols-2 gap-3 sm:grid-cols-4">
						<div>
							<label class="field-label" for="unit-factor">Factor</label>
							<Input
								id="unit-factor"
								type="number"
								min="0"
								step="any"
								class="{inputClass} num-mono"
								placeholder="100"
								bind:value={newFactor}
							/>
						</div>
						<div>
							<label class="field-label" for="unit-price">Sell Price</label>
							<Input
								id="unit-price"
								type="number"
								min="0"
								step="any"
								class="{inputClass} num-mono"
								placeholder="0.00"
								bind:value={newPrice}
							/>
						</div>
						<div>
							<label class="field-label" for="unit-buy">Cost Price</label>
							<Input
								id="unit-buy"
								type="number"
								min="0"
								step="any"
								class="{inputClass} num-mono"
								placeholder="0.00"
								bind:value={newPurchasePrice}
							/>
						</div>
						<div>
							<label class="field-label" for="unit-barcode">Barcode</label>
							<Input
								id="unit-barcode"
								class="{inputClass} num-mono"
								placeholder="Optional"
								bind:value={newBarcode}
							/>
						</div>
					</div>

					{#if newUnitId && newFactor && newFactor > 0}
						{@const selU = units.find((u) => String(u.ID) === newUnitId)}
						<p class="rounded-lg bg-sky-500/8 px-3 py-1.5 font-mono text-[11px] text-sky-800">
							1 {selU?.Symbol || selU?.Name || 'unit'} = {newFactor} {baseUnit?.Symbol ?? 'base'} ·
							Derived sell: {formatCurrency((Number($form.sellingPrice) || 0) * newFactor)} ·
							Derived cost: {formatCurrency((Number($form.purchasePrice) || 0) * newFactor)}
						</p>
					{/if}

					<div class="flex items-center justify-between gap-3">
						<div class="flex items-center gap-2">
							<Switch id="new-unit-active" bind:checked={newIsActive} />
							<label class="cursor-pointer text-sm text-foreground" for="new-unit-active"
								>Active</label
							>
						</div>
						<Button
							type="button"
							variant="outline"
							size="sm"
							class="h-9 gap-1.5"
							disabled={savingUnit || !newUnitId}
							onclick={saveSellingUnit}
						>
							<Plus class="h-3.5 w-3.5" />
							{savingUnit ? 'Saving...' : editingUnitId ? 'Update Unit' : 'Save Unit'}
						</Button>
					</div>
				</div>
			</fieldset>
		{/if}
	</div>

	{#snippet footer()}
		<div class="flex flex-wrap items-center justify-between gap-3">
			<div class="flex items-center gap-2">
				<Button
					type="button"
					variant="ghost"
					onclick={() => {
						open = false;
						oncancel?.();
					}}
				>
					Cancel
				</Button>
				<Button
					type="button"
					variant="secondary"
					class={btnSecondary}
					onclick={() => {
						reset();
						baseUnitId = '';
						allowFractional = false;
						taxClassId = '';
						setWarrantyFromDays(0);
						serialTracking = 'none';
						resetNewUnit();
					}}
				>
					{$t('catalog.common.reset')}
				</Button>
			</div>

			<Button
				type="submit"
				form={formId}
				class="btn-soothe h-10 px-6 text-sm font-semibold"
				disabled={saving}
			>
				{#if saving}
					<Loader2 class="mr-2 h-4 w-4 animate-spin" />
				{/if}
				{editing ? $t('catalog.common.update') : $t('catalog.common.create')}
			</Button>
		</div>
	{/snippet}
</FormDrawer>

<CameraScanner
	bind:open={cameraOpen}
	title="Scan product barcode"
	onscan={(code) => applyScannedBarcode(code)}
/>

<style>
	.gl-panel {
		display: flex;
		gap: 0.875rem;
		padding: 0.875rem 1rem;
		border-radius: var(--radius-lg);
		background: hsl(var(--primary) / 0.05);
		box-shadow: inset 0 0 0 1px hsl(var(--primary) / 0.2);
	}
	.gl-loading {
		align-items: center;
		gap: 0.625rem;
	}
	.gl-img {
		width: 3.5rem;
		height: 3.5rem;
		flex: none;
		border-radius: var(--radius-md);
		object-fit: contain;
		background: white;
		box-shadow: inset 0 0 0 1px hsl(var(--border));
	}
	.gl-cat {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: 0.375rem 0.625rem;
	}
	.gl-tag {
		padding: 0.0625rem 0.5rem;
		border-radius: 999px;
		font-size: 0.6875rem;
		font-weight: 600;
		color: hsl(var(--primary));
		background: hsl(var(--primary) / 0.1);
	}
	.gl-tag-ok {
		color: hsl(var(--success));
		background: hsl(var(--success) / 0.12);
	}
	.gl-create {
		display: inline-flex;
		align-items: center;
		gap: 0.375rem;
		height: 1.875rem;
		padding: 0 0.75rem;
		border-radius: var(--radius-md);
		font-size: 0.75rem;
		font-weight: 600;
		color: hsl(var(--primary-foreground));
		background: hsl(var(--primary));
	}
	.gl-create:disabled {
		opacity: 0.6;
	}
	.gl-note {
		padding: 0.5rem 0.75rem;
		border-radius: var(--radius-md);
		font-size: 0.75rem;
		color: hsl(var(--muted-foreground));
		background: hsl(var(--muted) / 0.5);
	}
</style>
