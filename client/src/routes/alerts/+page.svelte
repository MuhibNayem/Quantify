<script lang="ts">
	import { onMount } from 'svelte';
	import { page } from '$app/stores';
	import { goto } from '$app/navigation';
	import { toast } from 'svelte-sonner';
	import { alertsApi } from '$lib/api/resources';
	import { rolesApi } from '$lib/api/roles';
	import { optimistic } from '$lib/optimistic';
	import type { Alert, Product, ProductAlertRule, Role } from '$lib/types';
	import { auth } from '$lib/stores/auth';
	import DetailsModal from '$lib/components/DetailsModal.svelte';
	import type { DetailBuilderContext, DetailSection } from '$lib/components/DetailsModal.svelte';
	import WorkspaceHeader from '$lib/components/layout/WorkspaceHeader.svelte';
	import { Input } from '$lib/components/ui/input';
	import { Button } from '$lib/components/ui/button';
	import EmptyState from '$lib/components/ui/empty-state.svelte';
	import TimeAgo from '$lib/components/ui/time-ago.svelte';
	import { DataGrid, type DataGridColumn } from '$lib/components/ui/data-grid';
	import ProductSelector from '$lib/components/ui/product-selector.svelte';
	import UserSelector from '$lib/components/ui/user-selector.svelte';
	import {
		Activity,
		AlertTriangle,
		ArrowRight,
		Bell,
		CalendarClock,
		CheckCircle2,
		Info,
		Loader2,
		Mail,
		MessageSquare,
		Package,
		PackageX,
		Pencil,
		Play,
		Plus,
		RefreshCw,
		Route,
		Siren,
		SlidersHorizontal,
		Trash2,
		TrendingDown,
		TrendingUp,
		X
	} from 'lucide-svelte';

	$effect(() => {
		if (!auth.hasPermission('alerts.view')) {
			toast.error('Access Denied', { description: 'You do not have permission to view alerts.' });
			goto('/');
		}
	});

	const canManage = auth.hasPermission('alerts.manage');
	const canManageUserPrefs = auth.hasPermission('settings.manage');

	// Sections live in the sidebar sub-menu as /alerts?view=…
	type AlertsView = 'live' | 'thresholds' | 'routing';
	const view = $derived.by<AlertsView>(() => {
		const v = $page.url.searchParams.get('view');
		if ((v === 'thresholds' || v === 'routing') && canManage) return v;
		return 'live';
	});

	// ── Plain-language alert types ──────────────────────────────────────
	type AlertType = 'LOW_STOCK' | 'OUT_OF_STOCK' | 'OVERSTOCK' | 'EXPIRY_ALERT';
	const ALERT_TYPES: AlertType[] = ['OUT_OF_STOCK', 'LOW_STOCK', 'EXPIRY_ALERT', 'OVERSTOCK'];
	const TYPE_INFO: Record<
		AlertType,
		{ label: string; meaning: string; icon: any; tone: string; action: { label: string; href: (a?: Alert) => string } }
	> = {
		OUT_OF_STOCK: {
			label: 'Out of stock',
			meaning: 'Nothing left to sell. Customers will be turned away.',
			icon: PackageX,
			tone: 'danger',
			action: { label: 'Reorder now', href: () => '/purchase-orders' }
		},
		LOW_STOCK: {
			label: 'Running low',
			meaning: 'Stock has dropped to the low-stock level you set.',
			icon: TrendingDown,
			tone: 'warning',
			action: { label: 'Reorder', href: () => '/purchase-orders' }
		},
		EXPIRY_ALERT: {
			label: 'Expiring soon',
			meaning: 'A batch expires within your warning window.',
			icon: CalendarClock,
			tone: 'warning',
			action: { label: 'View batches', href: () => '/operations?task=batches' }
		},
		OVERSTOCK: {
			label: 'Too much stock',
			meaning: 'Stock is above your overstock level, tying up cash on the shelf.',
			icon: TrendingUp,
			tone: 'info',
			action: { label: 'Run a promotion', href: () => '/promotions?view=campaigns' }
		}
	};
	const infoFor = (type: string) => TYPE_INFO[type as AlertType] ?? TYPE_INFO.LOW_STOCK;

	// ── Live alerts ──────────────────────────────────────────────────────
	let alerts = $state<Alert[]>([]);
	let loading = $state(false);
	let statusFilter = $state<'ACTIVE' | 'RESOLVED' | ''>('ACTIVE');
	let typeFilter = $state<AlertType | ''>('');
	let checking = $state(false);

	const countsByType = $derived(
		Object.fromEntries(
			ALERT_TYPES.map((t) => [t, alerts.filter((a) => a.Type === t && a.Status === 'ACTIVE').length])
		) as Record<AlertType, number>
	);
	const openCount = $derived(alerts.filter((a) => a.Status === 'ACTIVE').length);
	const visibleAlerts = $derived(typeFilter ? alerts.filter((a) => a.Type === typeFilter) : alerts);

	const alertColumns = $derived<DataGridColumn<Alert>[]>([
		{ key: 'type', label: 'What happened', type: 'text', hideable: false, accessor: (a) => infoFor(a.Type).label },
		{ key: 'product', label: 'Product', type: 'text', accessor: (a) => a.Product?.Name ?? `Product #${a.ProductID}` },
		{ key: 'when', label: 'When', type: 'date', accessor: (a) => a.TriggeredAt },
		{ key: 'status', label: 'Status', type: 'text', accessor: (a) => (a.Status === 'ACTIVE' ? 'Open' : 'Resolved') },
		{ key: 'actions', label: '', align: 'right', sortable: false, filterable: false, hideable: false }
	]);

	async function loadAlerts() {
		loading = true;
		try {
			alerts = await alertsApi.list({ status: statusFilter || undefined });
		} catch (error: any) {
			toast.error('Could not load alerts', { description: error?.response?.data?.error });
		} finally {
			loading = false;
		}
	}

	async function runCheck() {
		checking = true;
		try {
			await alertsApi.triggerCheck();
			await loadAlerts();
			toast.success('Stock checked', { description: 'Every product with a rule was checked just now.' });
		} catch (error: any) {
			toast.error('Check failed', { description: error?.response?.data?.error });
		} finally {
			checking = false;
		}
	}

	async function resolveAlert(alertId: number) {
		const previous = alerts.map((a) => ({ ...a }));
		try {
			await optimistic(
				() => {
					alerts = alerts.map((a) =>
						a.ID === alertId ? { ...a, Status: 'RESOLVED', UpdatedAt: new Date().toISOString() } : a
					);
				},
				() => (alerts = previous),
				() => alertsApi.resolve(alertId),
				{ success: 'Marked as resolved', error: 'Could not resolve the alert' }
			);
		} catch {
			// optimistic() already rolled back and showed the error
		}
	}

	// Detail modal
	let detailOpen = $state(false);
	let detailId = $state<number | null>(null);
	let detailSubtitle = $state<string | null>(null);
	const fmtDateTime = (v?: string | null) =>
		v ? new Date(v).toLocaleString(undefined, { dateStyle: 'medium', timeStyle: 'short' }) : '—';
	const buildAlertSections = ({ data }: DetailBuilderContext): DetailSection[] => {
		const alert = data as unknown as Alert;
		const info = infoFor(alert.Type);
		return [
			{
				type: 'summary',
				cards: [
					{ title: 'What happened', value: info.label, hint: info.meaning, icon: AlertTriangle, accent: 'amber' },
					{
						title: 'Status',
						value: alert.Status === 'ACTIVE' ? 'Open' : 'Resolved',
						hint: alert.Status === 'RESOLVED' ? `Resolved ${fmtDateTime(alert.UpdatedAt)}` : 'Needs attention',
						icon: Activity,
						accent: alert.Status === 'RESOLVED' ? 'emerald' : 'rose'
					},
					{ title: 'Raised', value: fmtDateTime(alert.TriggeredAt), hint: `Alert #${alert.ID}`, icon: CalendarClock, accent: 'slate' }
				]
			},
			{
				type: 'description',
				title: 'Details',
				items: [
					{ label: 'Product', value: alert.Product?.Name ?? `Product #${alert.ProductID}`, icon: Package },
					{ label: 'Message', value: alert.Message },
					{ label: 'Batch', value: alert.Batch?.BatchNumber ?? '—' },
					{ label: 'Batch quantity', value: alert.Batch ? `${alert.Batch.Quantity}` : '—' },
					{ label: 'Batch expiry', value: alert.Batch?.ExpiryDate ? fmtDateTime(alert.Batch.ExpiryDate) : '—' }
				]
			}
		];
	};

	// ── Stock thresholds (rules) ─────────────────────────────────────────
	let rules = $state<ProductAlertRule[]>([]);
	let rulesLoading = $state(false);
	const ruleForm = $state({ productId: '', low: '', over: '', expiry: '' });
	let ruleProduct = $state<Product | null>(null);
	let ruleSaving = $state(false);
	let ruleLoaded = $state(false);

	async function loadRules() {
		rulesLoading = true;
		try {
			rules = await alertsApi.listRules();
		} catch (error: any) {
			toast.error('Could not load alert rules', { description: error?.response?.data?.error });
		} finally {
			rulesLoading = false;
		}
	}

	async function editRule(productId: number, product?: Product | null) {
		ruleForm.productId = String(productId);
		if (product) ruleProduct = product;
		ruleLoaded = false;
		try {
			const r = await alertsApi.getProductSettings(productId);
			ruleForm.low = r.LowStockLevel ? String(r.LowStockLevel) : '';
			ruleForm.over = r.OverStockLevel ? String(r.OverStockLevel) : '';
			ruleForm.expiry = r.ExpiryAlertDays ? String(r.ExpiryAlertDays) : '';
		} catch {
			ruleForm.low = ruleForm.over = ruleForm.expiry = '';
		} finally {
			ruleLoaded = true;
		}
	}

	const lowN = $derived(Number(ruleForm.low) || 0);
	const overN = $derived(Number(ruleForm.over) || 0);
	const expiryN = $derived(Number(ruleForm.expiry) || 0);
	const ruleError = $derived(
		!ruleForm.productId
			? 'Choose a product first'
			: [ruleForm.low, ruleForm.over, ruleForm.expiry].some((v) => v !== '' && Number(v) < 0)
				? 'Levels cannot be negative'
				: overN > 0 && lowN > 0 && overN <= lowN
					? 'The overstock level must be higher than the low-stock level'
					: ''
	);
	const ruleIsEmpty = $derived(!lowN && !overN && !expiryN);

	async function saveRule() {
		if (ruleError || ruleSaving) return;
		ruleSaving = true;
		try {
			await alertsApi.updateProductSettings(Number(ruleForm.productId), {
				lowStockLevel: lowN,
				overStockLevel: overN,
				expiryAlertDays: expiryN
			});
			toast.success('Alert rule saved', { description: ruleProduct ? `${ruleProduct.Name} is now being watched.` : undefined });
			await loadRules();
		} catch (error: any) {
			toast.error('Could not save the rule', { description: error?.response?.data?.error });
		} finally {
			ruleSaving = false;
		}
	}

	async function removeRule(rule: ProductAlertRule) {
		const name = rule.Product?.Name ?? `product #${rule.ProductID}`;
		if (!window.confirm(`Stop watching ${name}? It will no longer raise any stock alerts.`)) return;
		try {
			await alertsApi.deleteProductSettings(rule.ProductID);
			toast.success(`Stopped watching ${name}`);
			if (ruleForm.productId === String(rule.ProductID)) resetRuleForm();
			await loadRules();
		} catch (error: any) {
			toast.error('Could not remove the rule', { description: error?.response?.data?.error });
		}
	}

	function resetRuleForm() {
		Object.assign(ruleForm, { productId: '', low: '', over: '', expiry: '' });
		ruleProduct = null;
		ruleLoaded = false;
	}

	// ── Routing ──────────────────────────────────────────────────────────
	let roleSubscriptions = $state<any[]>([]);
	let availableRoles = $state<Role[]>([]);
	let subsLoading = $state(false);
	let subsForbidden = $state(false);
	let addingFor = $state<AlertType | null>(null);
	let newRole = $state('');

	const subRole = (sub: any) =>
		typeof sub.Role === 'string' ? sub.Role : sub.RoleName || sub.roleName || sub.Role?.Name || '—';
	const subType = (sub: any) => sub.AlertType || sub.alertType;
	const subsByType = $derived(
		Object.fromEntries(ALERT_TYPES.map((t) => [t, roleSubscriptions.filter((s) => subType(s) === t)])) as Record<
			AlertType,
			any[]
		>
	);

	async function loadRoleSubscriptions() {
		subsLoading = true;
		try {
			const data = await alertsApi.getRoleSubscriptions();
			roleSubscriptions = Array.isArray(data) ? data : data?.subscriptions || [];
			subsForbidden = false;
		} catch (e: any) {
			if (e?.response?.status === 403) subsForbidden = true;
			else toast.error('Could not load who gets alerts');
		} finally {
			subsLoading = false;
		}
	}

	async function addRole(type: AlertType) {
		if (!newRole) return;
		try {
			await alertsApi.createRoleSubscription({ alertType: type, role: newRole });
			toast.success(`${newRole} will now get “${TYPE_INFO[type].label}” alerts`);
			addingFor = null;
			newRole = '';
			await loadRoleSubscriptions();
		} catch (e: any) {
			toast.error('Could not add the role', { description: e?.response?.data?.error });
		}
	}

	async function removeRole(sub: any) {
		try {
			await alertsApi.deleteRoleSubscription(sub.ID || sub.id);
			toast.success(`${subRole(sub)} will no longer get “${infoFor(subType(sub)).label}” alerts`);
			await loadRoleSubscriptions();
		} catch (e: any) {
			toast.error('Could not remove the role', { description: e?.response?.data?.error });
		}
	}

	const userPrefs = $state({ userId: '', email: true, sms: false, emailAddress: '', phone: '' });
	let prefsSaving = $state(false);
	async function saveUserPrefs() {
		if (!userPrefs.userId) return;
		prefsSaving = true;
		try {
			await alertsApi.updateUserNotifications(Number(userPrefs.userId), {
				emailNotificationsEnabled: userPrefs.email,
				smsNotificationsEnabled: userPrefs.sms,
				emailAddress: userPrefs.emailAddress,
				phoneNumber: userPrefs.phone
			});
			toast.success('Delivery preferences saved');
		} catch (error: any) {
			toast.error('Could not save preferences', { description: error?.response?.data?.error });
		} finally {
			prefsSaving = false;
		}
	}

	onMount(() => {
		void loadAlerts();
		if (canManage) {
			void loadRules();
			void loadRoleSubscriptions();
			rolesApi
				.list()
				.then((r) => (availableRoles = Array.isArray(r) ? r : []))
				.catch(() => {});
		}
	});

	const headerMeta = $derived(
		view === 'thresholds'
			? {
					section: 'Stock Thresholds',
					icon: SlidersHorizontal,
					description: 'Tell Quantify when a product needs your attention. Only products with a rule are watched.'
				}
			: view === 'routing'
				? {
						section: 'Alert Routing',
						icon: Route,
						description: 'Decide which team roles hear about each kind of alert, and how people are contacted.'
					}
				: {
						section: 'Live Alerts',
						icon: Siren,
						description: 'Everything in your stock that needs attention right now, with the next step for each.'
					}
	);
</script>

{#snippet typeIcon(type: string, size = 'h-4 w-4')}
	{@const info = infoFor(type)}
	{@const Icon = info.icon}
	<span class="type-icon tone-{info.tone}"><Icon class={size} /></span>
{/snippet}

{#snippet levelField(id: string, label: string, help: string, value: string, set: (v: string) => void, unit: string, icon: any, tone: string)}
	{@const Icon = icon}
	<div class="level">
		<span class="type-icon tone-{tone}"><Icon class="h-4 w-4" /></span>
		<div class="min-w-0 flex-1">
			<label for={id} class="text-sm font-semibold text-foreground">{label}</label>
			<p class="text-xs text-muted-foreground">{help}</p>
		</div>
		<div class="level-input">
			<input
				{id}
				type="number"
				min="0"
				inputmode="numeric"
				placeholder="Off"
				class="num-mono"
				{value}
				oninput={(e) => set((e.target as HTMLInputElement).value)}
			/>
			<span>{unit}</span>
		</div>
	</div>
{/snippet}

<div class="mx-auto w-full max-w-7xl space-y-6 px-4 py-8 sm:px-6 lg:px-8 lg:py-10">
	<WorkspaceHeader
		workspace="Notifications"
		workspaceHref="/alerts"
		section={headerMeta.section}
		description={headerMeta.description}
		icon={headerMeta.icon}
	>
		{#snippet actions()}
			{#if view === 'live'}
				<Button variant="outline" class="h-10 gap-1.5" onclick={loadAlerts} disabled={loading}>
					<RefreshCw class="h-4 w-4 {loading ? 'animate-spin' : ''}" /> Refresh
				</Button>
				{#if canManage}
					<Button class="btn-soothe h-10 gap-1.5" onclick={runCheck} disabled={checking}>
						{#if checking}<Loader2 class="h-4 w-4 animate-spin" />{:else}<Play class="h-4 w-4" />{/if}
						Check stock now
					</Button>
				{/if}
			{:else if view === 'thresholds'}
				<Button class="btn-soothe h-10 gap-1.5" onclick={resetRuleForm}>
					<Plus class="h-4 w-4" /> New rule
				</Button>
			{/if}
		{/snippet}
	</WorkspaceHeader>

	{#if view === 'live'}
		<!-- Summary by kind -->
		<section class="grid grid-cols-2 gap-3 lg:grid-cols-4" aria-label="Open alerts by kind">
			{#each ALERT_TYPES as type (type)}
				{@const info = TYPE_INFO[type]}
				<button
					type="button"
					class="kind-card"
					class:kind-on={typeFilter === type}
					aria-pressed={typeFilter === type}
					onclick={() => (typeFilter = typeFilter === type ? '' : type)}
				>
					<div class="flex items-start justify-between gap-2">
						{@render typeIcon(type)}
						<span class="kpi-num text-2xl" class:text-muted-foreground={countsByType[type] === 0}>{countsByType[type]}</span>
					</div>
					<p class="mt-3 text-sm font-semibold text-foreground">{info.label}</p>
					<p class="mt-0.5 text-xs leading-snug text-muted-foreground">{info.meaning}</p>
				</button>
			{/each}
		</section>

		{#if canManage && rules.length === 0 && !rulesLoading}
			<div class="notice">
				<Info class="h-4 w-4 shrink-0 text-info" />
				<p>
					No product is being watched yet, so no stock alerts can appear.
					<a href="/alerts?view=thresholds" class="font-medium text-primary hover:underline">Set up your first rule</a>
					to start getting low-stock, expiry and overstock alerts.
				</p>
			</div>
		{/if}

		<DataGrid
			caption="Stock alerts"
			rows={visibleAlerts}
			columns={alertColumns}
			getRowKey={(a) => a.ID}
			{loading}
			searchPlaceholder="Search by product or message…"
			exportFilename="stock-alerts"
			itemLabel="alerts"
			onRefresh={loadAlerts}
			onRowClick={(a) => {
				detailId = a.ID;
				detailSubtitle = a.Product?.Name ?? `Alert #${a.ID}`;
				detailOpen = true;
			}}
		>
			{#snippet toolbarLeft()}
				<label class="flex items-center gap-2 text-xs text-muted-foreground">
					Show
					<select
						bind:value={statusFilter}
						onchange={loadAlerts}
						class="glass-input h-8.5 px-2 text-xs text-foreground"
						aria-label="Which alerts to show"
					>
						<option value="ACTIVE">Open alerts</option>
						<option value="RESOLVED">Resolved alerts</option>
						<option value="">All alerts</option>
					</select>
				</label>
				{#if typeFilter}
					<button type="button" class="chip" onclick={() => (typeFilter = '')}>
						{TYPE_INFO[typeFilter].label} <X class="h-3 w-3" />
					</button>
				{/if}
			{/snippet}

			{#snippet cell({ row: alert, column })}
				{@const info = infoFor(alert.Type)}
				{#if column.key === 'type'}
					<div class="flex items-center gap-3">
						{@render typeIcon(alert.Type)}
						<div class="min-w-0">
							<p class="font-semibold text-foreground">{info.label}</p>
							<p class="max-w-md truncate text-xs text-muted-foreground">{alert.Message}</p>
						</div>
					</div>
				{:else if column.key === 'product'}
					<span class="font-medium text-foreground">{alert.Product?.Name ?? `Product #${alert.ProductID}`}</span>
				{:else if column.key === 'when'}
					<span class="text-sm text-muted-foreground"><TimeAgo date={alert.TriggeredAt} /></span>
				{:else if column.key === 'status'}
					{#if alert.Status === 'ACTIVE'}
						<span class="badge-warning">Open</span>
					{:else}
						<span class="badge-success"><CheckCircle2 class="h-3 w-3" /> Resolved</span>
					{/if}
				{:else if column.key === 'actions'}
					<div class="flex justify-end gap-1.5" role="presentation" onclick={(e) => e.stopPropagation()}>
						{#if alert.Status === 'ACTIVE'}
							<a href={info.action.href(alert)} class="act-link">{info.action.label} <ArrowRight class="h-3 w-3" /></a>
							{#if canManage}
								<Button size="sm" variant="ghost" class="h-8 px-2.5 text-xs" onclick={() => resolveAlert(alert.ID)}>
									Mark resolved
								</Button>
							{/if}
						{/if}
					</div>
				{/if}
			{/snippet}

			{#snippet empty()}
				<EmptyState
					icon={Bell}
					illustration="alerts"
					title={statusFilter === 'ACTIVE' ? 'All clear' : 'No alerts here'}
					description={statusFilter === 'ACTIVE'
						? 'Nothing needs your attention right now. New alerts appear here the moment stock crosses a rule.'
						: 'Try showing a different set of alerts.'}
				/>
			{/snippet}
		</DataGrid>
	{:else if view === 'thresholds'}
		<div class="grid items-start gap-5 lg:grid-cols-5">
			<!-- Rule builder -->
			<section class="panel overflow-hidden lg:col-span-3" aria-label="Alert rule">
				<div class="panel-header">
					<div>
						<h2 class="section-title">{ruleForm.productId ? 'Alert rule' : 'Create an alert rule'}</h2>
						<p class="text-sm text-muted-foreground">Leave a level empty to switch that check off.</p>
					</div>
					{#if ruleForm.productId}
						<Button variant="ghost" class="h-8 text-xs" onclick={resetRuleForm}>Cancel</Button>
					{/if}
				</div>
				<div class="space-y-4 p-5">
					<div>
						<p class="field-label">Product to watch</p>
						<ProductSelector
							bind:value={ruleForm.productId}
							placeholder="Search by name or SKU…"
							className="h-11 w-full"
							onSelect={(p) => void editRule(p.ID, p)}
						/>
					</div>

					{#if ruleForm.productId && ruleLoaded}
						<div class="space-y-2.5">
							{@render levelField('lvl-low', 'Running low', 'Alert when stock drops to this amount or less.', ruleForm.low, (v) => (ruleForm.low = v), 'units', TrendingDown, 'warning')}
							{@render levelField('lvl-over', 'Too much stock', 'Alert when stock reaches this amount or more.', ruleForm.over, (v) => (ruleForm.over = v), 'units', TrendingUp, 'info')}
							{@render levelField('lvl-exp', 'Expiring soon', 'Alert when a batch is this close to its expiry date.', ruleForm.expiry, (v) => (ruleForm.expiry = v), 'days', CalendarClock, 'warning')}
						</div>

						<div class="summary" aria-live="polite">
							<p class="overline mb-1.5">In plain words</p>
							{#if ruleIsEmpty}
								<p class="text-sm text-muted-foreground">
									Fill in at least one level above so Quantify knows when
									{ruleProduct?.Name ?? 'this product'} needs your attention.
								</p>
							{:else}
								<p class="text-sm text-foreground">
									Quantify will alert you when <strong>{ruleProduct?.Name ?? 'this product'}</strong>
									{#if lowN}falls to <strong>{lowN} units</strong>{/if}{#if lowN && (overN || expiryN)}{overN && expiryN ? ', ' : ' or '}{/if}{#if overN}climbs to <strong>{overN} units</strong>{/if}{#if overN && expiryN}, or {/if}{#if expiryN}has a batch within <strong>{expiryN} days</strong> of expiry{/if}.
									It also alerts you whenever it sells out.
								</p>
							{/if}
						</div>

						<div class="flex flex-wrap items-center justify-between gap-3 border-t border-border/70 pt-4">
							<p class="text-xs" class:text-warning={!!ruleError} class:text-muted-foreground={!ruleError}>
								{ruleError || 'Rules are checked automatically after every stock change.'}
							</p>
							<Button class="btn-soothe h-10 min-w-36 gap-2" disabled={!!ruleError || ruleSaving || ruleIsEmpty} onclick={saveRule}>
								{#if ruleSaving}<Loader2 class="h-4 w-4 animate-spin" />{/if}
								Save rule
							</Button>
						</div>
					{:else if ruleForm.productId}
						<div class="space-y-2.5">{#each [0, 1, 2] as i (i)}<div class="skeleton h-16"></div>{/each}</div>
					{:else}
						<div class="how">
							{#each [['1', 'Pick a product', 'Choose anything you stock.'], ['2', 'Set your levels', 'Low, high and expiry warnings, in units or days.'], ['3', 'Get alerted', 'Quantify watches it and tells the right people.']] as [n, title, text] (n)}
								<div class="how-step">
									<span class="how-n">{n}</span>
									<div>
										<p class="text-sm font-semibold text-foreground">{title}</p>
										<p class="text-xs text-muted-foreground">{text}</p>
									</div>
								</div>
							{/each}
						</div>
					{/if}
				</div>
			</section>

			<!-- Existing rules -->
			<section class="panel overflow-hidden lg:col-span-2" aria-label="Products being watched">
				<div class="panel-header">
					<div>
						<h2 class="section-title">Products being watched</h2>
						<p class="text-sm text-muted-foreground">{rules.length} {rules.length === 1 ? 'rule' : 'rules'}</p>
					</div>
				</div>
				{#if rulesLoading && rules.length === 0}
					<div class="space-y-2 p-4">{#each [0, 1, 2] as i (i)}<div class="skeleton h-14"></div>{/each}</div>
				{:else if rules.length === 0}
					<EmptyState icon={SlidersHorizontal} illustration="alerts" title="No rules yet" description="Products you set up appear here so you can review and change them." />
				{:else}
					<ul class="custom-scrollbar max-h-[34rem] overflow-y-auto">
						{#each rules as rule (rule.ProductID)}
							<li class="rule" class:rule-on={ruleForm.productId === String(rule.ProductID)}>
								<div class="min-w-0 flex-1">
									<p class="truncate text-sm font-semibold text-foreground">{rule.Product?.Name ?? `Product #${rule.ProductID}`}</p>
									<div class="mt-1 flex flex-wrap gap-1">
										{#if rule.LowStockLevel}<span class="pill">Low ≤ {rule.LowStockLevel}</span>{/if}
										{#if rule.OverStockLevel}<span class="pill">High ≥ {rule.OverStockLevel}</span>{/if}
										{#if rule.ExpiryAlertDays}<span class="pill">Expiry {rule.ExpiryAlertDays}d</span>{/if}
										{#if !rule.LowStockLevel && !rule.OverStockLevel && !rule.ExpiryAlertDays}<span class="pill">Out of stock only</span>{/if}
									</div>
								</div>
								<Button size="sm" variant="ghost" class="h-8 w-8 p-0" aria-label="Edit rule for {rule.Product?.Name}" onclick={() => editRule(rule.ProductID, rule.Product)}>
									<Pencil class="h-4 w-4" />
								</Button>
								<Button size="sm" variant="ghost" class="h-8 w-8 p-0 text-danger hover:bg-danger/10 hover:text-danger" aria-label="Stop watching {rule.Product?.Name}" onclick={() => removeRule(rule)}>
									<Trash2 class="h-4 w-4" />
								</Button>
							</li>
						{/each}
					</ul>
				{/if}
			</section>
		</div>
	{:else}
		<!-- Routing -->
		<section class="panel overflow-hidden" aria-label="Who gets which alert">
			<div class="panel-header">
				<div>
					<h2 class="section-title">Who gets which alert</h2>
					<p class="text-sm text-muted-foreground">Everyone in a role listed under an alert gets it in their notification inbox.</p>
				</div>
			</div>
			{#if subsForbidden}
				<div class="notice m-5">
					<Info class="h-4 w-4 shrink-0 text-info" />
					<p>Only administrators can change who receives alerts. Ask an admin to update these.</p>
				</div>
			{:else}
				<div class="grid gap-px bg-border/60 sm:grid-cols-2">
					{#each ALERT_TYPES as type (type)}
						{@const info = TYPE_INFO[type]}
						<div class="route-card">
							<div class="flex items-center gap-3">
								{@render typeIcon(type)}
								<div>
									<p class="text-sm font-semibold text-foreground">{info.label}</p>
									<p class="text-xs text-muted-foreground">{info.meaning}</p>
								</div>
							</div>
							<div class="mt-3 flex flex-wrap items-center gap-1.5">
								{#if subsLoading}
									<span class="skeleton h-7 w-24"></span>
								{:else if subsByType[type].length === 0}
									<span class="text-xs text-warning">Nobody is notified yet</span>
								{/if}
								{#each subsByType[type] as sub (sub.ID || sub.id)}
									<span class="role-chip">
										{subRole(sub)}
										<button type="button" aria-label="Stop sending {info.label} alerts to {subRole(sub)}" onclick={() => removeRole(sub)}>
											<X class="h-3 w-3" />
										</button>
									</span>
								{/each}
								{#if addingFor === type}
									<span class="flex items-center gap-1">
										<select bind:value={newRole} class="glass-input h-7 px-2 text-xs" aria-label="Role to notify">
											<option value="">Choose role…</option>
											{#each availableRoles.filter((r) => !subsByType[type].some((s) => subRole(s) === r.Name)) as role (role.ID)}
												<option value={role.Name}>{role.Name}</option>
											{/each}
										</select>
										<Button size="sm" class="btn-soothe h-7 px-2.5 text-xs" disabled={!newRole} onclick={() => addRole(type)}>Add</Button>
										<Button size="sm" variant="ghost" class="h-7 px-2 text-xs" onclick={() => (addingFor = null)}>Cancel</Button>
									</span>
								{:else}
									<button type="button" class="add-chip" onclick={() => { addingFor = type; newRole = ''; }}>
										<Plus class="h-3 w-3" /> Add role
									</button>
								{/if}
							</div>
						</div>
					{/each}
				</div>
			{/if}
		</section>

		{#if canManageUserPrefs}
			<section class="panel overflow-hidden" aria-label="Personal delivery">
				<div class="panel-header">
					<div>
						<h2 class="section-title">How a person is contacted</h2>
						<p class="text-sm text-muted-foreground">Alerts always reach the inbox. Choose if a person also gets them by email or SMS.</p>
					</div>
				</div>
				<div class="grid gap-4 p-5 md:grid-cols-2">
					<div class="space-y-3">
						<div>
							<p class="field-label">Team member</p>
							<UserSelector bind:value={userPrefs.userId} placeholder="Choose a person…" className="w-full" />
						</div>
						<label class="toggle-row">
							<Mail class="h-4 w-4 text-muted-foreground" />
							<span class="flex-1 text-sm text-foreground">Also send by email</span>
							<input type="checkbox" class="size-4 accent-primary" bind:checked={userPrefs.email} />
						</label>
						<label class="toggle-row">
							<MessageSquare class="h-4 w-4 text-muted-foreground" />
							<span class="flex-1 text-sm text-foreground">Also send by SMS</span>
							<input type="checkbox" class="size-4 accent-primary" bind:checked={userPrefs.sms} />
						</label>
					</div>
					<div class="space-y-3">
						<div>
							<label for="pref-email" class="field-label">Email address <span class="font-normal text-muted-foreground">(optional)</span></label>
							<Input id="pref-email" type="email" placeholder="Uses their account email if empty" bind:value={userPrefs.emailAddress} class="h-10" disabled={!userPrefs.email} />
						</div>
						<div>
							<label for="pref-phone" class="field-label">Mobile number <span class="font-normal text-muted-foreground">(optional)</span></label>
							<Input id="pref-phone" type="tel" placeholder="+880 1700-000000" bind:value={userPrefs.phone} class="num-mono h-10" disabled={!userPrefs.sms} />
						</div>
						<div class="flex justify-end pt-1">
							<Button class="btn-soothe h-10 gap-2" disabled={!userPrefs.userId || prefsSaving} onclick={saveUserPrefs}>
								{#if prefsSaving}<Loader2 class="h-4 w-4 animate-spin" />{/if}
								Save preferences
							</Button>
						</div>
					</div>
				</div>
			</section>
		{/if}
	{/if}
</div>

<DetailsModal
	bind:open={detailOpen}
	resourceId={detailId}
	endpoint="/alerts"
	title="Alert details"
	subtitle={detailSubtitle}
	buildSections={buildAlertSections}
/>

<style>
	.type-icon {
		display: grid;
		place-items: center;
		width: 2.25rem;
		height: 2.25rem;
		flex: none;
		border-radius: var(--radius-md);
	}
	.tone-danger {
		color: hsl(var(--danger));
		background: hsl(var(--danger) / 0.1);
	}
	.tone-warning {
		color: hsl(var(--warning));
		background: hsl(var(--warning) / 0.12);
	}
	.tone-info {
		color: hsl(var(--info));
		background: hsl(var(--info) / 0.1);
	}
	.kind-card {
		padding: 1rem;
		border-radius: var(--radius-lg);
		text-align: left;
		background: hsl(var(--card));
		box-shadow: var(--shadow-xs), inset 0 0 0 1px hsl(var(--border));
		transition: box-shadow 160ms ease-out, transform 160ms ease-out;
	}
	.kind-card:hover {
		box-shadow: var(--shadow-sm), inset 0 0 0 1px hsl(var(--primary) / 0.35);
	}
	.kind-on {
		box-shadow: var(--shadow-sm), inset 0 0 0 2px hsl(var(--primary));
	}
	.notice {
		display: flex;
		align-items: flex-start;
		gap: 0.75rem;
		padding: 0.875rem 1rem;
		border-radius: var(--radius-md);
		font-size: 0.875rem;
		color: hsl(var(--foreground));
		background: hsl(var(--info) / 0.07);
		box-shadow: inset 0 0 0 1px hsl(var(--info) / 0.25);
	}
	.chip {
		display: inline-flex;
		align-items: center;
		gap: 0.375rem;
		height: 1.75rem;
		padding: 0 0.625rem;
		border-radius: 999px;
		font-size: 0.75rem;
		font-weight: 500;
		color: hsl(var(--primary));
		background: hsl(var(--primary) / 0.1);
	}
	.act-link {
		display: inline-flex;
		align-items: center;
		gap: 0.25rem;
		height: 2rem;
		padding: 0 0.625rem;
		border-radius: var(--radius-sm);
		font-size: 0.75rem;
		font-weight: 600;
		color: hsl(var(--primary));
	}
	.act-link:hover {
		background: hsl(var(--primary) / 0.08);
	}
	.level {
		display: flex;
		align-items: center;
		gap: 0.875rem;
		padding: 0.75rem 0.875rem;
		border-radius: var(--radius-md);
		box-shadow: inset 0 0 0 1px hsl(var(--border));
	}
	.level:focus-within {
		box-shadow: inset 0 0 0 1px hsl(var(--ring)), 0 0 0 3px hsl(var(--ring) / 0.12);
	}
	.level-input {
		display: flex;
		align-items: center;
		gap: 0.375rem;
		height: 2.5rem;
		padding: 0 0.625rem;
		border-radius: var(--radius-sm);
		background: hsl(var(--muted) / 0.6);
	}
	.level-input input {
		width: 4.5rem;
		background: transparent;
		text-align: right;
		font-size: 1rem;
		font-weight: 600;
		color: hsl(var(--foreground));
		outline: none;
		appearance: textfield;
		-moz-appearance: textfield;
	}
	.level-input input::-webkit-outer-spin-button,
	.level-input input::-webkit-inner-spin-button {
		-webkit-appearance: none;
	}
	.level-input input::placeholder {
		color: hsl(var(--muted-foreground) / 0.7);
		font-weight: 500;
	}
	.level-input span {
		font-size: 0.75rem;
		color: hsl(var(--muted-foreground));
	}
	.summary {
		padding: 0.875rem 1rem;
		border-radius: var(--radius-md);
		background: hsl(var(--primary) / 0.05);
		box-shadow: inset 0 0 0 1px hsl(var(--primary) / 0.15);
	}
	.how {
		display: grid;
		gap: 0.625rem;
	}
	.how-step {
		display: flex;
		align-items: center;
		gap: 0.75rem;
		padding: 0.75rem;
		border-radius: var(--radius-md);
		background: hsl(var(--muted) / 0.4);
	}
	.how-n {
		display: grid;
		place-items: center;
		width: 1.75rem;
		height: 1.75rem;
		flex: none;
		border-radius: 999px;
		font-size: 0.8125rem;
		font-weight: 700;
		color: hsl(var(--primary));
		background: hsl(var(--primary) / 0.12);
	}
	.rule {
		display: flex;
		align-items: center;
		gap: 0.25rem;
		padding: 0.75rem 1rem 0.75rem 1.25rem;
		border-bottom: 1px solid hsl(var(--border) / 0.5);
	}
	.rule-on {
		background: hsl(var(--primary) / 0.05);
		box-shadow: inset 3px 0 0 hsl(var(--primary));
	}
	.pill {
		padding: 0.125rem 0.5rem;
		border-radius: 999px;
		font-size: 0.6875rem;
		font-weight: 500;
		color: hsl(var(--muted-foreground));
		background: hsl(var(--muted));
	}
	.route-card {
		padding: 1.25rem;
		background: hsl(var(--card));
	}
	.role-chip {
		display: inline-flex;
		align-items: center;
		gap: 0.25rem;
		height: 1.75rem;
		padding: 0 0.375rem 0 0.625rem;
		border-radius: 999px;
		font-size: 0.75rem;
		font-weight: 500;
		color: hsl(var(--foreground));
		background: hsl(var(--muted));
	}
	.role-chip button {
		display: grid;
		place-items: center;
		width: 1.125rem;
		height: 1.125rem;
		border-radius: 999px;
		color: hsl(var(--muted-foreground));
	}
	.role-chip button:hover {
		background: hsl(var(--danger) / 0.12);
		color: hsl(var(--danger));
	}
	.add-chip {
		display: inline-flex;
		align-items: center;
		gap: 0.25rem;
		height: 1.75rem;
		padding: 0 0.625rem;
		border-radius: 999px;
		font-size: 0.75rem;
		font-weight: 500;
		color: hsl(var(--primary));
		box-shadow: inset 0 0 0 1px hsl(var(--primary) / 0.35);
		border-style: dashed;
	}
	.add-chip:hover {
		background: hsl(var(--primary) / 0.06);
	}
	.toggle-row {
		display: flex;
		align-items: center;
		gap: 0.75rem;
		height: 2.75rem;
		padding: 0 0.875rem;
		border-radius: var(--radius-md);
		box-shadow: inset 0 0 0 1px hsl(var(--border));
		cursor: pointer;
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
	button:focus-visible,
	a:focus-visible {
		outline: 2px solid hsl(var(--ring));
		outline-offset: 2px;
	}
	@media (prefers-reduced-motion: reduce) {
		.skeleton {
			animation: none;
		}
		.kind-card {
			transition: none;
		}
	}
</style>
