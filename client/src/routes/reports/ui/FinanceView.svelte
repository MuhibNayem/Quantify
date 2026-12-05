<script lang="ts">
	import { reportsApi } from '$lib/api/resources';
	import { formatCurrency } from '$lib/utils';
	import { settings } from '$lib/stores/settings';
	import { Wallet, Coins, Percent, Gauge, Landmark, Vault, ScanEye, Download } from 'lucide-svelte';
	import KpiTile from './KpiTile.svelte';
	import ReportCard from './ReportCard.svelte';
	import { rangeParams } from '$lib/analytics/range';
	import { downloadCsv } from '$lib/analytics/csv';
	import './reports.css';
	import { goto } from '$app/navigation';
	import { clickable, openDrill } from './drill';

	let { from, to, tz, refreshKey = 0 }: { from: string; to: string; tz: string; refreshKey?: number } = $props();

	let loading = $state(true);
	let denied = $state(false);
	let gmroi = $state<{ TotalRevenue: number; COGS: number; GrossMargin: number; AverageInventoryVal: number; GMROI: number } | null>(null);
	let tax = $state<{ TaxRate: number; TaxableAmount: number; TaxAmount: number }[]>([]);
	let cash = $state<any[]>([]);
	let audits = $state<any[]>([]);

	const money = $derived.by(() => {
		void $settings;
		return (n: number) => formatCurrency(n ?? 0);
	});

	let seq = 0;
	async function load() {
		const id = ++seq;
		loading = true;
		const params = rangeParams(from, to, tz);
		const r = await Promise.allSettled([
			reportsApi.gmroi(params),
			reportsApi.taxLiability(params),
			reportsApi.cashReconciliation(params),
			reportsApi.voidAudit(params)
		]);
		if (id !== seq) return;
		denied = r.every((x) => x.status === 'rejected' && (x.reason as any)?.response?.status === 403);
		const val = (i: number) => (r[i].status === 'fulfilled' ? (r[i] as PromiseFulfilledResult<any>).value : null);
		gmroi = val(0);
		tax = Array.isArray(val(1)) ? val(1) : [];
		cash = Array.isArray(val(2)) ? val(2) : [];
		audits = Array.isArray(val(3)) ? val(3) : [];
		loading = false;
	}
	$effect(() => {
		void from;
		void to;
		void tz;
		void refreshKey;
		load();
	});

	const margin = $derived(gmroi && gmroi.TotalRevenue ? (gmroi.GrossMargin / gmroi.TotalRevenue) * 100 : 0);
	const taxTotal = $derived(tax.reduce((s, t) => s + (t.TaxAmount || 0), 0));
	const taxable = $derived(tax.reduce((s, t) => s + (t.TaxableAmount || 0), 0));

	const parseChanges = (raw: unknown): Record<string, any> => {
		if (!raw) return {};
		if (typeof raw === 'object') return raw as Record<string, any>;
		try {
			return JSON.parse(String(raw));
		} catch {
			return {};
		}
	};
	const actionLabel = (a: string) =>
		({ MANUAL_DISCOUNT: 'Order discount', PRICE_OVERRIDE: 'Price override', VOID: 'Void', ORDER_VOID: 'Void', REFUND: 'Refund', LINE_VOID: 'Line removed' })[a] ??
		(a || 'Change').replace(/_/g, ' ').toLowerCase().replace(/^\w/, (c) => c.toUpperCase());
	const auditRows = $derived(
		audits.map((a) => {
			const ch = parseChanges(a.Changes);
			return {
				id: a.ID,
				when: a.Timestamp || a.CreatedAt,
				action: actionLabel(a.Action),
				ref: a.EntityID,
				who: a.User ? [a.User.FirstName, a.User.LastName].filter(Boolean).join(' ') || a.User.Username : `User #${a.UserID}`,
				amount: Number(ch.amount ?? ch.discount_amount ?? ch.voided_amount ?? 0),
				reason: ch.reason ?? ''
			};
		})
	);
	const auditTotal = $derived(auditRows.reduce((s, r) => s + r.amount, 0));
	const when = (d: string) => new Date(d).toLocaleString($settings.locale || undefined, { day: 'numeric', month: 'short', hour: 'numeric', minute: '2-digit' });
	function openCash(s: any) {
		const v = Number(s.Variance) || 0;
		const who = s.User ? [s.User.FirstName, s.User.LastName].filter(Boolean).join(' ') || s.User.Username : s.CashierName ?? `#${s.ID}`;
		openDrill({
			kind: 'facts',
			title: `Drawer session #${s.ID}`,
			subtitle: `${who}${s.Location?.Name ? ` · ${s.Location.Name}` : ''} · ${s.Status === 'OPEN' ? 'still open' : 'closed'}`,
			facts: [
				{ label: 'Opened', value: when(s.StartTime) },
				{ label: 'Closed', value: s.EndTime ? when(s.EndTime) : '—' },
				{ label: 'Opening float', value: money(s.StartingCash ?? 0) },
				{ label: 'Cash sales', value: money(s.TotalSales ?? 0) },
				{ label: 'Refunds paid out', value: money(s.TotalRefunds ?? 0) },
				{ label: 'Cash drops', value: money(s.TotalDrops ?? 0) },
				{ label: 'Expected in drawer', value: money(s.SystemCash ?? 0) },
				{ label: 'Counted', value: s.Status === 'OPEN' ? '—' : money(s.EndingCash ?? 0) },
				{ label: 'Variance', value: s.Status === 'OPEN' ? '—' : `${v > 0 ? '+' : ''}${money(v)}`, tone: s.Status === 'OPEN' ? undefined : Math.abs(v) < 0.01 ? 'good' : 'bad' },
				{ label: 'Notes', value: s.Notes || '—' }
			],
			link: { label: 'Open POS cash drawer', href: '/pos' }
		});
	}

	const closedCash = $derived(cash.filter((c) => c.Status !== 'OPEN'));
	const cashVariance = $derived(closedCash.reduce((s, c) => s + (Number(c.Variance) || 0), 0));
</script>

{#if denied}
	<div class="panel p-8 text-center text-sm text-muted-foreground">You don't have access to financial reports.</div>
{:else}
	<div class="space-y-5">
		<div class="grid grid-cols-2 gap-3 xl:grid-cols-4">
			<KpiTile label="Revenue" onclick={() => openDrill({ kind: 'orders', title: 'Revenue', subtitle: 'Orders in the selected period' })} icon={Wallet} value={money(gmroi?.TotalRevenue ?? 0)} sub="Item sales before tax" {loading} />
			<KpiTile label="Cost of goods sold" onclick={() => openDrill({ kind: 'orders', title: 'Cost of goods sold', subtitle: 'Revenue minus gross profit on each order is its cost' })} icon={Coins} value={money(gmroi?.COGS ?? 0)} sub="At batch landed cost" {loading} />
			<KpiTile label="Gross margin" onclick={() => openDrill({ kind: 'orders', title: 'Gross margin', subtitle: 'Profit on each order in the period' })} icon={Percent} value="{margin.toFixed(1)}%" sub="{money(gmroi?.GrossMargin ?? 0)} gross profit" {loading} />
			<KpiTile
				label="GMROI"
				icon={Gauge}
				value="{(gmroi?.GMROI ?? 0).toFixed(2)}×"
				sub="Profit per {money(1)} of average stock"
				{loading}
			/>
		</div>

		<div class="grid gap-5 min-[1700px]:grid-cols-2">
			<ReportCard title="Tax collected" subtitle="By rate, for your tax return" icon={Landmark} {loading} empty={!tax.length} emptyText="No taxable sales in this period.">
				{#snippet actions()}
					{#if tax.length}
						<button type="button" class="rpt-csv" onclick={() => downloadCsv(`tax-${from}-to-${to}`, tax.map((t) => ({ 'Rate %': t.TaxRate, 'Taxable sales': t.TaxableAmount, 'Tax collected': t.TaxAmount })))}><Download class="h-3.5 w-3.5" /> CSV</button>
					{/if}
				{/snippet}
				<table class="rpt-t">
					<thead><tr><th>Rate</th><th class="text-right">Taxable sales</th><th class="text-right">Tax collected</th></tr></thead>
					<tbody>
						{#each tax as t (t.TaxRate)}
							<tr class="rpt-click" use:clickable onclick={() => openDrill({ kind: 'orders', title: `Tax at ${t.TaxRate}%`, subtitle: 'Orders that collected tax in this period', filters: { taxed: true } })}>
								<td class="font-medium">{t.TaxRate > 0 ? `${t.TaxRate}%` : 'Exempt / zero-rated'}</td>
								<td class="num-mono text-right">{money(t.TaxableAmount)}</td>
								<td class="num-mono text-right">{money(t.TaxAmount)}</td>
							</tr>
						{/each}
						<tr class="tot">
							<td>Total</td>
							<td class="num-mono text-right">{money(taxable)}</td>
							<td class="num-mono text-right">{money(taxTotal)}</td>
						</tr>
					</tbody>
				</table>
			</ReportCard>

			<ReportCard
				title="Cash drawers"
				subtitle={closedCash.length ? `Net variance ${money(cashVariance)} across ${closedCash.length} closed session${closedCash.length === 1 ? '' : 's'}` : 'Counted cash versus what the system expected'}
				icon={Vault}
				{loading}
				empty={!cash.length}
				emptyText="No drawer sessions in this period."
			>
				<div class="overflow-x-auto">
					<table class="rpt-t">
						<thead><tr><th>Session</th><th class="text-right">Opening</th><th class="text-right">Expected</th><th class="text-right">Counted</th><th class="text-right">Variance</th></tr></thead>
						<tbody>
							{#each cash as s (s.ID)}
								{@const v = Number(s.Variance) || 0}
								<tr class="rpt-click" use:clickable onclick={() => openCash(s)}>
									<td>
										<span class="block font-medium">{s.User ? [s.User.FirstName, s.User.LastName].filter(Boolean).join(' ') || s.User.Username : s.CashierName ?? `#${s.ID}`}</span>
										<span class="block text-xs text-muted-foreground">{when(s.StartTime)}{s.Location?.Name ? ` · ${s.Location.Name}` : ''}</span>
									</td>
									<td class="num-mono text-right">{money(s.StartingCash ?? s.OpeningBalance ?? 0)}</td>
									<td class="num-mono text-right">{money(s.SystemCash ?? s.SystemCalculated ?? 0)}</td>
									<td class="num-mono text-right">{s.Status === 'OPEN' ? '—' : money(s.EndingCash ?? s.ClosingBalance ?? 0)}</td>
									<td class="text-right">
										{#if s.Status === 'OPEN'}<span class="rpt-badge">Open</span>
										{:else if Math.abs(v) < 0.01}<span class="rpt-badge" data-tone="success">Balanced</span>
										{:else}<span class="rpt-badge" data-tone="danger">{v > 0 ? '+' : ''}{money(v)}</span>{/if}
									</td>
								</tr>
							{/each}
						</tbody>
					</table>
				</div>
			</ReportCard>
		</div>

		<ReportCard
			title="Discounts, overrides & voids"
			subtitle={auditRows.length ? `${auditRows.length} actions · ${money(auditTotal)} in total` : 'Every price change made at the till, with who and why'}
			icon={ScanEye}
			help="Review unusual patterns: one person, one customer, or the same reason repeating."
			{loading}
			empty={!auditRows.length}
			emptyText="No discounts, overrides or voids in this period."
		>
			{#snippet actions()}
				{#if auditRows.length}
					<button type="button" class="rpt-csv" onclick={() => downloadCsv(`till-audit-${from}-to-${to}`, auditRows.map((r) => ({ When: r.when, Action: r.action, Order: r.ref, By: r.who, Amount: r.amount, Reason: r.reason })))}><Download class="h-3.5 w-3.5" /> CSV</button>
				{/if}
			{/snippet}
			<div class="overflow-x-auto">
				<table class="rpt-t">
					<thead><tr><th>When</th><th>Action</th><th>Order</th><th>By</th><th>Reason</th><th class="text-right">Amount</th></tr></thead>
					<tbody>
						{#each auditRows.slice(0, 50) as r (r.id)}
							<tr class:rpt-click={!!r.ref} use:clickable onclick={() => r.ref && goto(`/orders/${encodeURIComponent(r.ref)}`)}>
								<td class="text-muted-foreground">{when(r.when)}</td>
								<td><span class="rpt-badge" data-tone="warning">{r.action}</span></td>
								<td class="num-mono text-xs">{r.ref}</td>
								<td>{r.who}</td>
								<td class="wrap max-w-[16rem] text-muted-foreground">{r.reason || '—'}</td>
								<td class="num-mono text-right font-semibold">{r.amount ? money(r.amount) : '—'}</td>
							</tr>
						{/each}
					</tbody>
				</table>
			</div>
		</ReportCard>
	</div>
{/if}

<style>
	.tot td {
		font-weight: 650;
		background: hsl(var(--muted) / 0.35);
	}
</style>
