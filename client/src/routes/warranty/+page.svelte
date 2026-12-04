<script lang="ts">
	import { onMount } from 'svelte';
	import { page } from '$app/stores';
	import { goto } from '$app/navigation';
	import { toast } from 'svelte-sonner';
	import {
		ShieldCheck,
		Search,
		Wrench,
		ClipboardList,
		Loader2,
		ExternalLink,
		ArrowRight,
		Clock,
		PackageCheck,
		Truck,
		CircleX,
		CheckCircle2,
		Stethoscope,
		Inbox,
		Hand
	} from 'lucide-svelte';
	import { auth } from '$lib/stores/auth';
	import { formatCurrency } from '$lib/utils';
	import { Button } from '$lib/components/ui/button';
	import { Input } from '$lib/components/ui/input';
	import { Label } from '$lib/components/ui/label';
	import FormDrawer from '$lib/components/ui/form-drawer.svelte';
	import Select from '$lib/components/ui/select/select.svelte';
	import EmptyState from '$lib/components/ui/empty-state.svelte';
	import ProductLink from '$lib/components/products/ProductLink.svelte';
	import { suppliersApi } from '$lib/api/resources';
	import {
		warrantyApi,
		batchPricingApi,
		CLAIM_STATUS_LABEL,
		WARRANTY_TYPE_LABEL,
		WARRANTY_PROVIDER_LABEL,
		formatWarrantyPeriod,
		type Warranty,
		type WarrantyClaim,
		type ClaimStatus,
		type SellableBatch
	} from '$lib/api/commerce';
	import type { Supplier } from '$lib/types';

	type Tab = 'lookup' | 'claims' | 'certificates';
	const tab = $derived<Tab>((($page.url.searchParams.get('tab') as Tab) || 'lookup'));
	const canManage = $derived(auth.hasPermission('returns.manage'));

	function setTab(t: Tab) {
		const u = new URL($page.url);
		if (t === 'lookup') u.searchParams.delete('tab');
		else u.searchParams.set('tab', t);
		goto(u, { replaceState: true, noScroll: true, keepFocus: true });
	}

	/* ------------------------------------------------------------ lookup */
	let query = $state($page.url.searchParams.get('q') ?? '');
	let results = $state<Warranty[]>([]);
	let searching = $state(false);
	let searched = $state(false);

	async function runLookup() {
		const q = query.trim();
		if (!q) return;
		searching = true;
		try {
			const r = await warrantyApi.lookup(q);
			results = r.warranties;
			searched = true;
			const u = new URL($page.url);
			u.searchParams.set('q', q);
			goto(u, { replaceState: true, noScroll: true, keepFocus: true });
		} catch {
			toast.error('Lookup failed');
		} finally {
			searching = false;
		}
	}

	/* ------------------------------------------------------------ claims */
	let claimStatus = $state<string>('open');
	let claimQuery = $state('');
	let claims = $state<WarrantyClaim[]>([]);
	let claimCounts = $state<Record<string, number>>({});
	let claimsLoading = $state(false);

	async function loadClaims() {
		if (!canManage) return;
		claimsLoading = true;
		try {
			const r = await warrantyApi.listClaims({ status: claimStatus, q: claimQuery || undefined, limit: 100 });
			claims = r.claims;
			claimCounts = r.counts;
		} catch {
			toast.error('Could not load claims');
		} finally {
			claimsLoading = false;
		}
	}

	const openCount = $derived(
		['received', 'diagnosing', 'sent_to_vendor', 'in_repair', 'repaired', 'replaced', 'rejected'].reduce(
			(a, k) => a + (claimCounts[k] ?? 0),
			0
		)
	);
	const statusChips = $derived([
		{ key: 'open', label: 'Open', n: openCount },
		{ key: 'received', label: 'Received', n: claimCounts.received ?? 0 },
		{ key: 'diagnosing', label: 'Diagnosing', n: claimCounts.diagnosing ?? 0 },
		{ key: 'sent_to_vendor', label: 'At vendor', n: claimCounts.sent_to_vendor ?? 0 },
		{ key: 'in_repair', label: 'In repair', n: claimCounts.in_repair ?? 0 },
		{
			key: 'ready',
			label: 'Ready to hand over',
			n: (claimCounts.repaired ?? 0) + (claimCounts.replaced ?? 0) + (claimCounts.rejected ?? 0)
		},
		{ key: 'handed_over', label: 'Closed', n: claimCounts.handed_over ?? 0 },
		{ key: 'all', label: 'All', n: Object.values(claimCounts).reduce((a, b) => a + b, 0) }
	]);
	const visibleClaims = $derived(
		claimStatus === 'ready' ? claims.filter((c) => ['repaired', 'replaced', 'rejected'].includes(c.Status)) : claims
	);

	/* ------------------------------------------------------- certificates */
	let certStatus = $state('active');
	let certs = $state<Warranty[]>([]);
	let certTotal = $state(0);
	let certPage = $state(1);
	let certLoading = $state(false);
	async function loadCerts() {
		certLoading = true;
		try {
			const r = await warrantyApi.list({ status: certStatus, page: certPage, limit: 25 });
			certs = r.warranties;
			certTotal = r.total;
		} catch {
			toast.error('Could not load warranties');
		} finally {
			certLoading = false;
		}
	}

	/* ----------------------------------------------------- start a claim */
	let startOpen = $state(false);
	let startFor = $state<Warranty | null>(null);
	let issue = $state('');
	let allowExpired = $state(false);
	let starting = $state(false);
	function openStart(w: Warranty) {
		startFor = w;
		issue = '';
		allowExpired = false;
		startOpen = true;
	}
	async function submitStart(e: SubmitEvent) {
		e.preventDefault();
		if (!startFor || !issue.trim()) return;
		starting = true;
		try {
			const c = await warrantyApi.createClaim({
				warrantyId: startFor.ID,
				issueDescription: issue.trim(),
				allowExpired
			});
			toast.success(`Claim ${c.ClaimNumber} opened`);
			startOpen = false;
			await openClaim(c.ID);
			if (tab === 'lookup' && query) void runLookup();
		} catch (err: any) {
			toast.error(err?.response?.data?.error || err?.message || 'Could not open claim');
		} finally {
			starting = false;
		}
	}

	/* ------------------------------------------------------ claim drawer */
	let claimOpen = $state(false);
	let claim = $state<WarrantyClaim | null>(null);
	let nextSteps = $state<ClaimStatus[]>([]);
	let step = $state<ClaimStatus | ''>('');
	let note = $state('');
	let diagnosis = $state('');
	let resolution = $state('');
	let vendorId = $state<string>('');
	let vendorRef = $state('');
	let replBatch = $state<string>('');
	let replSerial = $state('');
	let repairCost = $state('');
	let chargeToVendor = $state(false);
	let suppliers = $state<Supplier[]>([]);
	let replBatches = $state<SellableBatch[]>([]);
	let moving = $state(false);

	async function openClaim(id: number) {
		try {
			const r = await warrantyApi.getClaim(id);
			claim = r.claim;
			nextSteps = r.next;
			step = r.next[0] ?? '';
			note = diagnosis = resolution = vendorRef = replSerial = repairCost = '';
			vendorId = r.claim.VendorSupplierID ? String(r.claim.VendorSupplierID) : '';
			replBatch = '';
			chargeToVendor = r.claim.Warranty?.Provider === 'brand' || r.claim.Warranty?.Provider === 'supplier';
			claimOpen = true;
			if (suppliers.length === 0) suppliers = (await suppliersApi.list()) ?? [];
			if (r.next.includes('replaced')) {
				replBatches = (await batchPricingApi.sellable(r.claim.ProductID)).batches;
			}
		} catch {
			toast.error('Could not open claim');
		}
	}

	async function submitStep(e: SubmitEvent) {
		e.preventDefault();
		if (!claim || !step) return;
		if (step === 'sent_to_vendor' && !vendorId) {
			toast.error('Choose where the unit is being sent');
			return;
		}
		moving = true;
		try {
			const r = await warrantyApi.transition(claim.ID, {
				status: step,
				note: note.trim() || undefined,
				diagnosis: diagnosis.trim() || undefined,
				resolution: resolution.trim() || undefined,
				vendorSupplierId: vendorId ? Number(vendorId) : undefined,
				vendorReference: vendorRef.trim() || undefined,
				replacementBatchId: replBatch ? Number(replBatch) : undefined,
				replacementSerial: replSerial.trim() || undefined,
				repairCost: repairCost ? String(repairCost) : undefined,
				chargeToVendor
			});
			claim = r.claim;
			nextSteps = r.next;
			step = r.next[0] ?? '';
			note = diagnosis = resolution = '';
			toast.success(`Claim moved to ${CLAIM_STATUS_LABEL[r.claim.Status]}`);
			void loadClaims();
		} catch (err: any) {
			toast.error(err?.response?.data?.error || err?.message || 'Could not update claim');
		} finally {
			moving = false;
		}
	}

	/* --------------------------------------------------------- helpers */
	const fmtDate = (v?: string | null) =>
		v ? new Date(v).toLocaleDateString(undefined, { day: 'numeric', month: 'short', year: 'numeric' }) : '—';
	const fmtDateTime = (v?: string | null) =>
		v ? new Date(v).toLocaleString(undefined, { day: 'numeric', month: 'short', hour: '2-digit', minute: '2-digit' }) : '';

	function coverage(w: Warranty): number {
		const total = new Date(w.EndDate).getTime() - new Date(w.StartDate).getTime();
		const left = new Date(w.EndDate).getTime() - Date.now();
		return total > 0 ? Math.max(0, Math.min(100, (left / total) * 100)) : 0;
	}

	const STATUS_TONE: Record<string, string> = {
		received: 'bg-sky-500/12 text-sky-700 dark:text-sky-300',
		diagnosing: 'bg-violet-500/12 text-violet-700 dark:text-violet-300',
		sent_to_vendor: 'bg-amber-500/14 text-amber-700 dark:text-amber-300',
		in_repair: 'bg-orange-500/12 text-orange-700 dark:text-orange-300',
		repaired: 'bg-emerald-500/12 text-emerald-700 dark:text-emerald-300',
		replaced: 'bg-teal-500/12 text-teal-700 dark:text-teal-300',
		rejected: 'bg-destructive/12 text-destructive',
		handed_over: 'bg-muted text-muted-foreground',
		cancelled: 'bg-muted text-muted-foreground'
	};
	const STEP_ICON: Record<string, typeof Clock> = {
		received: Inbox,
		diagnosing: Stethoscope,
		sent_to_vendor: Truck,
		in_repair: Wrench,
		repaired: CheckCircle2,
		replaced: PackageCheck,
		rejected: CircleX,
		handed_over: Hand,
		cancelled: CircleX
	};
	const PIPELINE: ClaimStatus[] = ['received', 'diagnosing', 'sent_to_vendor', 'in_repair', 'repaired', 'handed_over'];

	$effect(() => {
		if (tab === 'claims') void loadClaims();
	});
	$effect(() => {
		void certStatus;
		void certPage;
		if (tab === 'certificates') void loadCerts();
	});

	onMount(async () => {
		if (query) await runLookup();
		const claimParam = Number($page.url.searchParams.get('claim'));
		if (claimParam > 0) await openClaim(claimParam);
	});
</script>

<svelte:head><title>Warranty & service · Quantify</title></svelte:head>

<div class="mx-auto w-full max-w-[1400px] space-y-5 px-4 pb-10 sm:px-6">
	<header class="flex flex-wrap items-end justify-between gap-4">
		<div>
			<p class="text-xs font-semibold tracking-[0.14em] text-muted-foreground uppercase">After-sales</p>
			<h1 class="mt-1 flex items-center gap-2 text-2xl font-semibold tracking-tight">
				<ShieldCheck class="h-6 w-6 text-emerald-600" /> Warranty & service
			</h1>
			<p class="mt-1 max-w-2xl text-sm text-muted-foreground">
				Find any sold unit by invoice, serial/IMEI or phone, check its cover, and run the repair or replacement through to
				hand-over — with stock and accounts updated automatically.
			</p>
		</div>
		<div class="inline-flex rounded-xl border border-border bg-muted/40 p-1" role="tablist">
			{#each [{ k: 'lookup', l: 'Lookup', i: Search }, { k: 'claims', l: 'Claims desk', i: Wrench }, { k: 'certificates', l: 'Certificates', i: ClipboardList }] as t (t.k)}
				{#if t.k !== 'claims' || canManage}
					<button
						role="tab"
						aria-selected={tab === t.k}
						onclick={() => setTab(t.k as Tab)}
						class="inline-flex items-center gap-1.5 rounded-lg px-3 py-1.5 text-sm font-medium transition {tab === t.k
							? 'bg-background text-foreground shadow-sm'
							: 'text-muted-foreground hover:text-foreground'}"
					>
						<t.i class="h-4 w-4" />
						{t.l}
						{#if t.k === 'claims' && openCount > 0}
							<span class="rounded-full bg-amber-500/15 px-1.5 text-[11px] font-semibold text-amber-700">{openCount}</span>
						{/if}
					</button>
				{/if}
			{/each}
		</div>
	</header>

	{#if tab === 'lookup'}
		<section class="rounded-2xl border border-border bg-card p-5 shadow-sm">
			<form
				class="flex flex-col gap-3 sm:flex-row"
				onsubmit={(e) => {
					e.preventDefault();
					runLookup();
				}}
			>
				<div class="relative flex-1">
					<Search class="pointer-events-none absolute top-1/2 left-3.5 h-5 w-5 -translate-y-1/2 text-muted-foreground" />
					<!-- svelte-ignore a11y_autofocus -->
					<input
						autofocus
						bind:value={query}
						placeholder="Invoice no., serial / IMEI, customer phone, or warranty no."
						class="h-12 w-full rounded-xl border border-input bg-background pr-4 pl-11 text-base outline-none focus:ring-2 focus:ring-ring"
						aria-label="Warranty search"
					/>
				</div>
				<Button type="submit" class="h-12 px-6 text-base" disabled={searching || !query.trim()}>
					{#if searching}<Loader2 class="h-4 w-4 animate-spin" />{/if} Find cover
				</Button>
			</form>
			<p class="mt-2 text-xs text-muted-foreground">Scanning a serial or IMEI barcode works too.</p>
		</section>

		{#if searched && results.length === 0}
			<EmptyState
				title="No warranty found"
				description="Check the number, or search the invoice. Items sold before warranty tracking was switched on won't have a certificate."
			/>
		{/if}

		<div class="grid gap-4 md:grid-cols-2 xl:grid-cols-3">
			{#each results as w (w.ID)}
				{@const pct = coverage(w)}
				<article class="flex flex-col rounded-2xl border border-border bg-card p-4 shadow-sm">
					<div class="flex items-start justify-between gap-3">
						<div class="min-w-0">
							<ProductLink product={w.Product} id={w.ProductID} showSku class="font-semibold" />
							<p class="mt-0.5 font-mono text-xs text-muted-foreground">{w.WarrantyNumber}</p>
						</div>
						<span
							class="shrink-0 rounded-full px-2 py-0.5 text-[11px] font-semibold {w.IsExpired
								? 'bg-destructive/12 text-destructive'
								: w.Status === 'claimed'
									? 'bg-amber-500/14 text-amber-700'
									: 'bg-emerald-500/12 text-emerald-700 dark:text-emerald-300'}"
						>
							{w.IsExpired ? 'Expired' : w.Status === 'claimed' ? 'Claim open' : 'Covered'}
						</span>
					</div>

					<dl class="mt-3 grid grid-cols-2 gap-x-3 gap-y-1.5 text-xs">
						{#if w.SerialNumber}
							<dt class="text-muted-foreground">Serial / IMEI</dt>
							<dd class="font-mono">{w.SerialNumber}</dd>
						{/if}
						<dt class="text-muted-foreground">Cover</dt>
						<dd>{formatWarrantyPeriod(w.DurationDays)} · {WARRANTY_TYPE_LABEL[w.Type] ?? 'Warranty'}</dd>
						{#if w.Provider}
							<dt class="text-muted-foreground">Honoured by</dt>
							<dd>{WARRANTY_PROVIDER_LABEL[w.Provider]}</dd>
						{/if}
						<dt class="text-muted-foreground">Sold</dt>
						<dd>{fmtDate(w.StartDate)}</dd>
						<dt class="text-muted-foreground">Valid until</dt>
						<dd class={w.IsExpired ? 'text-destructive' : ''}>{fmtDate(w.EndDate)}</dd>
						{#if w.CustomerName || w.CustomerPhone}
							<dt class="text-muted-foreground">Customer</dt>
							<dd class="truncate">{w.CustomerName}{w.CustomerPhone ? ` · ${w.CustomerPhone}` : ''}</dd>
						{/if}
					</dl>

					<div class="mt-3">
						<div class="h-1.5 overflow-hidden rounded-full bg-muted">
							<div
								class="h-full rounded-full {w.IsExpired ? 'bg-destructive' : pct < 15 ? 'bg-amber-500' : 'bg-emerald-500'}"
								style="width: {w.IsExpired ? 100 : pct}%"
							></div>
						</div>
						<p class="mt-1 text-[11px] text-muted-foreground">
							{w.IsExpired ? 'Cover has ended' : `${w.DaysRemaining} days of cover left`}
						</p>
					</div>

					<div class="mt-4 flex items-center justify-between gap-2 border-t border-border/70 pt-3">
						<a href={`/orders/${w.OrderNumber}`} class="inline-flex items-center gap-1 text-xs font-medium text-primary hover:underline">
							Invoice <ExternalLink class="h-3 w-3" />
						</a>
						{#if canManage}
							<Button size="sm" variant={w.IsExpired ? 'outline' : 'default'} onclick={() => openStart(w)} disabled={w.Status === 'claimed'}>
								<Wrench class="h-3.5 w-3.5" /> {w.Status === 'claimed' ? 'Claim open' : 'Start claim'}
							</Button>
						{/if}
					</div>
				</article>
			{/each}
		</div>
	{:else if tab === 'claims'}
		<section class="rounded-2xl border border-border bg-card shadow-sm">
			<div class="flex flex-wrap items-center gap-2 border-b border-border/70 p-3">
				{#each statusChips as c (c.key)}
					<button
						onclick={() => {
							claimStatus = c.key;
							void loadClaims();
						}}
						class="inline-flex items-center gap-1.5 rounded-full border px-3 py-1 text-xs font-medium transition {claimStatus === c.key
							? 'border-primary bg-primary/10 text-primary'
							: 'border-border text-muted-foreground hover:text-foreground'}"
					>
						{c.label}<span class="num-mono rounded-full bg-muted px-1.5 text-[10px]">{c.n}</span>
					</button>
				{/each}
				<form
					class="ml-auto"
					onsubmit={(e) => {
						e.preventDefault();
						void loadClaims();
					}}
				>
					<Input bind:value={claimQuery} placeholder="Claim no., serial, vendor ref…" class="h-8 w-60 text-xs" />
				</form>
			</div>
			{#if claimsLoading}
				<div class="flex justify-center p-10"><Loader2 class="h-5 w-5 animate-spin text-muted-foreground" /></div>
			{:else if visibleClaims.length === 0}
				<EmptyState title="No claims here" description="Open a claim from the Lookup tab when a customer brings a unit back." />
			{:else}
				<div class="overflow-x-auto">
					<table class="w-full text-sm">
						<thead class="text-left text-xs text-muted-foreground">
							<tr class="border-b border-border/70">
								<th class="px-4 py-2 font-medium">Claim</th>
								<th class="px-4 py-2 font-medium">Product</th>
								<th class="px-4 py-2 font-medium">Issue</th>
								<th class="px-4 py-2 font-medium">Status</th>
								<th class="px-4 py-2 font-medium">Vendor</th>
								<th class="px-4 py-2 font-medium">Updated</th>
								<th></th>
							</tr>
						</thead>
						<tbody>
							{#each visibleClaims as c (c.ID)}
								<tr class="cursor-pointer border-b border-border/50 hover:bg-muted/40" onclick={() => openClaim(c.ID)}>
									<td class="px-4 py-2.5">
										<span class="font-mono text-xs font-semibold">{c.ClaimNumber}</span>
										{#if c.SerialNumber}<span class="block font-mono text-[11px] text-muted-foreground">{c.SerialNumber}</span>{/if}
									</td>
									<td class="px-4 py-2.5">{c.Product?.Name ?? `#${c.ProductID}`}</td>
									<td class="max-w-xs truncate px-4 py-2.5 text-muted-foreground">{c.IssueDescription}</td>
									<td class="px-4 py-2.5">
										<span class="rounded-full px-2 py-0.5 text-[11px] font-semibold {STATUS_TONE[c.Status]}">{CLAIM_STATUS_LABEL[c.Status]}</span>
									</td>
									<td class="px-4 py-2.5 text-xs">{c.VendorSupplier?.Name ?? '—'}</td>
									<td class="px-4 py-2.5 text-xs text-muted-foreground">{fmtDateTime(c.UpdatedAt)}</td>
									<td class="px-4 py-2.5 text-right"><ArrowRight class="ml-auto h-4 w-4 text-muted-foreground" /></td>
								</tr>
							{/each}
						</tbody>
					</table>
				</div>
			{/if}
		</section>
	{:else}
		<section class="rounded-2xl border border-border bg-card shadow-sm">
			<div class="flex flex-wrap items-center gap-2 border-b border-border/70 p-3">
				{#each [{ k: 'active', l: 'Active' }, { k: 'expiring', l: 'Expiring in 30 days' }, { k: 'claimed', l: 'Under claim' }, { k: 'expired', l: 'Expired' }] as s (s.k)}
					<button
						onclick={() => {
							certStatus = s.k;
							certPage = 1;
						}}
						class="rounded-full border px-3 py-1 text-xs font-medium {certStatus === s.k
							? 'border-primary bg-primary/10 text-primary'
							: 'border-border text-muted-foreground hover:text-foreground'}">{s.l}</button
					>
				{/each}
				<span class="ml-auto text-xs text-muted-foreground">{certTotal} certificate{certTotal === 1 ? '' : 's'}</span>
			</div>
			{#if certLoading}
				<div class="flex justify-center p-10"><Loader2 class="h-5 w-5 animate-spin text-muted-foreground" /></div>
			{:else if certs.length === 0}
				<EmptyState title="Nothing to show" description="Warranties are issued automatically when a product with a warranty policy is sold." />
			{:else}
				<div class="overflow-x-auto">
					<table class="w-full text-sm">
						<thead class="text-left text-xs text-muted-foreground">
							<tr class="border-b border-border/70">
								<th class="px-4 py-2 font-medium">Warranty</th>
								<th class="px-4 py-2 font-medium">Product</th>
								<th class="px-4 py-2 font-medium">Serial</th>
								<th class="px-4 py-2 font-medium">Customer</th>
								<th class="px-4 py-2 font-medium">Invoice</th>
								<th class="px-4 py-2 text-right font-medium">Valid until</th>
							</tr>
						</thead>
						<tbody>
							{#each certs as w (w.ID)}
								<tr class="border-b border-border/50 hover:bg-muted/40">
									<td class="px-4 py-2.5 font-mono text-xs">{w.WarrantyNumber}</td>
									<td class="px-4 py-2.5"><ProductLink product={w.Product} id={w.ProductID} /></td>
									<td class="px-4 py-2.5 font-mono text-xs">{w.SerialNumber || '—'}</td>
									<td class="px-4 py-2.5 text-xs">{w.CustomerName || '—'}{w.CustomerPhone ? ` · ${w.CustomerPhone}` : ''}</td>
									<td class="px-4 py-2.5 text-xs"><a class="text-primary hover:underline" href={`/orders/${w.OrderNumber}`}>{w.OrderNumber}</a></td>
									<td class="px-4 py-2.5 text-right text-xs {w.IsExpired ? 'text-destructive' : w.DaysRemaining <= 30 ? 'text-amber-600' : ''}">
										{fmtDate(w.EndDate)}
										<span class="block text-[10px] text-muted-foreground">{w.IsExpired ? 'expired' : `${w.DaysRemaining}d left`}</span>
									</td>
								</tr>
							{/each}
						</tbody>
					</table>
				</div>
				{#if certTotal > 25}
					<div class="flex items-center justify-end gap-2 p-3">
						<Button size="sm" variant="outline" disabled={certPage <= 1} onclick={() => certPage--}>Previous</Button>
						<span class="text-xs text-muted-foreground">Page {certPage} of {Math.ceil(certTotal / 25)}</span>
						<Button size="sm" variant="outline" disabled={certPage >= Math.ceil(certTotal / 25)} onclick={() => certPage++}>Next</Button>
					</div>
				{/if}
			{/if}
		</section>
	{/if}
</div>

<!-- Start claim -->
<FormDrawer bind:open={startOpen} size="md" overline="Warranty" title="Open a claim" subtitle={startFor ? `${startFor.Product?.Name ?? ''} · ${startFor.WarrantyNumber}` : ''} icon={Wrench}>
	<form id="start-claim" class="space-y-4" onsubmit={submitStart}>
		{#if startFor?.IsExpired}
			<div class="rounded-lg border border-destructive/25 bg-destructive/8 p-3 text-sm text-destructive">
				This warranty ended on {fmtDate(startFor.EndDate)}.
				<label class="mt-2 flex items-center gap-2 text-foreground">
					<input type="checkbox" bind:checked={allowExpired} /> Accept anyway as a goodwill claim
				</label>
			</div>
		{/if}
		<div>
			<Label class="field-label" for="issue">What is wrong?</Label>
			<textarea
				id="issue"
				bind:value={issue}
				rows="4"
				required
				placeholder="e.g. Screen flickers, does not charge, customer reports overheating…"
				class="mt-1 w-full rounded-lg border border-input bg-background p-3 text-sm outline-none focus:ring-2 focus:ring-ring"
			></textarea>
		</div>
		<Button type="submit" class="w-full" disabled={starting || !issue.trim() || (startFor?.IsExpired && !allowExpired)}>
			{#if starting}<Loader2 class="h-4 w-4 animate-spin" />{/if} Receive unit & open claim
		</Button>
	</form>
</FormDrawer>

<!-- Claim detail -->
<FormDrawer bind:open={claimOpen} size="lg" overline="Warranty claim" title={claim ? claim.ClaimNumber : 'Claim'} subtitle={claim ? `${claim.Product?.Name ?? ''}${claim.SerialNumber ? ' · ' + claim.SerialNumber : ''}` : ''} icon={Wrench}>
	{#if claim}
		<div class="space-y-5">
			<!-- pipeline -->
			<ol class="flex flex-wrap items-center gap-1 text-[11px]">
				{#each PIPELINE as p, i (p)}
					{@const reached = (claim.Events ?? []).some((e) => e.ToStatus === p) || claim.Status === p}
					{@const Icon = STEP_ICON[p]}
					<li class="flex items-center gap-1">
						<span
							class="inline-flex items-center gap-1 rounded-full px-2 py-0.5 font-medium {claim.Status === p
								? STATUS_TONE[p]
								: reached
									? 'bg-muted text-foreground'
									: 'text-muted-foreground/60'}"
						>
							<Icon class="h-3 w-3" />{CLAIM_STATUS_LABEL[p]}
						</span>
						{#if i < PIPELINE.length - 1}<span class="text-muted-foreground/40">›</span>{/if}
					</li>
				{/each}
			</ol>

			<div class="grid gap-3 rounded-xl border border-border bg-muted/30 p-4 text-sm sm:grid-cols-2">
				<div>
					<p class="text-xs text-muted-foreground">Issue</p>
					<p>{claim.IssueDescription}</p>
				</div>
				<div>
					<p class="text-xs text-muted-foreground">Warranty</p>
					<p>
						{claim.Warranty?.WarrantyNumber} · {formatWarrantyPeriod(claim.Warranty?.DurationDays ?? 0)}
						<span class="block text-xs text-muted-foreground">
							Valid until {fmtDate(claim.Warranty?.EndDate)} · <a class="text-primary hover:underline" href={`/orders/${claim.Warranty?.OrderNumber}`}>invoice</a>
						</span>
					</p>
				</div>
				{#if claim.Diagnosis}
					<div><p class="text-xs text-muted-foreground">Diagnosis</p><p>{claim.Diagnosis}</p></div>
				{/if}
				{#if claim.VendorSupplier}
					<div>
						<p class="text-xs text-muted-foreground">Sent to</p>
						<p>{claim.VendorSupplier.Name}{claim.VendorReference ? ` · ref ${claim.VendorReference}` : ''}</p>
					</div>
				{/if}
				{#if Number(claim.ReplacementCost) > 0}
					<div>
						<p class="text-xs text-muted-foreground">Replacement</p>
						<p>
							{claim.ReplacementSerial || 'Unit'} from stock · cost {formatCurrency(Number(claim.ReplacementCost))}
							<span class="block text-xs text-muted-foreground">
								Booked to {claim.ChargeToVendor ? 'Vendor claims receivable (1310)' : 'Warranty expense (5450)'}
							</span>
						</p>
					</div>
				{/if}
				{#if Number(claim.RepairCost) > 0}
					<div>
						<p class="text-xs text-muted-foreground">Repair cost</p>
						<p>{formatCurrency(Number(claim.RepairCost))}</p>
					</div>
				{/if}
				{#if claim.Resolution}
					<div><p class="text-xs text-muted-foreground">Resolution</p><p>{claim.Resolution}</p></div>
				{/if}
			</div>

			{#if nextSteps.length > 0}
				<form class="space-y-3 rounded-xl border border-border p-4" onsubmit={submitStep}>
					<p class="text-sm font-semibold">Next step</p>
					<div class="flex flex-wrap gap-1.5">
						{#each nextSteps as n (n)}
							{@const Icon = STEP_ICON[n]}
							<button
								type="button"
								onclick={() => (step = n)}
								class="inline-flex items-center gap-1.5 rounded-lg border px-3 py-1.5 text-xs font-medium transition {step === n
									? 'border-primary bg-primary/10 text-primary'
									: 'border-border text-muted-foreground hover:text-foreground'}"
							>
								<Icon class="h-3.5 w-3.5" />{CLAIM_STATUS_LABEL[n]}
							</button>
						{/each}
					</div>

					{#if step === 'diagnosing' || step === 'rejected'}
						<div>
							<Label class="field-label">{step === 'rejected' ? 'Why is it rejected?' : 'Findings'}</Label>
							<textarea bind:value={diagnosis} rows="2" class="mt-1 w-full rounded-lg border border-input bg-background p-2 text-sm"></textarea>
						</div>
					{/if}
					{#if step === 'sent_to_vendor'}
						<div class="grid gap-3 sm:grid-cols-2">
							<div>
								<Label class="field-label">Supplier / service centre</Label>
								<Select
									bind:value={vendorId}
									options={[{ value: '', label: 'Choose…' }, ...suppliers.map((s) => ({ value: String(s.ID), label: s.Name }))]}
								/>
							</div>
							<div>
								<Label class="field-label">Their reference / RMA no.</Label>
								<Input bind:value={vendorRef} placeholder="optional" />
							</div>
						</div>
					{/if}
					{#if step === 'replaced'}
						<div class="grid gap-3 sm:grid-cols-2">
							<div>
								<Label class="field-label">Take replacement from batch</Label>
								<Select
									bind:value={replBatch}
									options={[
										{ value: '', label: 'Automatic (FEFO/FIFO)' },
										...replBatches.map((b) => ({ value: String(b.id), label: `${b.batchNumber} · ${b.quantity} left` }))
									]}
								/>
							</div>
							<div>
								<Label class="field-label">New serial / IMEI</Label>
								<Input bind:value={replSerial} placeholder="scan the replacement unit" class="font-mono" />
							</div>
						</div>
					{/if}
					{#if step === 'repaired'}
						<div>
							<Label class="field-label">Repair cost paid (cash)</Label>
							<Input type="number" min="0" step="0.01" bind:value={repairCost} placeholder="0 if free / covered by vendor" />
						</div>
					{/if}
					{#if step === 'replaced' || step === 'repaired'}
						<label class="flex items-start gap-2 text-sm">
							<input type="checkbox" bind:checked={chargeToVendor} class="mt-1" />
							<span>
								Recover this cost from the supplier/brand
								<span class="block text-xs text-muted-foreground">
									Books it as a receivable from the vendor instead of a shop expense.
								</span>
							</span>
						</label>
						<div>
							<Label class="field-label">Resolution note (printed for the customer)</Label>
							<Input bind:value={resolution} placeholder="e.g. Display replaced, tested OK" />
						</div>
					{/if}
					<div>
						<Label class="field-label">Internal note</Label>
						<Input bind:value={note} placeholder="optional" />
					</div>
					<Button type="submit" class="w-full" disabled={moving || !step}>
						{#if moving}<Loader2 class="h-4 w-4 animate-spin" />{/if}
						Move to {step ? CLAIM_STATUS_LABEL[step] : '…'}
					</Button>
				</form>
			{/if}

			<div>
				<p class="mb-2 text-sm font-semibold">History</p>
				<ol class="relative space-y-3 border-l border-border pl-4">
					{#each claim.Events ?? [] as ev (ev.ID)}
						<li>
							<span class="absolute -left-[5px] mt-1.5 h-2.5 w-2.5 rounded-full bg-primary/70"></span>
							<p class="text-xs font-medium">
								{CLAIM_STATUS_LABEL[ev.ToStatus] ?? ev.ToStatus}
								<span class="font-normal text-muted-foreground">· {fmtDateTime(ev.CreatedAt)}</span>
							</p>
							{#if ev.Note}<p class="text-xs text-muted-foreground">{ev.Note}</p>{/if}
						</li>
					{/each}
				</ol>
			</div>
		</div>
	{/if}
</FormDrawer>
