<script lang="ts">
	import { onMount } from 'svelte';
	import { page } from '$app/stores';
	import { Input } from '$lib/components/ui/input';
	import { Button } from '$lib/components/ui/button';
	import {
		UserPlus,
		Star,
		Gift,
		Edit,
		Trash2,
		Users,
		Mail,
		Phone,
		Crown,
		Award,
		Gem,
		RefreshCw,
		Edit2,
		Loader2,
		Sparkles,
		ArrowUpRight,
		Coins,
		CalendarDays
	} from 'lucide-svelte';
	import { toast } from 'svelte-sonner';
	import FormDrawer from '$lib/components/ui/form-drawer.svelte';
	import WorkspaceHeader from '$lib/components/layout/WorkspaceHeader.svelte';
	import { DataGrid, type DataGridColumn, type DataGridSort } from '$lib/components/ui/data-grid';
	import { crmApi } from '$lib/api/resources';
	import type { UserSummary } from '$lib/types';
	import { auth } from '$lib/stores/auth';
	import { settings } from '$lib/stores/settings';
	import { formatCurrency } from '$lib/utils';
	import { goto } from '$app/navigation';

	$effect(() => {
		if (!auth.hasPermission('customers.read')) {
			toast.error('Access Denied', {
				description: 'You do not have permission to view customers.'
			});
			goto('/');
		}
	});

	// Sections live in the sidebar sub-menu as /crm?view=…
	type CrmView = 'customers' | 'loyalty';
	const view = $derived.by<CrmView>(() =>
		$page.url.searchParams.get('view') === 'loyalty' && auth.hasPermission('loyalty.read')
			? 'loyalty'
			: 'customers'
	);

	// ── Tiers ────────────────────────────────────────────────────────────
	const TIERS = ['Bronze', 'Silver', 'Gold', 'Platinum'] as const;
	type Tier = (typeof TIERS)[number];
	const tierIcon = { Bronze: Award, Silver: Star, Gold: Crown, Platinum: Gem } as const;
	const tierBadge = {
		Bronze: 'badge-neutral',
		Silver: 'badge-info',
		Gold: 'badge-warning',
		Platinum: 'badge-lavender'
	} as const;
	const tierOf = (c: UserSummary | null): Tier => {
		const tier = c?.loyalty?.Tier as Tier | undefined;
		return tier && TIERS.includes(tier) ? tier : 'Bronze';
	};
	const thresholds = $derived<Record<Tier, number>>({
		Bronze: 0,
		Silver: Number($settings.loyalty_tier_silver) || 500,
		Gold: Number($settings.loyalty_tier_gold) || 2500,
		Platinum: Number($settings.loyalty_tier_platinum) || 10000
	});
	function nextTier(points: number) {
		const idx = TIERS.findIndex((t) => points < thresholds[t]);
		if (idx === -1) return null;
		const next = TIERS[idx];
		const floor = thresholds[TIERS[idx - 1]] ?? 0;
		return {
			tier: next,
			needed: thresholds[next] - points,
			progress: Math.min(1, Math.max(0, (points - floor) / (thresholds[next] - floor)))
		};
	}
	// formatCurrency reads a non-reactive config; depending on $settings here
	// re-renders amounts once the shop's currency has loaded.
	const money = $derived.by(() => {
		void $settings.currency_code;
		return (n: number) => formatCurrency(n);
	});
	const earnRate = $derived(Number($settings.loyalty_points_earning_rate) || 0);
	const redeemRate = $derived(Number($settings.loyalty_points_redemption_rate) || 0.01);

	const customerName = (c: UserSummary) =>
		`${c.FirstName || ''} ${c.LastName || ''}`.trim() || c.Username;
	const initials = (c: UserSummary) =>
		customerName(c)
			.split(/\s+/)
			.map((p) => p[0])
			.slice(0, 2)
			.join('')
			.toUpperCase();
	const fmtDate = (v?: string) =>
		v ? new Date(v).toLocaleDateString(undefined, { day: 'numeric', month: 'short', year: 'numeric' }) : '—';

	// ── Customers ────────────────────────────────────────────────────────
	let customers = $state<UserSummary[]>([]);
	let selectedCustomer = $state<UserSummary | null>(null);
	let searchTerm = $state('');
	let loading = $state(true);
	let columnFilters = $state<Record<string, string>>({});
	let sortState = $state<DataGridSort>({ key: 'createdAt', direction: 'descending' });
	let pagination = $state({ currentPage: 1, totalPages: 1, totalItems: 0, itemsPerPage: 10 });

	const columns: DataGridColumn<UserSummary>[] = [
		{ key: 'name', label: 'Customer', type: 'text', hideable: false, accessor: customerName },
		{ key: 'phone', label: 'Contact', type: 'text', accessor: (c) => c.PhoneNumber || '—' },
		{
			key: 'tier',
			label: 'Loyalty Tier',
			type: 'text',
			filterType: 'select',
			filterOptions: TIERS.map((t) => ({ label: t, value: t })),
			accessor: (c) => tierOf(c)
		},
		{
			key: 'points',
			label: 'Points',
			type: 'number',
			filterable: false,
			accessor: (c) => c.loyalty?.Points || 0
		},
		{ key: 'actions', label: '', align: 'right', sortable: false, filterable: false, hideable: false }
	];

	const fetchCustomers = async () => {
		loading = true;
		try {
			const params: Record<string, unknown> = {
				page: pagination.currentPage,
				limit: pagination.itemsPerPage
			};
			if (searchTerm.trim()) params.q = searchTerm.trim();
			if (columnFilters.name?.trim()) params.name = columnFilters.name.trim();
			if (columnFilters.phone?.trim()) params.phone = columnFilters.phone.trim();
			if (columnFilters.tier) params.tier = columnFilters.tier;
			if (sortState) {
				params.sortBy = sortState.key;
				params.sortDir = sortState.direction === 'ascending' ? 'asc' : 'desc';
			}
			const response = await crmApi.listCustomers(params);
			customers = response.users || [];
			pagination.totalItems = response.totalItems ?? customers.length;
			pagination.totalPages = response.totalPages ?? 1;
			if (selectedCustomer) {
				selectedCustomer = customers.find((c) => c.ID === selectedCustomer?.ID) ?? selectedCustomer;
			}
		} catch (error) {
			console.error('Failed to fetch customers', error);
			toast.error('Failed to load customers');
		} finally {
			loading = false;
		}
	};

	// ── Tier statistics (KPI strip + loyalty view) ──────────────────────
	let tierCounts = $state<Record<Tier, number> | null>(null);
	let topMembers = $state<UserSummary[]>([]);
	let statsLoading = $state(false);
	const totalCustomers = $derived(tierCounts ? TIERS.reduce((s, t) => s + tierCounts![t], 0) : 0);

	async function loadStats() {
		statsLoading = true;
		try {
			const counts = await Promise.all(
				TIERS.map((tier) =>
					crmApi.listCustomers({ tier, page: 1, limit: 1 }).then((r) => r.totalItems ?? 0)
				)
			);
			tierCounts = Object.fromEntries(TIERS.map((t, i) => [t, counts[i]])) as Record<Tier, number>;
			const top = await crmApi.listCustomers({ page: 1, limit: 5, sortBy: 'points', sortDir: 'desc' });
			topMembers = top.users || [];
		} catch (error) {
			console.error('Failed to load loyalty stats', error);
		} finally {
			statsLoading = false;
		}
	}

	const refreshAll = () => {
		void fetchCustomers();
		void loadStats();
	};

	// ── Customer form ────────────────────────────────────────────────────
	let isModalOpen = $state(false);
	let editingCustomer = $state<UserSummary | null>(null);
	let savingCustomer = $state(false);
	let customerForm = $state({ name: '', email: '', phone: '' });

	const openModal = (customer: UserSummary | null = null) => {
		editingCustomer = customer;
		customerForm.name = customer ? customerName(customer) : '';
		customerForm.email = customer?.Email || '';
		customerForm.phone = customer?.PhoneNumber || '';
		isModalOpen = true;
	};

	const saveCustomer = async (e?: SubmitEvent) => {
		e?.preventDefault();
		if (!customerForm.name.trim()) {
			toast.warning('Customer name is required');
			return;
		}
		const nameParts = customerForm.name.trim().split(' ');
		const payload = {
			username: customerForm.email || customerForm.phone,
			email: customerForm.email,
			firstName: nameParts[0] || '',
			lastName: nameParts.slice(1).join(' ') || '',
			phoneNumber: customerForm.phone,
			role: 'Customer'
		};
		savingCustomer = true;
		try {
			if (editingCustomer) {
				await crmApi.updateCustomer(editingCustomer.ID, payload);
				toast.success('Customer updated');
			} else {
				await crmApi.createCustomer(payload);
				toast.success('Customer created');
			}
			isModalOpen = false;
			refreshAll();
		} catch (error) {
			console.error('Failed to save customer', error);
			toast.error('Failed to save customer');
		} finally {
			savingCustomer = false;
		}
	};

	const deleteCustomer = async (customer: UserSummary) => {
		if (!window.confirm(`Delete ${customerName(customer)}? This cannot be undone.`)) return;
		try {
			await crmApi.deleteCustomer(customer.ID);
			toast.success('Customer deleted');
			if (selectedCustomer?.ID === customer.ID) selectedCustomer = null;
			refreshAll();
		} catch (error) {
			console.error('Failed to delete customer', error);
			toast.error('Failed to delete customer');
		}
	};

	// ── Points ───────────────────────────────────────────────────────────
	let pointsToAdd = $state<number | null>(null);
	let pointsToRedeem = $state<number | null>(null);
	let pointsBusy = $state(false);

	async function changePoints(kind: 'add' | 'redeem') {
		const amount = Number(kind === 'add' ? pointsToAdd : pointsToRedeem) || 0;
		if (!selectedCustomer || amount <= 0) return;
		pointsBusy = true;
		try {
			const account =
				kind === 'add'
					? await crmApi.addPoints(selectedCustomer.ID, amount)
					: await crmApi.redeemPoints(selectedCustomer.ID, amount);
			selectedCustomer = { ...selectedCustomer, loyalty: account };
			toast.success(kind === 'add' ? `${amount} points added` : `${amount} points redeemed`);
			if (kind === 'add') pointsToAdd = null;
			else pointsToRedeem = null;
			refreshAll();
		} catch (error: any) {
			toast.error(
				error?.response?.data?.message ||
					error?.response?.data?.error ||
					(kind === 'add' ? 'Failed to add points' : 'Failed to redeem points')
			);
		} finally {
			pointsBusy = false;
		}
	}
	const redeemTooMany = $derived(
		!!selectedCustomer && (Number(pointsToRedeem) || 0) > (selectedCustomer.loyalty?.Points || 0)
	);

	onMount(refreshAll);
</script>

{#snippet tierBadgeEl(tier: Tier)}
	{@const Icon = tierIcon[tier]}
	<span class={tierBadge[tier]}><Icon class="h-3 w-3" />{tier}</span>
{/snippet}

{#snippet kpi(label: string, value: string, sub: string, icon: any, tone = '')}
	{@const Icon = icon}
	<div class="kpi">
		<span class="kpi-icon {tone}"><Icon class="h-4 w-4" /></span>
		<div class="min-w-0">
			<p class="overline">{label}</p>
			<p class="kpi-num mt-1 text-2xl text-foreground">{value}</p>
			<p class="mt-0.5 truncate text-xs text-muted-foreground">{sub}</p>
		</div>
	</div>
{/snippet}

<div class="mx-auto w-full max-w-7xl space-y-6 px-4 py-8 sm:px-6 lg:px-8 lg:py-10">
	<WorkspaceHeader
		workspace="CRM & Loyalty"
		workspaceHref="/crm"
		section={view === 'loyalty' ? 'Loyalty Program' : 'Customers'}
		description={view === 'loyalty'
			? 'How your tiers are set up, how points are earned and spent, and who your most loyal customers are.'
			: 'Every customer profile, contact and loyalty balance in one place.'}
		icon={view === 'loyalty' ? Crown : Users}
	>
		{#snippet actions()}
			<Button variant="outline" class="h-10 gap-1.5" onclick={refreshAll} disabled={loading || statsLoading}>
				<RefreshCw class="h-4 w-4 {loading || statsLoading ? 'animate-spin' : ''}" /> Refresh
			</Button>
			{#if view === 'customers'}
				<Button onclick={() => openModal()} class="btn-soothe h-10 gap-1.5">
					<UserPlus class="h-4 w-4" /> Add customer
				</Button>
			{/if}
		{/snippet}
	</WorkspaceHeader>

	<!-- KPI strip -->
	<section class="panel grid grid-cols-2 divide-border/60 overflow-hidden lg:grid-cols-4 lg:divide-x" aria-label="Customer summary">
		{@render kpi('Customers', tierCounts ? totalCustomers.toLocaleString() : '—', 'All active profiles', Users)}
		{@render kpi('Gold & Platinum', tierCounts ? (tierCounts.Gold + tierCounts.Platinum).toLocaleString() : '—', 'Your most valuable members', Crown, 'tone-warning')}
		{@render kpi('Earning rate', `${earnRate} pt`, `per ${$settings.currency_symbol || '৳'}1 spent`, Sparkles, 'tone-success')}
		{@render kpi('Point value', money(redeemRate * 1000), 'per 1,000 points redeemed', Coins, 'tone-info')}
	</section>

	{#if view === 'customers'}
		<div class="grid grid-cols-1 items-start gap-5 lg:grid-cols-3">
			<div class="lg:col-span-2" data-animate="fade-up">
				<DataGrid
					caption="Customers"
					rows={customers}
					{columns}
					getRowKey={(c) => c.ID}
					{loading}
					serverSide
					bind:page={pagination.currentPage}
					bind:pageSize={pagination.itemsPerPage}
					totalItems={pagination.totalItems}
					bind:searchValue={searchTerm}
					searchPlaceholder="Search by name, email or phone…"
					exportFilename="customers"
					itemLabel="customers"
					onPageChange={(p) => {
						pagination.currentPage = p;
						void fetchCustomers();
					}}
					onPageSizeChange={(s) => {
						pagination.itemsPerPage = s;
						pagination.currentPage = 1;
						void fetchCustomers();
					}}
					onSearchChange={(q) => {
						searchTerm = q;
						pagination.currentPage = 1;
						void fetchCustomers();
					}}
					onFilterChange={(f) => {
						columnFilters = f;
						pagination.currentPage = 1;
						void fetchCustomers();
					}}
					onSortChange={(s) => {
						sortState = s;
						pagination.currentPage = 1;
						void fetchCustomers();
					}}
					onRefresh={() => void fetchCustomers()}
					onRowClick={(customer) => (selectedCustomer = customer)}
					rowClass={(customer) =>
						selectedCustomer?.ID === customer.ID
							? 'bg-primary/5 shadow-[inset_3px_0_0_0_hsl(var(--primary))]'
							: ''}
					emptyTitle="No customers yet"
					emptyDescription="Add your first customer, or they are created automatically from POS sales."
				>
					{#snippet cell({ row: customer, column })}
						{#if column.key === 'name'}
							<div class="flex items-center gap-3">
								<span class="avatar">{initials(customer)}</span>
								<div class="min-w-0">
									<div class="truncate font-medium text-foreground">{customerName(customer)}</div>
									<div class="truncate text-xs text-muted-foreground">{customer.Email || '—'}</div>
								</div>
							</div>
						{:else if column.key === 'phone'}
							<span class="num-mono text-sm text-muted-foreground">{customer.PhoneNumber || '—'}</span>
						{:else if column.key === 'tier'}
							{@render tierBadgeEl(tierOf(customer))}
						{:else if column.key === 'points'}
							<span class="num-mono font-semibold text-foreground">
								{(customer.loyalty?.Points || 0).toLocaleString()}
							</span>
						{:else if column.key === 'actions'}
							<div class="flex justify-end gap-1" role="presentation" onclick={(e) => e.stopPropagation()}>
								<Button size="sm" variant="ghost" class="h-8 w-8 p-0 text-muted-foreground hover:text-foreground" aria-label="Edit {customerName(customer)}" onclick={() => openModal(customer)}>
									<Edit class="h-4 w-4" />
								</Button>
								<Button size="sm" variant="ghost" class="h-8 w-8 p-0 text-danger hover:bg-danger/10 hover:text-danger" aria-label="Delete {customerName(customer)}" onclick={() => deleteCustomer(customer)}>
									<Trash2 class="h-4 w-4" />
								</Button>
							</div>
						{/if}
					{/snippet}
				</DataGrid>
			</div>

			<!-- Customer profile -->
			<aside class="lg:sticky lg:top-24" data-animate="fade-up" aria-label="Customer profile">
				{#if selectedCustomer}
					{@const tier = tierOf(selectedCustomer)}
					{@const points = selectedCustomer.loyalty?.Points || 0}
					{@const next = nextTier(points)}
					<section class="panel overflow-hidden">
						<div class="profile-head">
							<span class="avatar avatar-lg">{initials(selectedCustomer)}</span>
							<div class="min-w-0 flex-1">
								<h2 class="truncate font-display text-lg font-semibold text-foreground">{customerName(selectedCustomer)}</h2>
								<div class="mt-1">{@render tierBadgeEl(tier)}</div>
							</div>
							<div class="flex gap-1">
								<Button size="sm" variant="ghost" class="h-8 w-8 p-0" aria-label="Edit customer" onclick={() => openModal(selectedCustomer)}>
									<Edit2 class="h-4 w-4" />
								</Button>
								<Button size="sm" variant="ghost" class="h-8 w-8 p-0 text-danger hover:bg-danger/10 hover:text-danger" aria-label="Delete customer" onclick={() => selectedCustomer && deleteCustomer(selectedCustomer)}>
									<Trash2 class="h-4 w-4" />
								</Button>
							</div>
						</div>

						<dl class="space-y-2.5 border-b border-border/60 px-5 py-4 text-sm">
							<div class="flex items-center gap-2.5">
								<Mail class="h-4 w-4 shrink-0 text-muted-foreground" />
								<dt class="sr-only">Email</dt>
								<dd class="truncate text-foreground">{selectedCustomer.Email || '—'}</dd>
							</div>
							<div class="flex items-center gap-2.5">
								<Phone class="h-4 w-4 shrink-0 text-muted-foreground" />
								<dt class="sr-only">Phone</dt>
								<dd class="num-mono truncate text-foreground">{selectedCustomer.PhoneNumber || '—'}</dd>
							</div>
							<div class="flex items-center gap-2.5">
								<CalendarDays class="h-4 w-4 shrink-0 text-muted-foreground" />
								<dt class="sr-only">Customer since</dt>
								<dd class="text-muted-foreground">Customer since {fmtDate(selectedCustomer.CreatedAt)}</dd>
							</div>
						</dl>

						{#if auth.hasPermission('loyalty.read')}
							<div class="px-5 py-5">
								<p class="overline">Loyalty balance</p>
								<p class="kpi-num mt-1 text-4xl text-primary">{points.toLocaleString()}</p>
								<p class="text-xs text-muted-foreground">
									points · worth {money(points * redeemRate)}
								</p>
								{#if next}
									<div class="mt-4">
										<div class="flex justify-between text-xs">
											<span class="text-muted-foreground">Next: <span class="font-medium text-foreground">{next.tier}</span></span>
											<span class="num-mono text-muted-foreground">{next.needed.toLocaleString()} to go</span>
										</div>
										<div class="progress mt-1.5" role="progressbar" aria-valuemin="0" aria-valuemax="100" aria-valuenow={Math.round(next.progress * 100)} aria-label="Progress to {next.tier}">
											<span style="width:{next.progress * 100}%"></span>
										</div>
									</div>
								{:else}
									<p class="mt-3 text-xs font-medium text-success">Top tier reached</p>
								{/if}

								<div class="mt-5 grid grid-cols-2 gap-3">
									<div>
										<label for="crm-add-pts" class="field-label">Add points</label>
										<div class="flex gap-1.5">
											<Input id="crm-add-pts" type="number" min="1" placeholder="0" bind:value={pointsToAdd} class="num-mono h-10" />
											<Button class="btn-soothe h-10 w-10 shrink-0 p-0" aria-label="Add points" disabled={pointsBusy || !(Number(pointsToAdd) > 0)} onclick={() => changePoints('add')}>
												<Gift class="h-4 w-4" />
											</Button>
										</div>
									</div>
									<div>
										<label for="crm-redeem-pts" class="field-label">Redeem points</label>
										<div class="flex gap-1.5">
											<Input id="crm-redeem-pts" type="number" min="1" placeholder="0" bind:value={pointsToRedeem} class="num-mono h-10" />
											<Button variant="outline" class="h-10 shrink-0 px-3 text-sm" disabled={pointsBusy || !(Number(pointsToRedeem) > 0) || redeemTooMany} onclick={() => changePoints('redeem')}>
												Redeem
											</Button>
										</div>
									</div>
								</div>
								{#if redeemTooMany}
									<p class="mt-1.5 text-xs text-warning">Only {points.toLocaleString()} points available.</p>
								{/if}
							</div>
						{/if}
					</section>
				{:else}
					<section class="panel profile-empty">
						<span class="avatar avatar-lg opacity-60"><Users class="h-5 w-5" /></span>
						<p class="mt-3 text-sm font-semibold text-foreground">Select a customer</p>
						<p class="mt-1 text-xs text-muted-foreground">
							Pick anyone in the list to see their profile, tier progress and points.
						</p>
					</section>
				{/if}
			</aside>
		</div>
	{:else}
		<!-- Loyalty program -->
		<div class="grid gap-5 lg:grid-cols-5">
			<section class="panel overflow-hidden lg:col-span-3" data-animate="fade-up">
				<div class="panel-header">
					<div>
						<h2 class="section-title">Tier ladder</h2>
						<p class="text-sm text-muted-foreground">Customers move up automatically as their points balance grows.</p>
					</div>
				</div>
				<ol class="ladder">
					{#each TIERS as tier, i (tier)}
						{@const Icon = tierIcon[tier]}
						{@const count = tierCounts?.[tier] ?? 0}
						<li class="ladder-row">
							<span class="ladder-icon tier-{tier.toLowerCase()}"><Icon class="h-5 w-5" /></span>
							<div class="min-w-0 flex-1">
								<p class="font-semibold text-foreground">{tier}</p>
								<p class="text-xs text-muted-foreground">
									{i === 0 ? 'Every new customer' : `${thresholds[tier].toLocaleString()}+ points`}
								</p>
							</div>
							<div class="w-40 max-w-[40%]">
								<div class="flex justify-between text-xs">
									<span class="num-mono font-semibold text-foreground">{tierCounts ? count.toLocaleString() : '—'}</span>
									<span class="text-muted-foreground">
										{tierCounts && totalCustomers ? Math.round((count / totalCustomers) * 100) : 0}%
									</span>
								</div>
								<div class="progress mt-1.5"><span style="width:{tierCounts && totalCustomers ? (count / totalCustomers) * 100 : 0}%"></span></div>
							</div>
						</li>
					{/each}
				</ol>
				<p class="border-t border-border/60 px-5 py-3 text-xs text-muted-foreground">
					Tier thresholds and point rates are set in Settings → Loyalty.
				</p>
			</section>

			<div class="space-y-5 lg:col-span-2">
				<section class="panel p-5" data-animate="fade-up">
					<h2 class="section-title">Points economy</h2>
					<div class="mt-4 grid grid-cols-2 gap-3">
						<div class="econ">
							<Sparkles class="h-4 w-4 text-success" />
							<p class="kpi-num mt-2 text-xl text-foreground">{earnRate} pt</p>
							<p class="text-xs text-muted-foreground">earned per {$settings.currency_symbol || '৳'}1 spent</p>
						</div>
						<div class="econ">
							<Coins class="h-4 w-4 text-info" />
							<p class="kpi-num mt-2 text-xl text-foreground">{money(redeemRate * 100)}</p>
							<p class="text-xs text-muted-foreground">value of 100 points at checkout</p>
						</div>
					</div>
					<p class="mt-4 text-xs text-muted-foreground">
						A customer spending {money(1000)} earns {(earnRate * 1000).toLocaleString()} points, worth
						{money(earnRate * 1000 * redeemRate)} on a later visit.
					</p>
				</section>

				<section class="panel overflow-hidden" data-animate="fade-up">
					<div class="panel-header">
						<h2 class="section-title">Top members</h2>
						<a href="/crm?view=customers" class="inline-flex items-center gap-1 text-xs font-medium text-primary hover:underline">
							All customers <ArrowUpRight class="h-3 w-3" />
						</a>
					</div>
					{#if statsLoading && topMembers.length === 0}
						<div class="space-y-2 p-4">{#each [0, 1, 2] as i (i)}<div class="skeleton h-12"></div>{/each}</div>
					{:else if topMembers.length === 0}
						<p class="p-6 text-center text-sm text-muted-foreground">No loyalty members yet.</p>
					{:else}
						<ol>
							{#each topMembers as member, i (member.ID)}
								<li class="member">
									<span class="rank">{i + 1}</span>
									<span class="avatar">{initials(member)}</span>
									<div class="min-w-0 flex-1">
										<p class="truncate text-sm font-medium text-foreground">{customerName(member)}</p>
										{@render tierBadgeEl(tierOf(member))}
									</div>
									<span class="num-mono text-sm font-semibold text-foreground">{(member.loyalty?.Points || 0).toLocaleString()}</span>
								</li>
							{/each}
						</ol>
					{/if}
				</section>
			</div>
		</div>
	{/if}
</div>

<FormDrawer
	bind:open={isModalOpen}
	size="md"
	overline="CRM · Customer"
	title={editingCustomer ? 'Edit customer' : 'New customer'}
	subtitle={editingCustomer
		? "Update the customer's profile and contact details."
		: 'Add a customer for POS billing, receivables, loyalty and custom price books.'}
	icon={Users}
>
	<form id="crm-customer-form" method="POST" onsubmit={saveCustomer} class="space-y-4">
		<fieldset class="form-section space-y-4">
			<legend class="form-legend">Customer profile</legend>
			{#key isModalOpen}
				<div>
					<label for="crm-name" class="field-label">Full name <span class="text-danger" aria-hidden="true">*</span></label>
					<div class="relative">
						<Users class="pointer-events-none absolute top-1/2 left-3 h-4 w-4 -translate-y-1/2 text-muted-foreground" />
						<Input id="crm-name" name="name" required autocomplete="name" bind:value={customerForm.name} placeholder="e.g. Rahim Electric Store" class="glass-input h-10 w-full pl-9 text-sm" />
					</div>
				</div>
				<div>
					<label for="crm-email" class="field-label">Email address</label>
					<div class="relative">
						<Mail class="pointer-events-none absolute top-1/2 left-3 h-4 w-4 -translate-y-1/2 text-muted-foreground" />
						<Input id="crm-email" name="email" type="email" autocomplete="email" autocapitalize="none" spellcheck="false" bind:value={customerForm.email} placeholder="customer@example.com" class="glass-input h-10 w-full pl-9 text-sm" />
					</div>
				</div>
				<div>
					<label for="crm-phone" class="field-label">Phone number</label>
					<div class="relative">
						<Phone class="pointer-events-none absolute top-1/2 left-3 h-4 w-4 -translate-y-1/2 text-muted-foreground" />
						<Input id="crm-phone" name="tel" type="tel" autocomplete="tel" bind:value={customerForm.phone} placeholder="+880 1700-000000" class="glass-input num-mono h-10 w-full pl-9 text-sm" />
					</div>
				</div>
			{/key}
		</fieldset>
	</form>

	{#snippet footer()}
		<div class="flex items-center justify-between gap-3">
			<Button type="button" variant="ghost" onclick={() => (isModalOpen = false)}>Cancel</Button>
			<Button type="submit" form="crm-customer-form" class="btn-soothe h-10 px-6" disabled={savingCustomer}>
				{#if savingCustomer}<Loader2 class="mr-2 h-4 w-4 animate-spin" />{/if}
				{editingCustomer ? 'Save changes' : 'Create customer'}
			</Button>
		</div>
	{/snippet}
</FormDrawer>

<style>
	.kpi {
		display: flex;
		align-items: flex-start;
		gap: 0.875rem;
		padding: 1.125rem 1.25rem;
	}
	.kpi-icon {
		display: grid;
		place-items: center;
		width: 2.25rem;
		height: 2.25rem;
		flex: none;
		border-radius: var(--radius-md);
		color: hsl(var(--primary));
		background: hsl(var(--primary) / 0.1);
	}
	.kpi-icon.tone-warning {
		color: hsl(var(--warning));
		background: hsl(var(--warning) / 0.12);
	}
	.kpi-icon.tone-success {
		color: hsl(var(--success));
		background: hsl(var(--success) / 0.12);
	}
	.kpi-icon.tone-info {
		color: hsl(var(--info));
		background: hsl(var(--info) / 0.12);
	}
	.avatar {
		display: grid;
		place-items: center;
		width: 2.25rem;
		height: 2.25rem;
		flex: none;
		border-radius: 999px;
		font-size: 0.75rem;
		font-weight: 600;
		color: hsl(var(--primary));
		background: linear-gradient(145deg, hsl(var(--primary) / 0.16), hsl(var(--primary) / 0.06));
	}
	.avatar-lg {
		width: 3.25rem;
		height: 3.25rem;
		font-size: 1rem;
	}
	.profile-head {
		display: flex;
		align-items: center;
		gap: 0.875rem;
		padding: 1.25rem;
		border-bottom: 1px solid hsl(var(--border) / 0.6);
		background: linear-gradient(180deg, hsl(var(--primary) / 0.05), transparent);
	}
	.profile-empty {
		display: flex;
		flex-direction: column;
		align-items: center;
		padding: 3rem 1.5rem;
		text-align: center;
	}
	.progress {
		height: 0.4rem;
		overflow: hidden;
		border-radius: 999px;
		background: hsl(var(--muted));
	}
	.progress span {
		display: block;
		height: 100%;
		border-radius: inherit;
		background: linear-gradient(90deg, hsl(var(--primary)), hsl(var(--info)));
		transition: width 400ms ease-out;
	}
	.ladder-row {
		display: flex;
		align-items: center;
		gap: 1rem;
		padding: 1rem 1.25rem;
		border-bottom: 1px solid hsl(var(--border) / 0.5);
	}
	.ladder-row:last-child {
		border-bottom: none;
	}
	.ladder-icon {
		display: grid;
		place-items: center;
		width: 2.75rem;
		height: 2.75rem;
		flex: none;
		border-radius: var(--radius-md);
	}
	.tier-bronze {
		color: hsl(25 60% 42%);
		background: hsl(25 70% 50% / 0.12);
	}
	.tier-silver {
		color: hsl(var(--info));
		background: hsl(var(--info) / 0.12);
	}
	.tier-gold {
		color: hsl(var(--warning));
		background: hsl(var(--warning) / 0.14);
	}
	.tier-platinum {
		color: hsl(262 60% 55%);
		background: hsl(262 60% 55% / 0.12);
	}
	.econ {
		padding: 0.875rem;
		border-radius: var(--radius-md);
		background: hsl(var(--muted) / 0.45);
		box-shadow: inset 0 0 0 1px hsl(var(--border) / 0.6);
	}
	.member {
		display: flex;
		align-items: center;
		gap: 0.75rem;
		padding: 0.75rem 1.25rem;
		border-bottom: 1px solid hsl(var(--border) / 0.5);
	}
	.member:last-child {
		border-bottom: none;
	}
	.rank {
		width: 1.25rem;
		font-size: 0.75rem;
		font-weight: 600;
		color: hsl(var(--muted-foreground));
		text-align: center;
	}
	.skeleton {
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
		.progress span {
			transition: none;
		}
	}
	@media (max-width: 1023px) {
		section[aria-label='Customer summary'] > :global(.kpi:nth-child(odd)) {
			border-right: 1px solid hsl(var(--border) / 0.6);
		}
		section[aria-label='Customer summary'] > :global(.kpi:nth-child(-n + 2)) {
			border-bottom: 1px solid hsl(var(--border) / 0.6);
		}
	}
</style>
