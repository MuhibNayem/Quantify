<script lang="ts">
	import { network } from '$lib/stores/network';
	import {
		AlertTriangle,
		CheckCircle2,
		CloudOff,
		Download,
		RefreshCw,
		Trash2,
		WifiOff,
		X
	} from 'lucide-svelte';
	import {
		conflictCount,
		conflictItems,
		discardConflict,
		exportConflictsJson,
		isSyncing,
		offlineDrawerOpen,
		offlineDrawerTab,
		openOfflineDrawer,
		pendingCount,
		pendingItems,
		retryAllConflicts,
		retryConflict,
		syncQueue,
		type ConflictEntry,
		type QueuedMutation
	} from '$lib/offline-queue';
	import { catalogCacheMeta } from '$lib/offline-catalog';
	import api from '$lib/api';
	import { formatCurrency } from '$lib/utils';
	import { toast } from 'svelte-sonner';

	let online = $state(true);
	let pending = $state(0);
	let conflicts = $state(0);
	let syncing = $state(false);
	let pendingList = $state<QueuedMutation[]>([]);
	let conflictList = $state<ConflictEntry[]>([]);
	let terminalId = $state('POS-LOCAL');
	let cachedProducts = $state(0);
	let lastSyncedAt = $state<number | null>(null);

	let drawerOpen = $state(false);
	let activeTab = $state<'conflicts' | 'pending' | 'cache'>('conflicts');
	let busyId = $state<string | null>(null);

	$effect(() => {
		const unsubs = [
			network.isOnline.subscribe((v) => (online = v)),
			pendingCount.subscribe((v) => (pending = v)),
			conflictCount.subscribe((v) => (conflicts = v)),
			isSyncing.subscribe((v) => (syncing = v)),
			pendingItems.subscribe((v) => (pendingList = v)),
			conflictItems.subscribe((v) => (conflictList = v)),
			offlineDrawerOpen.subscribe((v) => (drawerOpen = v)),
			offlineDrawerTab.subscribe((v) => (activeTab = v)),
			catalogCacheMeta.subscribe((m) => {
				terminalId = m.terminalId;
				cachedProducts = m.productCount;
				lastSyncedAt = m.lastSyncedAt;
			})
		];
		return () => {
			for (const u of unsubs) u();
		};
	});

	function closeDrawer() {
		offlineDrawerOpen.set(false);
	}

	function openDrawer(tab: 'conflicts' | 'pending' | 'cache') {
		openOfflineDrawer(tab);
	}

	async function handleSyncNow() {
		if (!online || syncing) return;
		const res = await syncQueue(api);
		if (res.synced > 0) {
			toast.success(
				`Synced ${res.synced} offline sale${res.synced === 1 ? '' : 's'}${
					res.reconciled > 0 ? ` (${res.reconciled} flagged for Allow & Flag stock review)` : ''
				}`
			);
			window.dispatchEvent(new CustomEvent('offline-sync', { detail: res }));
		}
		if (res.conflicts > 0) {
			toast.error(
				`${res.conflicts} offline sale${res.conflicts === 1 ? '' : 's'} moved to the Conflict Queue`
			);
			activeTab = 'conflicts';
			drawerOpen = true;
		}
	}

	async function handleRetrySingle(entry: ConflictEntry) {
		if (!online || busyId) return;
		busyId = entry.id;
		try {
			const res = await retryConflict(entry.id, api);
			if (res.ok) {
				toast.success(
					res.oversold
						? `Reconciled ${entry.summary?.offlineOrderRef ?? 'sale'} under Allow & Flag (oversell alert created)`
						: `Synced ${entry.summary?.offlineOrderRef ?? 'sale'} successfully`
				);
				window.dispatchEvent(
					new CustomEvent('offline-sync', {
						detail: { synced: 1, reconciled: res.oversold ? 1 : 0, conflicts: 0, failed: 0 }
					})
				);
			} else {
				toast.error(`Retry failed: ${res.error}`);
			}
		} finally {
			busyId = null;
		}
	}

	async function handleRetryAll() {
		if (!online || busyId) return;
		busyId = '__all__';
		try {
			const res = await retryAllConflicts(api);
			if (res.resolved > 0) {
				toast.success(`Resolved ${res.resolved} conflict${res.resolved === 1 ? '' : 's'}`);
				window.dispatchEvent(
					new CustomEvent('offline-sync', {
						detail: { synced: res.resolved, reconciled: res.reconciled, conflicts: 0, failed: 0 }
					})
				);
			}
			if (res.remaining > 0) {
				toast.warning(`${res.remaining} conflict${res.remaining === 1 ? '' : 's'} still require review`);
			}
		} finally {
			busyId = null;
		}
	}

	async function handleDiscard(entry: ConflictEntry) {
		await discardConflict(entry.id);
		toast.info(`Dismissed ${entry.summary?.offlineOrderRef ?? 'offline sale'} from Conflict Queue`);
	}

	function handleKeydown(e: KeyboardEvent) {
		if (e.key === 'Escape' && drawerOpen) {
			closeDrawer();
		}
	}

	const showBanner = $derived(!online || conflicts > 0 || pending > 0);
</script>

<svelte:window onkeydown={handleKeydown} />

{#if showBanner}
	<div
		class="offline-banner"
		class:is-conflict={online && conflicts > 0}
		class:is-syncing={online && conflicts === 0 && pending > 0}
		role="status"
		aria-live="polite"
	>
		{#if !online}
			<WifiOff size={15} class="banner-icon text-warning" />
			<span>
				<strong>Offline Mode</strong> · {terminalId}
				{#if cachedProducts > 0}
					· {cachedProducts} cached items ready
				{/if}
				{#if pending > 0}
					· <strong>{pending}</strong> sale{pending === 1 ? '' : 's'} queued
				{/if}
			</span>
		{:else if conflicts > 0}
			<AlertTriangle size={15} class="banner-icon text-destructive" />
			<span>
				<strong>{conflicts}</strong> offline sale conflict{conflicts === 1 ? '' : 's'} require
				reconciliation (never auto-dropped).
			</span>
		{:else}
			<RefreshCw size={15} class="banner-icon text-primary {syncing ? 'animate-spin' : ''}" />
			<span>
				{syncing ? 'Syncing' : 'Pending'} <strong>{pending}</strong> queued offline sale{pending ===
				1
					? ''
					: 's'}…
			</span>
		{/if}

		<div class="banner-actions">
			{#if online && pending > 0}
				<button
					type="button"
					class="banner-btn"
					disabled={syncing}
					onclick={() => void handleSyncNow()}
				>
					<RefreshCw size={12} class={syncing ? 'animate-spin' : ''} />
					Sync Now
				</button>
			{/if}
			{#if conflicts > 0}
				<button
					type="button"
					class="banner-btn banner-btn-danger"
					onclick={() => openDrawer('conflicts')}
				>
					Review Conflicts ({conflicts})
				</button>
			{:else if pending > 0}
				<button type="button" class="banner-btn" onclick={() => openDrawer('pending')}>
					View Queue ({pending})
				</button>
			{/if}
		</div>
	</div>
{/if}

{#if drawerOpen}
	<div
		class="fixed inset-0 z-[240] flex justify-end bg-foreground/20 backdrop-blur-[2px]"
		role="presentation"
		onclick={(e) => {
			if (e.target === e.currentTarget) closeDrawer();
		}}
	>
		<aside
			role="dialog"
			aria-modal="true"
			aria-label="Offline Sync and Conflict Queue"
			class="glass-float flex h-full w-full max-w-lg flex-col border-l border-border/80 shadow-2xl"
		>
			<header class="flex items-center justify-between border-b border-border/70 px-5 py-4">
				<div class="flex items-center gap-2.5">
					<span
						class="inline-flex h-9 w-9 items-center justify-center rounded-xl bg-primary/10 text-primary"
					>
						<CloudOff size={18} />
					</span>
					<div>
						<h2 class="text-sm font-semibold text-foreground">Offline Sync &amp; Conflict Queue</h2>
						<p class="text-xs text-muted-foreground">
							Terminal <span class="font-mono font-semibold text-foreground">{terminalId}</span> ·
							{online ? 'Online' : 'Offline'}
						</p>
					</div>
				</div>
				<button
					type="button"
					onclick={closeDrawer}
					aria-label="Close offline queue drawer"
					class="inline-flex h-8 w-8 items-center justify-center rounded-lg text-muted-foreground transition hover:bg-muted hover:text-foreground"
				>
					<X size={16} />
				</button>
			</header>

			<div class="flex items-center justify-between border-b border-border/70 px-5 py-2.5">
				<div class="inline-flex rounded-lg border border-border/70 bg-muted/40 p-0.5 text-xs">
					<button
						type="button"
						onclick={() => offlineDrawerTab.set('conflicts')}
						class="rounded-md px-2.5 py-1 font-medium transition {activeTab === 'conflicts'
							? 'bg-card text-foreground shadow-2xs'
							: 'text-muted-foreground hover:text-foreground'}"
					>
						Conflicts ({conflicts})
					</button>
					<button
						type="button"
						onclick={() => offlineDrawerTab.set('pending')}
						class="rounded-md px-2.5 py-1 font-medium transition {activeTab === 'pending'
							? 'bg-card text-foreground shadow-2xs'
							: 'text-muted-foreground hover:text-foreground'}"
					>
						Outbox ({pending})
					</button>
					<button
						type="button"
						onclick={() => offlineDrawerTab.set('cache')}
						class="rounded-md px-2.5 py-1 font-medium transition {activeTab === 'cache'
							? 'bg-card text-foreground shadow-2xs'
							: 'text-muted-foreground hover:text-foreground'}"
					>
						Cache ({cachedProducts})
					</button>
				</div>

				{#if activeTab === 'conflicts' && conflicts > 0}
					<div class="flex items-center gap-1.5">
						<button
							type="button"
							onclick={() => void exportConflictsJson()}
							class="inline-flex items-center gap-1 rounded-lg border border-border bg-card px-2.5 py-1 text-xs font-medium text-foreground transition hover:bg-muted"
						>
							<Download size={12} />
							Export
						</button>
						<button
							type="button"
							disabled={!online || busyId !== null}
							onclick={() => void handleRetryAll()}
							class="btn-soothe inline-flex h-7 items-center gap-1 px-2.5 text-xs font-semibold disabled:opacity-50"
						>
							<RefreshCw size={12} class={busyId === '__all__' ? 'animate-spin' : ''} />
							Retry All
						</button>
					</div>
				{:else if activeTab === 'pending' && pending > 0 && online}
					<button
						type="button"
						disabled={syncing}
						onclick={() => void handleSyncNow()}
						class="btn-soothe inline-flex h-7 items-center gap-1 px-2.5 text-xs font-semibold disabled:opacity-50"
					>
						<RefreshCw size={12} class={syncing ? 'animate-spin' : ''} />
						Sync All
					</button>
				{/if}
			</div>

			<div class="flex-1 space-y-3 overflow-y-auto p-5">
				{#if activeTab === 'conflicts'}
					{#if conflictList.length === 0}
						<div class="flex flex-col items-center justify-center py-14 text-center">
							<CheckCircle2 size={32} class="text-success" />
							<p class="mt-2.5 text-sm font-semibold text-foreground">No unresolved conflicts</p>
							<p class="mt-1 max-w-xs text-xs text-muted-foreground">
								All offline checkouts synced cleanly or were reconciled under Allow &amp; Flag.
							</p>
						</div>
					{:else}
						{#each conflictList as entry (entry.id)}
							<div
								class="rounded-xl border border-destructive/30 bg-destructive/5 p-3.5 shadow-2xs"
							>
								<div class="flex items-start justify-between gap-2">
									<div>
										<p class="font-mono text-xs font-semibold text-foreground">
											{entry.summary?.offlineOrderRef ?? entry.id.slice(0, 12)}
										</p>
										<p class="mt-0.5 text-[11px] text-muted-foreground">
											{new Date(entry.timestamp).toLocaleString()} ·
											{(entry.summary?.paymentMethod ?? 'cash').toUpperCase()}
											{#if entry.summary?.customerName}
												· {entry.summary.customerName}
											{/if}
										</p>
									</div>
									{#if entry.summary?.total != null}
										<span class="font-mono text-xs font-bold text-foreground">
											{formatCurrency(entry.summary.total)}
										</span>
									{/if}
								</div>

								{#if entry.summary?.itemsPreview}
									<p class="mt-2 text-xs text-foreground/90">{entry.summary.itemsPreview}</p>
								{/if}

								<div
									class="mt-2 rounded-lg border border-destructive/25 bg-card/85 px-2.5 py-1.5 text-xs text-destructive"
								>
									<span class="font-mono font-semibold">HTTP {entry.errorStatus || 'ERR'}:</span>
									{entry.errorMessage}
								</div>

								<div class="mt-3 flex items-center justify-end gap-2">
									<button
										type="button"
										onclick={() => void handleDiscard(entry)}
										class="inline-flex items-center gap-1 rounded-lg px-2.5 py-1 text-xs font-medium text-muted-foreground transition hover:bg-muted hover:text-destructive"
									>
										<Trash2 size={12} />
										Dismiss
									</button>
									<button
										type="button"
										disabled={!online || busyId !== null}
										onclick={() => void handleRetrySingle(entry)}
										class="btn-soothe inline-flex h-7 items-center gap-1 px-3 text-xs font-semibold disabled:opacity-50"
									>
										<RefreshCw size={12} class={busyId === entry.id ? 'animate-spin' : ''} />
										Retry Sync
									</button>
								</div>
							</div>
						{/each}
					{/if}
				{:else if activeTab === 'cache'}
					<div class="space-y-3">
						<div class="rounded-xl border border-border/80 bg-card/90 p-4 space-y-2 text-xs">
							<div class="flex items-center justify-between">
								<span class="text-muted-foreground">Terminal ID</span>
								<span class="font-mono font-semibold text-foreground">{terminalId}</span>
							</div>
							<div class="flex items-center justify-between">
								<span class="text-muted-foreground">Connection Status</span>
								<span class="font-semibold {online ? 'text-success' : 'text-warning'}">
									{online ? 'Online (Auto-sync active)' : 'Offline (Queuing locally)'}
								</span>
							</div>
							<div class="flex items-center justify-between">
								<span class="text-muted-foreground">Cached Products in IndexedDB</span>
								<span class="font-mono font-semibold text-foreground">{cachedProducts}</span>
							</div>
							<div class="flex items-center justify-between">
								<span class="text-muted-foreground">Last Catalog Snapshot</span>
								<span class="text-foreground">
									{lastSyncedAt ? new Date(lastSyncedAt).toLocaleString() : 'Not synced yet'}
								</span>
							</div>
						</div>
						<div class="rounded-xl border border-border/70 bg-muted/30 p-3.5 text-xs text-muted-foreground space-y-1.5">
							<p class="font-semibold text-foreground">How Offline Sync &amp; Reconciliation Works</p>
							<p>1. Offline cash sales are saved to IndexedDB Outbox with a unique <code class="font-mono">Idempotency-Key</code> and terminal receipt ref.</p>
							<p>2. On reconnect, the Outbox auto-replays in chronological order with <code class="font-mono">X-Offline-Replay: true</code>.</p>
							<p>3. If stock dropped while offline, the server accepts the sale under <strong>Allow &amp; Flag</strong>, drains batches to 0, and creates an <strong>OFFLINE_OVERSELL</strong> alert in Alerts &amp; Orders.</p>
							<p>4. If any sale fails with a 4xx validation/policy error, it is moved to the <strong>Conflicts</strong> tab (never silently dropped) for Retry, Export JSON, or Dismiss.</p>
						</div>
					</div>
				{:else if pendingList.length === 0}
					<div class="flex flex-col items-center justify-center py-14 text-center">
						<CheckCircle2 size={32} class="text-success" />
						<p class="mt-2.5 text-sm font-semibold text-foreground">Outbox is empty</p>
						<p class="mt-1 max-w-xs text-xs text-muted-foreground">
							No offline checkouts are waiting to sync.
						</p>
					</div>
				{:else}
					{#each pendingList as entry (entry.id)}
						<div class="rounded-xl border border-border/80 bg-card/90 p-3.5 shadow-2xs">
							<div class="flex items-start justify-between gap-2">
								<div>
									<p class="font-mono text-xs font-semibold text-foreground">
										{entry.summary?.offlineOrderRef ?? entry.id.slice(0, 12)}
									</p>
									<p class="mt-0.5 text-[11px] text-muted-foreground">
										{new Date(entry.timestamp).toLocaleString()} ·
										{(entry.summary?.paymentMethod ?? 'cash').toUpperCase()}
									</p>
								</div>
								{#if entry.summary?.total != null}
									<span class="font-mono text-xs font-bold text-foreground">
										{formatCurrency(entry.summary.total)}
									</span>
								{/if}
							</div>
							{#if entry.summary?.itemsPreview}
								<p class="mt-2 text-xs text-foreground/90">{entry.summary.itemsPreview}</p>
							{/if}
						</div>
					{/each}
				{/if}
			</div>
		</aside>
	</div>
{/if}

<style>
	.offline-banner {
		position: fixed;
		top: 0;
		left: 0;
		right: 0;
		z-index: 100;
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		justify-content: center;
		gap: 0.6rem;
		padding: 0.45rem 1rem;
		background: hsl(var(--warning) / 0.14);
		color: hsl(var(--foreground));
		border-bottom: 1px solid hsl(var(--warning) / 0.35);
		backdrop-filter: blur(22px) saturate(180%);
		-webkit-backdrop-filter: blur(22px) saturate(180%);
		box-shadow: var(--shadow-xs);
		font-size: 0.8125rem;
		font-weight: 500;
	}

	.offline-banner.is-conflict {
		background: hsl(var(--destructive) / 0.12);
		border-bottom-color: hsl(var(--destructive) / 0.35);
	}

	.offline-banner.is-syncing {
		background: hsl(var(--primary) / 0.1);
		border-bottom-color: hsl(var(--primary) / 0.28);
	}

	.banner-actions {
		display: inline-flex;
		align-items: center;
		gap: 0.4rem;
	}

	.banner-btn {
		display: inline-flex;
		align-items: center;
		gap: 0.3rem;
		height: 1.65rem;
		padding: 0 0.6rem;
		border-radius: 0.45rem;
		border: 1px solid hsl(var(--border));
		background: hsl(var(--card) / 0.9);
		color: hsl(var(--foreground));
		font-size: 0.72rem;
		font-weight: 600;
		cursor: pointer;
		transition: all 0.15s ease;
	}

	.banner-btn:hover:not(:disabled) {
		border-color: hsl(var(--primary) / 0.45);
		background: hsl(var(--card));
	}

	.banner-btn:disabled {
		opacity: 0.5;
		cursor: not-allowed;
	}

	.banner-btn-danger {
		border-color: hsl(var(--destructive) / 0.45);
		background: hsl(var(--destructive));
		color: hsl(var(--destructive-foreground));
	}

	.banner-btn-danger:hover:not(:disabled) {
		background: hsl(var(--destructive) / 0.9);
		border-color: hsl(var(--destructive));
	}
</style>
