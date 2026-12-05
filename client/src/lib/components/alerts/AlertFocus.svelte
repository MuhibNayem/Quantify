<!-- Shown on a product page opened from an alert (?alert=<id>): what happened,
     where stock stands, and one-click next steps prefilled for this product. -->
<script lang="ts">
	import { alertsApi, productsApi } from '$lib/api/resources';
	import { alertActions } from '$lib/alerts/links';
	import { auth } from '$lib/stores/auth';
	import { toast } from 'svelte-sonner';
	import type { Alert, Product, ProductAlertRule } from '$lib/types';
	import { PackageX, TrendingDown, CalendarClock, TrendingUp, BellRing, CheckCircle2, ArrowRight, Loader2, X } from 'lucide-svelte';

	let { alertId, product }: { alertId: number; product: Product } = $props();

	let alert = $state<Alert | null>(null);
	let onHand = $state<number | null>(null);
	let rule = $state<ProductAlertRule | null>(null);
	let loading = $state(true);
	let failed = $state(false);
	let resolving = $state(false);
	let dismissed = $state(false);

	$effect(() => {
		const id = alertId;
		const pid = product.ID;
		loading = true;
		failed = false;
		Promise.allSettled([alertsApi.get(id), productsApi.stock(pid), alertsApi.getProductSettings(pid)]).then(([a, s, r]) => {
			if (a.status === 'fulfilled' && a.value?.ProductID === pid) alert = { ...a.value, Product: a.value.Product?.ID ? a.value.Product : product };
			else failed = true;
			onHand = s.status === 'fulfilled' ? Number(s.value?.currentQuantity ?? 0) : null;
			rule = r.status === 'fulfilled' ? ((r.value as any)?.settings ?? (r.value as any)) : null;
			loading = false;
		});
	});

	const META: Record<string, { label: string; icon: any; tone: string; explain: string }> = {
		OUT_OF_STOCK: { label: 'Out of stock', icon: PackageX, tone: 'danger', explain: 'Customers cannot buy this until it is restocked.' },
		LOW_STOCK: { label: 'Running low', icon: TrendingDown, tone: 'warning', explain: 'Stock has reached the reorder point you set.' },
		EXPIRY_ALERT: { label: 'Expiring soon', icon: CalendarClock, tone: 'warning', explain: 'A batch is close to its expiry date. Sell it first or mark it down.' },
		OVERSTOCK: { label: 'Too much stock', icon: TrendingUp, tone: 'info', explain: 'Stock is above the maximum you set, tying up cash and space.' }
	};
	const meta = $derived(META[alert?.Type ?? ''] ?? { label: 'Alert', icon: BellRing, tone: 'info', explain: '' });

	// Order enough to get back to the overstock ceiling, or twice the reorder
	// point when no ceiling is set.
	const suggestedQty = $derived.by(() => {
		if (onHand === null) return undefined;
		const low = Number(rule?.LowStockLevel ?? 0);
		const high = Number(rule?.OverStockLevel ?? 0);
		const target = high > low ? high : low > 0 ? low * 2 : 0;
		const q = target - onHand;
		return q > 0 ? q : undefined;
	});
	const actions = $derived(alert ? alertActions(alert as any, { suggestedQty }) : []);

	async function resolve() {
		if (!alert) return;
		resolving = true;
		try {
			await alertsApi.resolve(alert.ID);
			alert = { ...alert, Status: 'RESOLVED' };
			toast.success('Alert marked as resolved');
		} catch (e: any) {
			toast.error('Could not resolve the alert', { description: e?.response?.data?.error });
		} finally {
			resolving = false;
		}
	}
</script>

{#if !dismissed}
	<section class="af panel" data-tone={meta.tone} aria-live="polite">
		{#if loading}
			<div class="flex items-center gap-2 p-5 text-sm text-muted-foreground"><Loader2 class="h-4 w-4 animate-spin" /> Loading alert…</div>
		{:else if failed || !alert}
			<div class="flex items-center justify-between gap-3 p-5 text-sm text-muted-foreground">
				This alert no longer exists or belongs to another product.
				<button type="button" class="af-x" aria-label="Dismiss" onclick={() => (dismissed = true)}><X class="h-4 w-4" /></button>
			</div>
		{:else}
			<div class="af-main">
				<span class="af-icon"><meta.icon class="h-5 w-5" /></span>
				<div class="min-w-0 flex-1">
					<p class="flex flex-wrap items-center gap-2">
						<span class="text-base font-semibold">{meta.label}</span>
						{#if alert.Status === 'ACTIVE'}<span class="badge-warning">Open</span>{:else}<span class="badge-success"><CheckCircle2 class="h-3 w-3" /> Resolved</span>{/if}
						<span class="text-xs text-muted-foreground">Alert #{alert.ID} · {new Date(alert.TriggeredAt).toLocaleString(undefined, { day: 'numeric', month: 'short', hour: 'numeric', minute: '2-digit' })}</span>
					</p>
					<p class="mt-1 text-sm">{alert.Message}</p>
					{#if meta.explain}<p class="mt-0.5 text-xs text-muted-foreground">{meta.explain}</p>{/if}
				</div>
				<button type="button" class="af-x" aria-label="Dismiss" onclick={() => (dismissed = true)}><X class="h-4 w-4" /></button>
			</div>
			<dl class="af-facts">
				<div><dt>On hand now</dt><dd class="num-mono">{onHand ?? '—'}</dd></div>
				<div><dt>Reorder point</dt><dd class="num-mono">{rule?.LowStockLevel ? rule.LowStockLevel : 'Not set'}</dd></div>
				<div><dt>Maximum</dt><dd class="num-mono">{rule?.OverStockLevel ? rule.OverStockLevel : 'Not set'}</dd></div>
				{#if suggestedQty && (alert.Type === 'LOW_STOCK' || alert.Type === 'OUT_OF_STOCK')}
					<div><dt>Suggested order</dt><dd class="num-mono">{suggestedQty} units</dd></div>
				{/if}
			</dl>
			{#if alert.Status === 'ACTIVE'}
				<div class="af-actions">
					{#each actions as a (a.label)}
						<a href={a.href} class={a.primary ? 'af-btn af-btn-primary' : 'af-btn'}>{a.label} <ArrowRight class="h-3.5 w-3.5" /></a>
					{/each}
					{#if auth.hasPermission('alerts.manage')}
						<button type="button" class="af-btn af-btn-ghost" onclick={resolve} disabled={resolving}>
							{#if resolving}<Loader2 class="h-3.5 w-3.5 animate-spin" />{:else}<CheckCircle2 class="h-3.5 w-3.5" />{/if}
							Mark resolved
						</button>
					{/if}
				</div>
			{/if}
		{/if}
	</section>
{/if}

<style>
	.af {
		overflow: hidden;
		box-shadow:
			inset 3px 0 0 hsl(var(--info)),
			var(--shadow-sm),
			0 0 0 1px hsl(var(--border));
	}
	[data-tone='warning'].af {
		box-shadow:
			inset 3px 0 0 hsl(var(--warning)),
			var(--shadow-sm),
			0 0 0 1px hsl(var(--warning) / 0.35);
		background: linear-gradient(90deg, hsl(var(--warning) / 0.06), hsl(var(--card)) 45%);
	}
	[data-tone='danger'].af {
		box-shadow:
			inset 3px 0 0 hsl(var(--destructive)),
			var(--shadow-sm),
			0 0 0 1px hsl(var(--destructive) / 0.3);
		background: linear-gradient(90deg, hsl(var(--destructive) / 0.06), hsl(var(--card)) 45%);
	}
	.af-main {
		display: flex;
		gap: 0.875rem;
		padding: 1.125rem 1.25rem 0.75rem;
	}
	.af-icon {
		display: grid;
		place-items: center;
		width: 2.5rem;
		height: 2.5rem;
		flex: none;
		border-radius: var(--radius-md);
		color: hsl(var(--info));
		background: hsl(var(--info) / 0.12);
	}
	[data-tone='warning'] .af-icon {
		color: hsl(var(--warning));
		background: hsl(var(--warning) / 0.14);
	}
	[data-tone='danger'] .af-icon {
		color: hsl(var(--destructive));
		background: hsl(var(--destructive) / 0.1);
	}
	.af-x {
		display: grid;
		place-items: center;
		width: 1.75rem;
		height: 1.75rem;
		flex: none;
		border-radius: var(--radius-sm);
		color: hsl(var(--muted-foreground));
	}
	.af-x:hover {
		background: hsl(var(--muted));
	}
	.af-facts {
		display: grid;
		grid-template-columns: repeat(auto-fit, minmax(8rem, 1fr));
		gap: 0.5rem;
		padding: 0 1.25rem 0.875rem 4.625rem;
	}
	.af-facts > div {
		padding: 0.5rem 0.75rem;
		border-radius: var(--radius-md);
		background: hsl(var(--muted) / 0.5);
	}
	.af-facts dt {
		font-size: 0.6875rem;
		color: hsl(var(--muted-foreground));
	}
	.af-facts dd {
		font-size: 0.9375rem;
		font-weight: 600;
	}
	.af-actions {
		display: flex;
		flex-wrap: wrap;
		gap: 0.5rem;
		padding: 0.75rem 1.25rem 1rem 4.625rem;
		border-top: 1px solid hsl(var(--border) / 0.6);
	}
	.af-btn {
		display: inline-flex;
		align-items: center;
		gap: 0.375rem;
		height: 2.25rem;
		padding: 0 0.875rem;
		border-radius: var(--radius-md);
		font-size: 0.8125rem;
		font-weight: 600;
		color: hsl(var(--foreground));
		background: hsl(var(--card));
		box-shadow: inset 0 0 0 1px hsl(var(--border));
	}
	.af-btn:hover {
		background: hsl(var(--muted));
	}
	.af-btn-primary {
		color: hsl(var(--primary-foreground));
		background: hsl(var(--primary));
		box-shadow: none;
	}
	.af-btn-primary:hover {
		background: hsl(var(--primary) / 0.9);
	}
	.af-btn-ghost {
		box-shadow: none;
		color: hsl(var(--muted-foreground));
		background: transparent;
	}
	@media (max-width: 640px) {
		.af-facts,
		.af-actions {
			padding-left: 1.25rem;
		}
	}
</style>
