<script lang="ts">
	import { onMount } from 'svelte';
	import { toast } from 'svelte-sonner';
	import { cashDrawerApi } from '$lib/api/resources';
	import { settings } from '$lib/stores/settings';
	import { formatCurrency } from '$lib/utils';
	import { Button } from '$lib/components/ui/button';
	import { Input } from '$lib/components/ui/input';
	import {
		AlertTriangle,
		ArrowDownToLine,
		ArrowUpRight,
		CheckCircle2,
		Clock,
		History,
		Loader2,
		LockKeyhole,
		MapPin,
		ShieldCheck,
		Unlock,
		Vault,
		Wallet,
		X
	} from 'lucide-svelte';

	type DrawerSession = {
		ID: number;
		LocationID?: number;
		Location?: { Name?: string };
		StartTime?: string;
		EndTime?: string | null;
		StartingCash: number;
		EndingCash?: number;
		SystemCash: number;
		Variance?: number;
		TotalSales: number;
		TotalRefunds: number;
		TotalDrops: number;
		Status: string;
		Notes?: string;
	};

	type Props = {
		open?: boolean;
		onChange?: () => void;
		onClose?: () => void;
	};

	let { open = true, onChange, onClose }: Props = $props();

	let session = $state<DrawerSession | null>(null);
	let recentSessions = $state<DrawerSession[]>([]);
	let loading = $state(true);
	let loadingHistory = $state(false);
	let busy = $state(false);

	// Active tab when drawer is open (or closed)
	let activeTab = $state<'drop' | 'close' | 'history'>('drop');
	let closedTab = $state<'open' | 'history'>('open');

	// Form states (Svelte 5 binds <input type="number"> as string | number | null)
	let startingCash = $state<string | number | null>('5000');
	let dropAmount = $state<string | number | null>('');
	let dropReason = $state<string>('Safe drop');
	let endingCash = $state<string | number | null>('');
	let closeNotes = $state<string>('');

	const money = $derived.by(() => {
		void $settings.currency_code;
		void $settings.locale;
		return (n: number) => formatCurrency(Number.isFinite(n) ? n : 0);
	});

	const moneyParts = $derived.by(() => {
		void $settings.currency_code;
		void $settings.locale;
		return (n: number): { prefix: string; amount: string; full: string } => {
			const full = formatCurrency(Number.isFinite(n) ? n : 0);
			const m = full.match(/^([A-Z]{2,4})\s+(.+)$/);
			if (m) return { prefix: m[1], amount: m[2], full };
			return { prefix: '', amount: full, full };
		};
	});

	const currencyCode = $derived(($settings.currency_code || 'BDT').toUpperCase());

	const parsedDrop = $derived.by(() => {
		const raw = String(dropAmount ?? '').trim();
		if (raw === '') return 0;
		const n = Number(raw);
		return Number.isFinite(n) && n > 0 ? n : 0;
	});

	const parsedEnding = $derived.by(() => {
		const raw = String(endingCash ?? '').trim();
		if (raw === '') return 0;
		const n = Number(raw);
		return Number.isFinite(n) && n >= 0 ? n : 0;
	});

	const parsedStarting = $derived.by(() => {
		const raw = String(startingCash ?? '').trim();
		if (raw === '') return 0;
		const n = Number(raw);
		return Number.isFinite(n) && n >= 0 ? n : 0;
	});

	const expectedCash = $derived(session?.SystemCash ?? 0);
	const expectedParts = $derived(moneyParts(expectedCash));
	const remainingAfterDrop = $derived(Math.max(0, expectedCash - parsedDrop));
	const dropExceedsDrawer = $derived(parsedDrop > expectedCash + 0.005);
	const liveVariance = $derived(Math.round((parsedEnding - expectedCash) * 100) / 100);
	const hasEndingInput = $derived.by(() => {
		const raw = String(endingCash ?? '').trim();
		return raw !== '' && Number.isFinite(Number(raw)) && Number(raw) >= 0;
	});

	const dropQuickAmounts = $derived.by(() => {
		const candidates = [5000, 10000, 25000, 50000];
		const out: Array<{ label: string; amount: number }> = [];
		for (const amt of candidates) {
			if (expectedCash >= amt) {
				out.push({ label: amt.toLocaleString(), amount: amt });
			}
		}
		if (expectedCash > 5000) {
			const leave5k = Math.floor((expectedCash - 5000) / 100) * 100;
			if (leave5k > 0 && !out.some((o) => o.amount === leave5k)) {
				out.push({ label: `Leave 5,000`, amount: leave5k });
			}
		}
		return out.slice(0, 4);
	});

	const reasonPresets = ['Safe drop', 'Bank deposit', 'Mid-shift skim', 'Owner pickup'];
	const floatPresets = [0, 2000, 5000, 10000];

	function formatTime(iso?: string | null): string {
		if (!iso) return '—';
		const d = new Date(iso);
		if (Number.isNaN(d.getTime())) return '—';
		return d.toLocaleTimeString($settings.locale || undefined, {
			hour: 'numeric',
			minute: '2-digit'
		});
	}

	function formatDateTime(iso?: string | null): string {
		if (!iso) return '—';
		const d = new Date(iso);
		if (Number.isNaN(d.getTime())) return '—';
		return d.toLocaleString($settings.locale || undefined, {
			day: 'numeric',
			month: 'short',
			hour: 'numeric',
			minute: '2-digit'
		});
	}

	async function load() {
		loading = true;
		try {
			const data = await cashDrawerApi.current();
			session = (data.session as DrawerSession | null) ?? null;
			if (session) {
				endingCash = (session.SystemCash ?? 0).toFixed(2);
			}
		} catch {
			session = null;
		} finally {
			loading = false;
		}
	}

	async function loadHistory() {
		loadingHistory = true;
		try {
			const data = await cashDrawerApi.sessions();
			const rows = (data.sessions ?? []) as DrawerSession[];
			recentSessions = rows.slice(0, 10);
		} catch {
			recentSessions = [];
		} finally {
			loadingHistory = false;
		}
	}

	$effect(() => {
		if (open) {
			void load();
			dropAmount = '';
			closeNotes = '';
		}
	});

	$effect(() => {
		if (open && ((session && activeTab === 'history') || (!session && closedTab === 'history'))) {
			void loadHistory();
		}
	});

	async function openDrawer(e?: SubmitEvent) {
		e?.preventDefault();
		busy = true;
		try {
			session = (await cashDrawerApi.open(parsedStarting)) as DrawerSession;
			endingCash = (session.SystemCash ?? parsedStarting).toFixed(2);
			activeTab = 'drop';
			toast.success('Cash drawer opened', {
				description: `Opening float ${money(parsedStarting)}`
			});
			onChange?.();
		} catch (error: any) {
			toast.error('Could not open drawer', {
				description: error?.response?.data?.error || error?.message
			});
		} finally {
			busy = false;
		}
	}

	async function dropCash(e?: SubmitEvent) {
		e?.preventDefault();
		if (parsedDrop <= 0) {
			toast.error('Enter a valid drop amount');
			return;
		}
		if (dropExceedsDrawer) {
			toast.error('Drop exceeds expected drawer balance', {
				description: `Expected balance is ${money(expectedCash)}`
			});
			return;
		}
		busy = true;
		try {
			const updated = (await cashDrawerApi.drop(
				parsedDrop,
				dropReason.trim() || 'Safe drop'
			)) as DrawerSession;
			session = { ...session, ...updated };
			endingCash = (session.SystemCash ?? 0).toFixed(2);
			const dropped = parsedDrop;
			dropAmount = '';
			toast.success('Safe drop recorded', {
				description: `${money(dropped)} moved to Safe Cash (1010)`
			});
			onChange?.();
		} catch (error: any) {
			toast.error('Drop failed', {
				description: error?.response?.data?.error || error?.message
			});
		} finally {
			busy = false;
		}
	}

	async function closeDrawer(e?: SubmitEvent) {
		e?.preventDefault();
		if (!hasEndingInput) {
			toast.error('Enter the counted cash amount');
			return;
		}
		busy = true;
		try {
			const closed = (await cashDrawerApi.close(parsedEnding, closeNotes.trim())) as DrawerSession;
			const v = closed.Variance ?? 0;
			toast.success('Cash drawer shift closed', {
				description:
					Math.abs(v) < 0.005
						? 'Drawer balanced with zero variance.'
						: `Recorded ${v < 0 ? 'shortage' : 'overage'} of ${money(Math.abs(v))}`
			});
			session = null;
			closedTab = 'open';
			closeNotes = '';
			onChange?.();
			onClose?.();
		} catch (error: any) {
			toast.error('Could not close drawer', {
				description: error?.response?.data?.error || error?.message
			});
		} finally {
			busy = false;
		}
	}

	onMount(load);
</script>

<div class="drawer-shell">
	<!-- Premium Header -->
	<header class="drawer-header">
		<div class="flex min-w-0 items-center gap-3">
			<div class="drawer-icon-badge {session ? 'is-open' : 'is-closed'}" aria-hidden="true">
				{#if session}
					<Wallet class="h-4.5 w-4.5" />
				{:else}
					<LockKeyhole class="h-4.5 w-4.5" />
				{/if}
			</div>
			<div class="min-w-0">
				<div class="flex flex-wrap items-center gap-2">
					<h1 id="pos-drawer-dialog-title" class="text-[15px] font-semibold tracking-tight text-foreground">
						Cash Drawer Session
					</h1>
					{#if !loading}
						{#if session}
							<span class="status-pill is-live">
								<span class="status-dot" aria-hidden="true"></span>
								Shift Open
							</span>
						{:else}
							<span class="status-pill is-idle">Closed</span>
						{/if}
					{/if}
				</div>
				{#if session}
					<p class="mt-0.5 flex flex-wrap items-center gap-x-2.5 gap-y-0.5 text-xs text-muted-foreground">
						{#if session.Location?.Name}
							<span class="inline-flex items-center gap-1">
								<MapPin class="h-3 w-3 opacity-70" />
								{session.Location.Name}
							</span>
						{/if}
						<span class="inline-flex items-center gap-1">
							<Clock class="h-3 w-3 opacity-70" />
							Opened {formatTime(session.StartTime)}
						</span>
						<span class="font-mono text-[11px] opacity-75">Shift #{session.ID}</span>
					</p>
				{:else}
					<p class="mt-0.5 text-xs text-muted-foreground">
						Open a register shift to track cash sales, safe drops, and closing variance.
					</p>
				{/if}
			</div>
		</div>

		<div class="flex shrink-0 items-center gap-2">
			<kbd class="hidden rounded-md border border-border/80 bg-muted/70 px-1.5 py-0.5 font-mono text-[10px] font-semibold text-muted-foreground sm:inline-block">
				Alt+D
			</kbd>
			{#if onClose}
				<button
					type="button"
					onclick={onClose}
					aria-label="Close cash drawer dialog"
					class="inline-flex h-8 w-8 items-center justify-center rounded-lg text-muted-foreground transition-colors hover:bg-muted hover:text-foreground focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-primary"
				>
					<X class="h-4 w-4" />
				</button>
			{/if}
		</div>
	</header>

	{#if loading}
		<div class="flex items-center justify-center gap-2.5 px-6 py-14 text-sm text-muted-foreground">
			<Loader2 class="h-4 w-4 animate-spin text-primary" />
			Loading drawer session…
		</div>
	{:else if session}
		<!-- Hero Expected Cash Summary -->
		<div class="px-5 pt-5 pb-4">
			<div class="hero-balance-card">
				<div class="flex flex-wrap items-end justify-between gap-3">
					<div>
						<p class="text-[11px] font-semibold tracking-wider text-muted-foreground uppercase">
							Expected in Drawer
						</p>
						<p class="hero-val mt-1" title={expectedParts.full}>
							{#if expectedParts.prefix}<span class="hero-cur">{expectedParts.prefix}</span>{/if}<span>{expectedParts.amount}</span>
						</p>
					</div>
					<p class="text-[11px] text-muted-foreground">
						Float + Sales − Refunds − Drops
					</p>
				</div>

				<div class="mt-4 grid grid-cols-2 gap-2.5 sm:grid-cols-4">
					<div class="metric-tile">
						<span class="metric-label">Opening Float</span>
						<span class="metric-val" title={money(session.StartingCash ?? 0)}>{money(session.StartingCash ?? 0)}</span>
					</div>
					<div class="metric-tile">
						<span class="metric-label">Cash Sales</span>
						<span class="metric-val is-good" title={`+${money(session.TotalSales ?? 0)}`}>
							+{money(session.TotalSales ?? 0)}
						</span>
					</div>
					<div class="metric-tile">
						<span class="metric-label">Cash Refunds</span>
						<span class="metric-val {(session.TotalRefunds ?? 0) > 0 ? 'is-warn' : 'is-muted'}" title={`−${money(session.TotalRefunds ?? 0)}`}>
							−{money(session.TotalRefunds ?? 0)}
						</span>
					</div>
					<div class="metric-tile">
						<span class="metric-label">Safe Drops</span>
						<span class="metric-val {(session.TotalDrops ?? 0) > 0 ? 'is-accent' : 'is-muted'}" title={`−${money(session.TotalDrops ?? 0)}`}>
							−{money(session.TotalDrops ?? 0)}
						</span>
					</div>
				</div>
			</div>

			<!-- Segmented Workflow Switcher -->
			<div class="seg-track mt-4" role="tablist" aria-label="Cash drawer actions">
				<button
					type="button"
					role="tab"
					aria-selected={activeTab === 'drop'}
					class="seg-btn"
					class:is-active={activeTab === 'drop'}
					onclick={() => (activeTab = 'drop')}
				>
					<ArrowDownToLine class="h-3.5 w-3.5" />
					Safe Drop
				</button>
				<button
					type="button"
					role="tab"
					aria-selected={activeTab === 'close'}
					class="seg-btn"
					class:is-active={activeTab === 'close'}
					onclick={() => {
						activeTab = 'close';
						if (String(endingCash ?? '').trim() === '') endingCash = expectedCash.toFixed(2);
					}}
				>
					<LockKeyhole class="h-3.5 w-3.5" />
					Close Shift
				</button>
				<button
					type="button"
					role="tab"
					aria-selected={activeTab === 'history'}
					class="seg-btn"
					class:is-active={activeTab === 'history'}
					onclick={() => (activeTab = 'history')}
				>
					<History class="h-3.5 w-3.5" />
					Shift History
				</button>
			</div>

			<!-- Tab 1: Safe Drop -->
			{#if activeTab === 'drop'}
				<form onsubmit={dropCash} class="mt-4 space-y-4">
					<div class="info-strip">
						<Vault class="mt-0.5 h-4 w-4 shrink-0 text-indigo-600 dark:text-indigo-400" />
						<p class="text-xs leading-relaxed text-muted-foreground">
							Move excess cash from the front till into the safe without closing your shift. Posts
							<span class="font-medium text-foreground">Dr 1010 Safe Cash / Cr 1000 Cash</span> automatically.
						</p>
					</div>

					<div class="grid gap-3.5 sm:grid-cols-2">
						<div class="space-y-1.5">
							<label for="drawer-drop-amount" class="field-lbl">
								Drop Amount ({currencyCode})
							</label>
							<Input
								id="drawer-drop-amount"
								type="number"
								min="0.01"
								step="0.01"
								bind:value={dropAmount}
								placeholder="0.00"
								class="h-10 num-mono text-sm font-medium"
							/>
						</div>

						<div class="space-y-1.5">
							<label for="drawer-drop-reason" class="field-lbl">Reason / Destination</label>
							<Input
								id="drawer-drop-reason"
								type="text"
								bind:value={dropReason}
								placeholder="e.g., Safe drop"
								class="h-10 text-sm"
							/>
						</div>
					</div>

					{#if dropQuickAmounts.length > 0}
						<div class="flex flex-wrap items-center gap-1.5">
							<span class="mr-1 text-[11px] font-medium text-muted-foreground">Quick:</span>
							{#each dropQuickAmounts as preset (preset.amount)}
								<button
									type="button"
									class="chip-btn"
									onclick={() => (dropAmount = String(preset.amount))}
								>
									{preset.label}
								</button>
							{/each}
							<span class="mx-1 text-border">|</span>
							{#each reasonPresets as r (r)}
								<button
									type="button"
									class="chip-btn {dropReason === r ? 'is-selected' : ''}"
									onclick={() => (dropReason = r)}
								>
									{r}
								</button>
							{/each}
						</div>
					{/if}

					{#if parsedDrop > 0}
						<div
							class="reconcile-banner {dropExceedsDrawer ? 'is-danger' : 'is-neutral'}"
						>
							{#if dropExceedsDrawer}
								<AlertTriangle class="h-4 w-4 shrink-0" />
								<span class="text-xs">
									Drop exceeds expected drawer cash ({money(expectedCash)}).
								</span>
							{:else}
								<ShieldCheck class="h-4 w-4 shrink-0 text-indigo-600 dark:text-indigo-400" />
								<span class="text-xs text-muted-foreground">
									Remaining in drawer after drop:
									<strong class="num-mono ml-1 text-foreground">{money(remainingAfterDrop)}</strong>
								</span>
							{/if}
						</div>
					{/if}

					<div class="flex items-center justify-end gap-2 border-t border-border/60 pt-3.5">
						{#if onClose}
							<Button type="button" variant="outline" size="sm" class="h-9 px-4" onclick={onClose}>
								Cancel
							</Button>
						{/if}
						<Button
							type="submit"
							size="sm"
							class="btn-soothe h-9 gap-1.5 px-4 font-semibold"
							disabled={busy || parsedDrop <= 0 || dropExceedsDrawer}
						>
							{#if busy}
								<Loader2 class="h-3.5 w-3.5 animate-spin" />
							{:else}
								<ArrowDownToLine class="h-3.5 w-3.5" />
							{/if}
							Record Safe Drop
						</Button>
					</div>
				</form>

			<!-- Tab 2: Close Shift -->
			{:else if activeTab === 'close'}
				<form onsubmit={closeDrawer} class="mt-4 space-y-4">
					<div class="grid gap-3.5 sm:grid-cols-2">
						<div class="space-y-1.5">
							<div class="flex items-center justify-between">
								<label for="drawer-ending-cash" class="field-lbl">
									Counted Cash ({currencyCode})
								</label>
								<button
									type="button"
									class="text-[11px] font-medium text-primary hover:underline"
									onclick={() => (endingCash = expectedCash.toFixed(2))}
								>
									Exact match
								</button>
							</div>
							<Input
								id="drawer-ending-cash"
								type="number"
								min="0"
								step="0.01"
								bind:value={endingCash}
								placeholder="0.00"
								class="h-10 num-mono text-sm font-medium"
							/>
						</div>

						<div class="space-y-1.5">
							<label for="drawer-close-notes" class="field-lbl">Closing Notes (optional)</label>
							<Input
								id="drawer-close-notes"
								type="text"
								bind:value={closeNotes}
								placeholder="Shift handover or variance note…"
								class="h-10 text-sm"
							/>
						</div>
					</div>

					<!-- Live Variance Indicator -->
					{#if hasEndingInput}
						{@const isBalanced = Math.abs(liveVariance) < 0.005}
						{@const isShort = liveVariance <= -0.005}
						<div
							class="reconcile-banner {isBalanced
								? 'is-good'
								: isShort
									? 'is-danger'
									: 'is-warn'}"
						>
							{#if isBalanced}
								<CheckCircle2 class="h-4 w-4 shrink-0" />
								<div class="flex flex-1 items-center justify-between gap-2 text-xs">
									<span class="font-medium">Drawer Balanced — No Variance</span>
									<span class="num-mono font-semibold">{money(0)}</span>
								</div>
							{:else if isShort}
								<AlertTriangle class="h-4 w-4 shrink-0" />
								<div class="flex flex-1 items-center justify-between gap-2 text-xs">
									<div>
										<span class="font-semibold">Cash Shortage</span>
										<span class="ml-1.5 opacity-80">Posts Dr 5200 Cash Over/Short</span>
									</div>
									<span class="num-mono font-semibold">−{money(Math.abs(liveVariance))}</span>
								</div>
							{:else}
								<AlertTriangle class="h-4 w-4 shrink-0" />
								<div class="flex flex-1 items-center justify-between gap-2 text-xs">
									<div>
										<span class="font-semibold">Cash Overage</span>
										<span class="ml-1.5 opacity-80">Posts Cr 5200 Cash Over/Short</span>
									</div>
									<span class="num-mono font-semibold">+{money(liveVariance)}</span>
								</div>
							{/if}
						</div>
					{/if}

					<div class="flex items-center justify-end gap-2 border-t border-border/60 pt-3.5">
						{#if onClose}
							<Button type="button" variant="outline" size="sm" class="h-9 px-4" onclick={onClose}>
								Cancel
							</Button>
						{/if}
						<Button
							type="submit"
							size="sm"
							class="h-9 gap-1.5 px-4 font-semibold"
							disabled={busy || !hasEndingInput}
						>
							{#if busy}
								<Loader2 class="h-3.5 w-3.5 animate-spin" />
							{:else}
								<LockKeyhole class="h-3.5 w-3.5" />
							{/if}
							Close Shift & Reconcile
						</Button>
					</div>
				</form>

			<!-- Tab 3: Recent Shift History -->
			{:else}
				<div class="mt-4 space-y-3">
					{#if loadingHistory}
						<div class="flex items-center justify-center gap-2 py-8 text-xs text-muted-foreground">
							<Loader2 class="h-4 w-4 animate-spin" /> Loading recent shifts…
						</div>
					{:else if recentSessions.length === 0}
						<p class="py-8 text-center text-xs text-muted-foreground">No shift history yet.</p>
					{:else}
						<div class="max-h-56 divide-y divide-border/60 overflow-y-auto rounded-xl border border-border/70 bg-background/50">
							{#each recentSessions as s (s.ID)}
								{@const v = s.Variance ?? 0}
								{@const isOpenRow = s.Status === 'OPEN'}
								<div class="flex items-center justify-between gap-3 px-3.5 py-2.5 text-xs">
									<div class="min-w-0">
										<div class="flex items-center gap-2">
											<span class="font-medium text-foreground">Shift #{s.ID}</span>
											{#if isOpenRow}
												<span class="rounded-full bg-emerald-500/12 px-2 py-0.5 text-[10px] font-semibold text-emerald-700 dark:text-emerald-300">
													Open
												</span>
											{:else if Math.abs(v) < 0.005}
												<span class="rounded-full bg-emerald-500/12 px-2 py-0.5 text-[10px] font-semibold text-emerald-700 dark:text-emerald-300">
													Balanced
												</span>
											{:else if v < 0}
												<span class="rounded-full bg-rose-500/12 px-2 py-0.5 text-[10px] font-semibold text-rose-700 dark:text-rose-300">
													Short −{money(Math.abs(v))}
												</span>
											{:else}
												<span class="rounded-full bg-amber-500/12 px-2 py-0.5 text-[10px] font-semibold text-amber-700 dark:text-amber-300">
													Over +{money(v)}
												</span>
											{/if}
										</div>
										<p class="mt-0.5 text-[11px] text-muted-foreground">
											{formatDateTime(s.StartTime)}
											{#if s.EndTime} → {formatTime(s.EndTime)}{/if}
										</p>
									</div>
									<div class="text-right">
										<p class="num-mono font-semibold text-foreground">
											{money(isOpenRow ? s.SystemCash : (s.EndingCash ?? s.SystemCash))}
										</p>
										<p class="num-mono text-[11px] text-muted-foreground">
											Sales {money(s.TotalSales ?? 0)}
										</p>
									</div>
								</div>
							{/each}
						</div>
					{/if}
					<div class="flex items-center justify-between border-t border-border/60 pt-3">
						<a
							href="/reports?view=financial"
							class="inline-flex items-center gap-1 text-xs font-medium text-primary hover:underline"
							onclick={onClose}
						>
							Full reconciliation report
							<ArrowUpRight class="h-3.5 w-3.5" />
						</a>
						{#if onClose}
							<Button type="button" variant="outline" size="sm" class="h-8 px-3.5" onclick={onClose}>
								Done
							</Button>
						{/if}
					</div>
				</div>
			{/if}
		</div>
	{:else}
		<!-- State B: Drawer Closed -->
		<div class="px-5 pt-4 pb-5">
			<div class="seg-track" role="tablist" aria-label="Closed drawer options">
				<button
					type="button"
					role="tab"
					aria-selected={closedTab === 'open'}
					class="seg-btn"
					class:is-active={closedTab === 'open'}
					onclick={() => (closedTab = 'open')}
				>
					<Unlock class="h-3.5 w-3.5" />
					Open New Shift
				</button>
				<button
					type="button"
					role="tab"
					aria-selected={closedTab === 'history'}
					class="seg-btn"
					class:is-active={closedTab === 'history'}
					onclick={() => (closedTab = 'history')}
				>
					<History class="h-3.5 w-3.5" />
					Shift History
				</button>
			</div>

			{#if closedTab === 'open'}
				<form onsubmit={openDrawer} class="mt-4 space-y-4">
					<div class="info-strip">
						<Unlock class="mt-0.5 h-4 w-4 shrink-0 text-primary" />
						<p class="text-xs leading-relaxed text-muted-foreground">
							Count the starting change float placed in your till before ringing up cash sales. You can
							record mid-shift safe drops anytime and reconcile at closing.
						</p>
					</div>

					<div class="space-y-1.5">
						<label for="drawer-starting-float" class="field-lbl">
							Opening Cash Float ({currencyCode})
						</label>
						<Input
							id="drawer-starting-float"
							type="number"
							min="0"
							step="0.01"
							bind:value={startingCash}
							placeholder="0.00"
							class="h-11 num-mono text-base font-semibold"
						/>
						<div class="flex flex-wrap items-center gap-1.5 pt-1">
							<span class="mr-1 text-[11px] font-medium text-muted-foreground">Presets:</span>
							{#each floatPresets as amt (amt)}
								<button
									type="button"
									class="chip-btn {parsedStarting === amt ? 'is-selected' : ''}"
									onclick={() => (startingCash = String(amt))}
								>
									{amt === 0 ? 'Zero float' : money(amt)}
								</button>
							{/each}
						</div>
					</div>

					<div class="flex items-center justify-end gap-2 border-t border-border/60 pt-3.5">
						{#if onClose}
							<Button type="button" variant="outline" size="sm" class="h-9 px-4" onclick={onClose}>
								Cancel
							</Button>
						{/if}
						<Button
							type="submit"
							size="sm"
							class="btn-soothe h-9 gap-1.5 px-5 font-semibold"
							disabled={busy}
						>
							{#if busy}
								<Loader2 class="h-3.5 w-3.5 animate-spin" />
							{:else}
								<Unlock class="h-3.5 w-3.5" />
							{/if}
							Open Cash Drawer
						</Button>
					</div>
				</form>
			{:else}
				<div class="mt-4 space-y-3">
					{#if loadingHistory}
						<div class="flex items-center justify-center gap-2 py-8 text-xs text-muted-foreground">
							<Loader2 class="h-4 w-4 animate-spin" /> Loading recent shifts…
						</div>
					{:else if recentSessions.length === 0}
						<p class="py-8 text-center text-xs text-muted-foreground">No shift history yet.</p>
					{:else}
						<div class="max-h-60 divide-y divide-border/60 overflow-y-auto rounded-xl border border-border/70 bg-background/50">
							{#each recentSessions as s (s.ID)}
								{@const v = s.Variance ?? 0}
								<div class="flex items-center justify-between gap-3 px-3.5 py-2.5 text-xs">
									<div class="min-w-0">
										<div class="flex items-center gap-2">
											<span class="font-medium text-foreground">Shift #{s.ID}</span>
											{#if Math.abs(v) < 0.005}
												<span class="rounded-full bg-emerald-500/12 px-2 py-0.5 text-[10px] font-semibold text-emerald-700 dark:text-emerald-300">
													Balanced
												</span>
											{:else if v < 0}
												<span class="rounded-full bg-rose-500/12 px-2 py-0.5 text-[10px] font-semibold text-rose-700 dark:text-rose-300">
													Short −{money(Math.abs(v))}
												</span>
											{:else}
												<span class="rounded-full bg-amber-500/12 px-2 py-0.5 text-[10px] font-semibold text-amber-700 dark:text-amber-300">
													Over +{money(v)}
												</span>
											{/if}
										</div>
										<p class="mt-0.5 text-[11px] text-muted-foreground">
											{formatDateTime(s.StartTime)}
											{#if s.EndTime} → {formatTime(s.EndTime)}{/if}
										</p>
									</div>
									<div class="text-right">
										<p class="num-mono font-semibold text-foreground">
											{money(s.EndingCash ?? s.SystemCash ?? 0)}
										</p>
										<p class="num-mono text-[11px] text-muted-foreground">
											Sales {money(s.TotalSales ?? 0)}
										</p>
									</div>
								</div>
							{/each}
						</div>
					{/if}
					<div class="flex items-center justify-between border-t border-border/60 pt-3">
						<a
							href="/reports?view=financial"
							class="inline-flex items-center gap-1 text-xs font-medium text-primary hover:underline"
							onclick={onClose}
						>
							Full reconciliation report
							<ArrowUpRight class="h-3.5 w-3.5" />
						</a>
						{#if onClose}
							<Button type="button" variant="outline" size="sm" class="h-8 px-3.5" onclick={onClose}>
								Done
							</Button>
						{/if}
					</div>
				</div>
			{/if}
		</div>
	{/if}
</div>

<style>
	.drawer-shell {
		background: linear-gradient(
			180deg,
			hsl(var(--card) / 0.96) 0%,
			hsl(var(--card) / 0.92) 100%
		);
	}

	.drawer-header {
		display: flex;
		align-items: flex-start;
		justify-content: space-between;
		gap: 0.75rem;
		padding: 1rem 1.25rem;
		border-bottom: 1px solid hsl(var(--border) / 0.75);
		background: linear-gradient(
			135deg,
			hsl(var(--primary) / 0.05) 0%,
			hsl(190 70% 50% / 0.035) 55%,
			transparent 100%
		);
	}

	.drawer-icon-badge {
		display: inline-flex;
		align-items: center;
		justify-content: center;
		width: 2.25rem;
		height: 2.25rem;
		flex-shrink: 0;
		border-radius: 0.75rem;
		border: 1px solid hsl(var(--border) / 0.65);
	}
	.drawer-icon-badge.is-open {
		background: linear-gradient(135deg, hsl(158 64% 42% / 0.14), hsl(188 70% 45% / 0.1));
		color: hsl(158 64% 34%);
		border-color: hsl(158 64% 42% / 0.25);
	}
	.drawer-icon-badge.is-closed {
		background: hsl(var(--muted) / 0.8);
		color: hsl(var(--muted-foreground));
	}

	.status-pill {
		display: inline-flex;
		align-items: center;
		gap: 0.35rem;
		border-radius: 9999px;
		padding: 0.125rem 0.55rem;
		font-size: 0.6875rem;
		font-weight: 600;
		line-height: 1.3;
	}
	.status-pill.is-live {
		background: hsl(158 64% 42% / 0.12);
		color: hsl(158 64% 30%);
		border: 1px solid hsl(158 64% 42% / 0.24);
	}
	.status-pill.is-idle {
		background: hsl(var(--muted));
		color: hsl(var(--muted-foreground));
	}
	.status-dot {
		width: 0.4rem;
		height: 0.4rem;
		border-radius: 9999px;
		background: hsl(158 64% 42%);
		box-shadow: 0 0 0 3px hsl(158 64% 42% / 0.2);
	}

	.hero-balance-card {
		border-radius: 0.9rem;
		border: 1px solid hsl(var(--border) / 0.75);
		padding: 1rem 1.125rem;
		background: linear-gradient(
			135deg,
			hsl(232 76% 60% / 0.065) 0%,
			hsl(188 74% 48% / 0.05) 60%,
			hsl(var(--card) / 0.7) 100%
		);
	}

	.hero-val {
		display: flex;
		align-items: baseline;
		gap: 0.35rem;
		font-family: var(--font-sans);
		font-variant-numeric: tabular-nums;
		font-size: 1.875rem;
		font-weight: 700;
		line-height: 1.15;
		letter-spacing: -0.03em;
		color: hsl(var(--foreground));
	}
	.hero-cur {
		font-size: 1.05rem;
		font-weight: 600;
		letter-spacing: 0.01em;
		color: hsl(var(--muted-foreground));
	}

	.metric-tile {
		min-width: 0;
		display: flex;
		flex-direction: column;
		gap: 0.2rem;
		border-radius: 0.65rem;
		border: 1px solid hsl(var(--border) / 0.65);
		background: hsl(var(--background) / 0.78);
		padding: 0.55rem 0.7rem;
	}
	.metric-label {
		font-size: 0.6875rem;
		color: hsl(var(--muted-foreground));
		white-space: nowrap;
	}
	.metric-val {
		font-family: var(--font-sans);
		font-variant-numeric: tabular-nums;
		font-size: 0.8rem;
		font-weight: 650;
		letter-spacing: -0.02em;
		color: hsl(var(--foreground));
		white-space: nowrap;
		overflow: hidden;
		text-overflow: ellipsis;
	}
	.metric-val.is-good {
		color: hsl(158 64% 32%);
	}
	.metric-val.is-warn {
		color: hsl(32 82% 38%);
	}
	.metric-val.is-accent {
		color: hsl(232 65% 48%);
	}
	.metric-val.is-muted {
		color: hsl(var(--muted-foreground));
	}
	:global(.dark) .metric-val.is-good {
		color: hsl(158 70% 62%);
	}
	:global(.dark) .metric-val.is-warn {
		color: hsl(38 92% 65%);
	}
	:global(.dark) .metric-val.is-accent {
		color: hsl(232 80% 72%);
	}

	.seg-track {
		display: grid;
		grid-auto-flow: column;
		grid-auto-columns: 1fr;
		gap: 0.25rem;
		border-radius: 0.75rem;
		background: hsl(var(--muted) / 0.7);
		padding: 0.25rem;
		border: 1px solid hsl(var(--border) / 0.6);
	}
	.seg-btn {
		display: inline-flex;
		align-items: center;
		justify-content: center;
		gap: 0.4rem;
		height: 2.15rem;
		border-radius: 0.55rem;
		font-size: 0.78rem;
		font-weight: 500;
		color: hsl(var(--muted-foreground));
		transition: background-color 150ms ease, color 150ms ease, box-shadow 150ms ease;
	}
	.seg-btn:hover:not(.is-active) {
		color: hsl(var(--foreground));
	}
	.seg-btn.is-active {
		background: hsl(var(--card));
		color: hsl(var(--foreground));
		font-weight: 600;
		box-shadow: 0 1px 3px hsl(222 47% 11% / 0.08), 0 0 0 1px hsl(var(--border) / 0.5);
	}

	.info-strip {
		display: flex;
		align-items: flex-start;
		gap: 0.6rem;
		border-radius: 0.7rem;
		border: 1px solid hsl(var(--border) / 0.65);
		background: hsl(var(--muted) / 0.4);
		padding: 0.65rem 0.8rem;
	}

	.field-lbl {
		display: block;
		font-size: 0.75rem;
		font-weight: 500;
		color: hsl(var(--foreground));
	}

	.chip-btn {
		border-radius: 9999px;
		border: 1px solid hsl(var(--border) / 0.8);
		background: hsl(var(--background) / 0.8);
		padding: 0.2rem 0.6rem;
		font-size: 0.7rem;
		font-weight: 500;
		color: hsl(var(--muted-foreground));
		transition: border-color 140ms ease, background-color 140ms ease, color 140ms ease;
	}
	.chip-btn:hover {
		border-color: hsl(var(--primary) / 0.45);
		color: hsl(var(--foreground));
	}
	.chip-btn.is-selected {
		border-color: hsl(var(--primary) / 0.55);
		background: hsl(var(--primary) / 0.1);
		color: hsl(var(--primary));
		font-weight: 600;
	}

	.reconcile-banner {
		display: flex;
		align-items: center;
		gap: 0.55rem;
		border-radius: 0.7rem;
		padding: 0.65rem 0.85rem;
		border: 1px solid transparent;
	}
	.reconcile-banner.is-neutral {
		background: hsl(232 76% 60% / 0.06);
		border-color: hsl(232 76% 60% / 0.2);
	}
	.reconcile-banner.is-good {
		background: hsl(158 64% 42% / 0.1);
		border-color: hsl(158 64% 42% / 0.28);
		color: hsl(158 64% 28%);
	}
	.reconcile-banner.is-warn {
		background: hsl(38 92% 50% / 0.12);
		border-color: hsl(38 92% 50% / 0.32);
		color: hsl(32 82% 30%);
	}
	.reconcile-banner.is-danger {
		background: hsl(350 80% 55% / 0.1);
		border-color: hsl(350 80% 55% / 0.3);
		color: hsl(350 72% 38%);
	}

	:global(.dark) .status-pill.is-live,
	:global(.dark) .drawer-icon-badge.is-open,
	:global(.dark) .reconcile-banner.is-good {
		color: hsl(158 70% 68%);
	}
	:global(.dark) .reconcile-banner.is-warn {
		color: hsl(38 92% 70%);
	}
	:global(.dark) .reconcile-banner.is-danger {
		color: hsl(350 85% 74%);
	}
</style>
