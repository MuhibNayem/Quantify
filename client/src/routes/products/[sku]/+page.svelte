<!-- client/src/routes/products/[sku]/+page.svelte -->
<script lang="ts">
	import { page } from '$app/stores';
	import { toast } from 'svelte-sonner';
	import { Skeleton } from '$lib/components/ui/skeleton';
	import { ArrowLeft, Info, History, QrCode, Download, Printer } from 'lucide-svelte';
	import Breadcrumbs from '$lib/components/ui/breadcrumbs.svelte';
	import ActivityHistory from '$lib/components/activity-history.svelte';
	import { alertsApi, barcodeApi } from '$lib/api/resources';
	import { formatCurrency } from '$lib/utils';
	import { Button } from '$lib/components/ui/button';
	import type { PageData } from './$types';
	import { auth } from '$lib/stores/auth';
	import { settings } from '$lib/stores/settings';
	import { goto } from '$app/navigation';
	import { addRecent } from '$lib/recent';
	import AlertFocus from '$lib/components/alerts/AlertFocus.svelte';
	import ProductStockPanel from '$lib/components/products/ProductStockPanel.svelte';
	import ProductPerformance from '$lib/components/products/ProductPerformance.svelte';
	import { catalogTabHref, locationHref, subCategoryHref, supplierHref } from '$lib/products/links';
	import { DateRangeInput } from '$lib/components/ui/date-input';
	import { addDays, todayIn } from '$lib/analytics/range';
	import { LayoutGrid, Boxes, LineChart } from 'lucide-svelte';

	const formatMoney = (amount?: number | null) =>
		amount != null
			? new Intl.NumberFormat($settings.locale || 'en-US', {
					style: 'currency',
					currency: $settings.currency_code || 'USD'
				}).format(amount)
			: 'N/A';

	let labelFormat = $state<'qr' | 'code128'>('qr');
	let selectedUnitId = $state<string>('');
	let labelBlobUrl = $state<string | null>(null);
	let loadingLabel = $state(false);

	async function loadLabelPreview() {
		if (!product?.SKU) return;
		loadingLabel = true;
		try {
			const blob = await barcodeApi.generate({
				sku: product.SKU,
				format: labelFormat,
				...(selectedUnitId ? { unitId: Number(selectedUnitId) } : {})
			});
			if (labelBlobUrl) URL.revokeObjectURL(labelBlobUrl);
			labelBlobUrl = URL.createObjectURL(blob);
		} catch {
			// Ignore preview errors when endpoint unavailable.
		} finally {
			loadingLabel = false;
		}
	}

	function downloadLabel() {
		if (!labelBlobUrl || !product) return;
		const a = document.createElement('a');
		a.href = labelBlobUrl;
		a.download = `${product.SKU}-${labelFormat}.png`;
		a.click();
	}

	$effect(() => {
		if (product?.SKU) {
			void labelFormat;
			void selectedUnitId;
			void loadLabelPreview();
		}
	});

	$effect(() => {
		if (!auth.hasPermission('products.read')) {
			toast.error('Access Denied', {
				description: 'You do not have permission to view this product.'
			});
			goto('/');
		}
	});

	let { data }: { data: PageData } = $props();

	let product = $derived(data.product);
	const focusAlertId = $derived(Number($page.url.searchParams.get('alert')) || 0);

	// Sections: overview, stock & batches, sales performance (kept in ?tab=).
	const PRODUCT_TABS = [
		{ id: 'overview', label: 'Overview', icon: LayoutGrid },
		{ id: 'stock', label: 'Stock & batches', icon: Boxes },
		{ id: 'performance', label: 'Sales performance', icon: LineChart }
	] as const;
	type ProductTab = (typeof PRODUCT_TABS)[number]['id'];
	const tab = $derived.by<ProductTab>(() => {
		const t = $page.url.searchParams.get('tab');
		return t === 'stock' || t === 'performance' ? t : 'overview';
	});
	function setTab(t: ProductTab) {
		const url = new URL($page.url);
		if (t === 'overview') url.searchParams.delete('tab');
		else url.searchParams.set('tab', t);
		goto(url, { replaceState: true, noScroll: true, keepFocus: true });
	}
	const tz = $derived($settings.timezone || Intl.DateTimeFormat().resolvedOptions().timeZone || 'UTC');
	let perfTo = $state(todayIn($settings.timezone || 'UTC'));
	let perfFrom = $state(addDays(todayIn($settings.timezone || 'UTC'), -89));
	// Without a specific alert in the link, still surface this product's open
	// alerts with their next steps (e.g. links from older notifications).
	let openAlertIds = $state<number[]>([]);
	$effect(() => {
		const pid = product?.ID;
		if (!pid || focusAlertId || !auth.hasPermission('alerts.view')) {
			openAlertIds = [];
			return;
		}
		alertsApi
			.list({ productId: pid, status: 'ACTIVE' })
			.then((res: any) => {
				const rows = Array.isArray(res) ? res : (res?.alerts ?? res?.data ?? []);
				openAlertIds = rows.filter((a: any) => a.ProductID === pid).slice(0, 3).map((a: any) => a.ID);
			})
			.catch(() => (openAlertIds = []));
	});
	let stockHistory = $derived(data.stockHistory);

	$effect(() => {
		if (product?.ID) {
			addRecent({
				type: 'product',
				id: product.ID,
				label: product.Name,
				href: `/products/${encodeURIComponent(product.SKU || String(product.ID))}`
			});
		}
	});

	const statusBadge = (status?: string) => {
		if (!status) return undefined;
		const normalized = status.toLowerCase();
		if (normalized === 'active') return { text: status, variant: 'success' as const };
		if (normalized === 'inactive') return { text: status, variant: 'warning' as const };
		if (normalized === 'archived') return { text: status, variant: 'danger' as const };
		return { text: status, variant: 'info' as const };
	};
</script>

<div class="mx-auto w-full max-w-7xl px-4 py-8 sm:px-6 lg:px-8">
	{#if product}
		{@const badge = statusBadge(product.Status)}
		<div class="space-y-6">
			<Breadcrumbs
				items={[
					{ label: 'Catalog', href: '/catalog' },
					{ label: 'Products', href: '/catalog' },
					{ label: product.Name }
				]}
			/>

			<!-- HEADER -->
			<div class="page-header">
				<div class="min-w-0 space-y-2">
					<p class="overline">Catalog · Product</p>
					<h1 class="page-title truncate">{product.Name}</h1>
					<div class="flex flex-wrap items-center gap-3">
						<span class="num-mono text-sm text-muted-foreground">{product.SKU}</span>
						{#if badge}
							<span class="badge-{badge.variant} capitalize">{badge.text}</span>
						{/if}
					</div>
				</div>
				<div class="flex flex-wrap items-center gap-2">
					<a
						href="/catalog"
						class="btn-soft inline-flex h-10 items-center gap-2 px-4 text-sm font-medium"
					>
						<ArrowLeft class="h-4 w-4" />
						Back to Catalog
					</a>
				</div>
			</div>

			{#if focusAlertId}
				<AlertFocus alertId={focusAlertId} {product} />
			{:else}
				{#each openAlertIds as id (id)}
					<AlertFocus alertId={id} {product} />
				{/each}
			{/if}

			<nav class="pt-tabs" aria-label="Product sections">
				{#each PRODUCT_TABS as t (t.id)}
					<button type="button" class="pt-tab" class:pt-on={tab === t.id} aria-current={tab === t.id ? 'page' : undefined} onclick={() => setTab(t.id)}>
						<t.icon class="h-4 w-4" /> {t.label}
					</button>
				{/each}
			</nav>

			{#if tab === 'stock'}
				<ProductStockPanel productId={product.ID} serialTracking={(product as any).SerialTracking ?? 'none'} onviewsales={() => setTab('performance')} />
			{:else if tab === 'performance'}
				<div class="flex flex-wrap items-center gap-3">
					<DateRangeInput from={perfFrom} to={perfTo} class="w-[19rem] max-w-full" ariaLabel="Sales period" onchange={(f, t) => { perfFrom = f || addDays(perfTo, -364); perfTo = t || todayIn(tz); }} />
					<span class="text-xs text-muted-foreground">Sales of this product in the selected period.</span>
				</div>
				<ProductPerformance productId={product.ID} from={perfFrom} to={perfTo} {tz} onviewstock={() => setTab('stock')} />
			{:else}
			<div class="grid gap-6 lg:grid-cols-3">
				<!-- Product Details -->
				<div class="min-w-0 lg:col-span-2">
					<div class="panel overflow-hidden">
						<div class="panel-header">
							<div class="flex items-center gap-2">
								<Info class="h-4 w-4 text-primary" />
								<h2 class="section-title">Product Details</h2>
							</div>
						</div>
						<div class="panel-body">
							<dl class="grid grid-cols-1 gap-x-6 gap-y-5 text-sm sm:grid-cols-2">
								<div class="min-w-0">
									<dt class="overline">Description</dt>
									<dd class="mt-1 text-foreground">{product.Description || 'N/A'}</dd>
								</div>
								<div class="min-w-0">
									<dt class="overline">Brand</dt>
									<dd class="mt-1 text-foreground">{product.Brand || 'N/A'}</dd>
								</div>
								<div class="min-w-0">
									<dt class="overline">Category</dt>
									<dd class="mt-1 text-foreground">
										{#if product.Category?.Name}
											<a href={catalogTabHref('categories')} class="font-medium text-primary hover:underline">
												{product.Category.Name}
											</a>
										{:else}
											N/A
										{/if}
									</dd>
								</div>
								<div class="min-w-0">
									<dt class="overline">Sub-Category</dt>
									<dd class="mt-1 text-foreground">
										{#if product.SubCategory?.Name && product.SubCategoryID}
											<a href={subCategoryHref(product.SubCategoryID)} class="font-medium text-primary hover:underline">
												{product.SubCategory.Name}
											</a>
										{:else}
											{product.SubCategory?.Name || 'N/A'}
										{/if}
									</dd>
								</div>
								<div class="min-w-0">
									<dt class="overline">Supplier</dt>
									<dd class="mt-1 text-foreground">
										{#if product.Supplier?.Name && product.SupplierID}
											<a href={supplierHref(product.SupplierID)} class="font-medium text-primary hover:underline">
												{product.Supplier.Name}
											</a>
										{:else}
											{product.Supplier?.Name || 'N/A'}
										{/if}
									</dd>
								</div>
								<div class="min-w-0">
									<dt class="overline">Location</dt>
									<dd class="mt-1 text-foreground">
										{#if product.Location?.Name && product.LocationID}
											<a href={locationHref(product.LocationID)} class="font-medium text-primary hover:underline">
												{product.Location.Name}
											</a>
										{:else}
											{product.Location?.Name || 'N/A'}
										{/if}
									</dd>
								</div>
								<div class="min-w-0">
									<dt class="overline">Purchase Price</dt>
									<dd class="num-mono mt-1 text-foreground">
										{formatMoney(product.PurchasePrice)}
									</dd>
								</div>
								<div class="min-w-0">
									<dt class="overline">Selling Price</dt>
									<dd class="num-mono mt-1 text-foreground">
										{formatMoney(product.SellingPrice)}
									</dd>
								</div>
								<div class="min-w-0">
									<dt class="overline">Barcode/UPC</dt>
									<dd class="num-mono mt-1 text-foreground">{product.BarcodeUPC || 'N/A'}</dd>
								</div>
								<div class="min-w-0">
									<dt class="overline">Status</dt>
									<dd class="mt-1.5">
										{#if product.Status}
											{#if badge}
												<span class="badge-{badge.variant} capitalize">
													{badge.text}
												</span>
											{:else}
												<span class="text-muted-foreground">—</span>
											{/if}
										{:else}
											<span class="text-muted-foreground">—</span>
										{/if}
									</dd>
								</div>
							</dl>
						</div>
					</div>
				</div>

				<!-- Stock History -->
				<div class="min-w-0 space-y-6 lg:col-span-1">
					<div class="panel overflow-hidden">
						<div class="panel-header">
							<div class="flex items-center gap-2">
								<History class="h-4 w-4 text-primary" />
								<h2 class="section-title">Stock History</h2>
							</div>
							<button
								type="button"
								onclick={() => setTab('stock')}
								class="text-xs font-semibold text-primary hover:underline"
							>
								Stock & batches →
							</button>
						</div>
						<div class="custom-scrollbar max-h-[26rem] overflow-y-auto">
							<table class="glass-table">
								<thead>
									<tr>
										<th>Type</th>
										<th class="text-right">Qty</th>
										<th>Date</th>
									</tr>
								</thead>
								<tbody>
									{#if (stockHistory || []).length === 0}
										<tr>
											<td colspan={3} class="py-10 text-center text-sm text-muted-foreground">
												No stock adjustments yet
											</td>
										</tr>
									{:else}
										{#each stockHistory || [] as item}
											<tr>
												<td class="font-medium text-foreground">{item.Type}</td>
												<td
													class="col-num font-semibold {item.Type === 'STOCK_IN'
														? 'text-success'
														: 'text-danger'}"
												>
													{item.Type === 'STOCK_IN' ? '+' : '-'}{item.Quantity}
												</td>
												<td class="text-xs text-muted-foreground">
													{new Date(item.AdjustedAt).toLocaleDateString()}
												</td>
											</tr>
										{/each}
									{/if}
								</tbody>
							</table>
						</div>
					</div>

					<div class="panel p-5">
						<div class="mb-3 flex items-center justify-between gap-2">
							<div class="flex items-center gap-2">
								<QrCode class="h-4 w-4 text-primary" />
								<h2 class="section-title">Product Stickers</h2>
							</div>
							<div class="inline-flex rounded-md border border-border p-0.5 text-xs">
								<button
									type="button"
									onclick={() => (labelFormat = 'qr')}
									class="rounded px-2 py-0.5 {labelFormat === 'qr' ? 'bg-primary text-primary-foreground' : ''}"
								>
									QR
								</button>
								<button
									type="button"
									onclick={() => (labelFormat = 'code128')}
									class="rounded px-2 py-0.5 {labelFormat === 'code128' ? 'bg-primary text-primary-foreground' : ''}"
								>
									Barcode
								</button>
							</div>
						</div>

						{#if product.ProductUnits && product.ProductUnits.length > 0 && labelFormat === 'qr'}
							<select bind:value={selectedUnitId} class="glass-input mb-3 h-9 w-full px-2.5 text-xs">
								<option value="">Base Product ({product.SKU})</option>
								{#each product.ProductUnits as pu (pu.ID)}
									<option value={String(pu.UnitID)}>
										{pu.Unit?.Name || `Unit #${pu.UnitID}`} ({pu.Barcode || product.SKU})
									</option>
								{/each}
							</select>
						{/if}

						<div class="flex min-h-[140px] flex-col items-center justify-center rounded-lg border border-dashed border-border bg-white p-4">
							{#if loadingLabel}
								<span class="text-xs text-muted-foreground">Rendering sticker...</span>
							{:else if labelBlobUrl}
								<img src={labelBlobUrl} alt="Product sticker" class="max-h-36 object-contain" />
								<p class="mt-2 text-center font-mono text-xs text-black">{product.Name}</p>
								<p class="font-mono text-[10px] text-neutral-600">{product.SKU}</p>
							{/if}
						</div>

						<div class="mt-3 flex gap-2">
							<Button variant="outline" size="sm" onclick={downloadLabel} disabled={!labelBlobUrl} class="flex-1 gap-1.5 text-xs">
								<Download class="h-3.5 w-3.5" />
								PNG
							</Button>
							<Button variant="outline" size="sm" onclick={() => window.print()} disabled={!labelBlobUrl} class="flex-1 gap-1.5 text-xs">
								<Printer class="h-3.5 w-3.5" />
								Print Sticker
							</Button>
						</div>
					</div>

					<div class="panel p-5">
						<ActivityHistory entity="Product" entityId={product.ID} />
					</div>
				</div>
			</div>
			{/if}
		</div>
	{:else}
		<!-- Loading State -->
		<div class="space-y-6">
			<Skeleton class="h-9 w-64 rounded-lg" />
			<div class="grid gap-6 lg:grid-cols-3">
				<div class="lg:col-span-2">
					<Skeleton class="h-96 w-full rounded-xl" />
				</div>
				<div class="lg:col-span-1">
					<Skeleton class="h-96 w-full rounded-xl" />
				</div>
			</div>
		</div>
	{/if}
</div>

<style>
	.pt-tabs {
		display: flex;
		gap: 0.25rem;
		padding: 0.25rem;
		width: fit-content;
		max-width: 100%;
		overflow-x: auto;
		border-radius: var(--radius-lg);
		background: hsl(var(--muted) / 0.6);
	}
	.pt-tab {
		display: inline-flex;
		align-items: center;
		gap: 0.5rem;
		height: 2.25rem;
		padding: 0 1rem;
		border-radius: var(--radius-md);
		font-size: 0.875rem;
		font-weight: 500;
		color: hsl(var(--muted-foreground));
		white-space: nowrap;
	}
	.pt-tab:hover {
		color: hsl(var(--foreground));
	}
	.pt-on {
		color: hsl(var(--foreground));
		background: hsl(var(--card));
		box-shadow: var(--shadow-sm);
	}
</style>
