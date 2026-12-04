<script lang="ts">
	import { onMount } from 'svelte';
	import { usersApi } from '$lib/api/resources';
	import { rolesApi } from '$lib/api/roles';
	import type { Role, UserSummary } from '$lib/types';
	import { toast } from 'svelte-sonner';
	import { Input } from '$lib/components/ui/input';
	import { Button } from '$lib/components/ui/button';
	import { Skeleton } from '$lib/components/ui/skeleton';
	import DetailsModal from '$lib/components/DetailsModal.svelte';
	import type { DetailBuilderContext, DetailSection } from '$lib/components/DetailsModal.svelte';
	import ConfirmDialog from '$lib/components/ui/confirm-dialog.svelte';
	import { Select } from '$lib/components/ui/select';
	import FormDrawer from '$lib/components/ui/form-drawer.svelte';
	import { DataGrid, type DataGridColumn, type DataGridSort } from '$lib/components/ui/data-grid';
	import { UserCheck, Shield, ClipboardList, CheckCircle2, Pencil, Mail, Loader2 } from 'lucide-svelte';
	import { auth } from '$lib/stores/auth';
	import { t } from '$lib/i18n';
	import { goto } from '$app/navigation';

	const inputClass = 'h-11 w-full rounded-md text-sm';

	$effect(() => {
		if (!auth.hasPermission('users.view')) {
			toast.error($t('common.access_denied'), { description: $t('common.no_permission_settings') });
			goto('/');
		}
	});

	const tabFilters = [
		{ value: 'all', label: 'users.filters.all' },
		{ value: 'approved', label: 'users.filters.approved' },
		{ value: 'pending', label: 'users.filters.pending' }
	] as const;

	type TabValue = (typeof tabFilters)[number]['value'];

	let activeTab = $state<TabValue>('all');
	let searchTerm = $state('');
	let users = $state<UserSummary[]>([]);
	let totalUsers = $state(0);
	let currentPage = $state(1);
	let pageSize = $state(20);
	let columnFilters = $state<Record<string, string>>({});
	let sortState = $state<DataGridSort>({ key: 'createdAt', direction: 'descending' });
	let listLoading = $state(false);

	let selectedUser = $state<UserSummary | null>(null);
	const form = $state({
		username: '',
		password: '',
		role: '',
		firstName: '',
		lastName: '',
		email: '',
		phoneNumber: '',
		address: ''
	});
	let detailModalOpen = $state(false);
	let detailResourceId = $state<number | null>(null);
	let detailModalSubtitle = $state<string | null>(null);
	let editDrawerOpen = $state(false);
	let roles = $state<Role[]>([]);
	const roleOptions = $derived(roles.map((r) => ({ value: r.Name, label: r.Name })));

	const userStatusBadge = (isActive: boolean) =>
		isActive
			? { text: $t('users.status.approved'), variant: 'success' as const }
			: { text: $t('users.status.pending'), variant: 'warning' as const };

	const buildUserSections = ({ data }: DetailBuilderContext): DetailSection[] => {
		const user = data as unknown as UserSummary;
		return [
			{
				type: 'summary',
				cards: [
					{
						title: 'Status',
						value: user.IsActive ? 'Approved' : 'Pending',
						hint: user.IsActive ? 'Active access' : 'Awaiting approval',
						icon: CheckCircle2,
						accent: user.IsActive ? 'emerald' : 'amber'
					},
					{
						title: 'Role',
						value: user.Role.Name,
						hint: 'Current privilege',
						icon: Shield,
						accent: 'sky'
					},
					{
						title: 'User ID',
						value: `#${user.ID}`,
						hint: 'Primary identifier',
						icon: ClipboardList,
						accent: 'slate'
					}
				]
			},

			{
				type: 'description',
				title: $t('users.form.sections.personal'),
				items: [
					{ label: $t('users.form.fields.username'), value: user.Username },
					{ label: $t('users.form.fields.first_name'), value: user.FirstName || 'Not set' },
					{ label: $t('users.form.fields.last_name'), value: user.LastName || 'Not set' },
					{ label: $t('users.form.fields.email'), value: user.Email || 'Not set' },
					{ label: $t('users.form.fields.phone'), value: user.PhoneNumber || 'Not set' },
					{ label: $t('users.form.fields.address'), value: user.Address || 'Not set' },
					{ label: $t('users.table.role'), value: user.Role.Name },
					{
						label: $t('users.table.status'),
						value: user.IsActive ? $t('users.status.approved') : $t('users.status.pending'),
						badge: userStatusBadge(user.IsActive)
					},
					{ label: $t('users.table.id'), value: `#${user.ID}` }
				]
			}
		];
	};

	const applyFormFromUser = (user: UserSummary | null) => {
		if (!user) {
			form.username = '';
			form.password = '';
			form.role = '';
			form.firstName = '';
			form.lastName = '';
			form.email = '';
			form.phoneNumber = '';
			form.address = '';
			return;
		}
		form.username = user.Username;
		form.password = '';
		form.role = user.Role?.Name ?? '';
		form.firstName = user.FirstName || '';
		form.lastName = user.LastName || '';
		form.email = user.Email || '';
		form.phoneNumber = user.PhoneNumber || '';
		form.address = user.Address || '';
	};

	const userColumns = $derived<DataGridColumn<UserSummary>[]>([
		{
			key: 'id',
			label: $t('users.table.id'),
			type: 'number',
			align: 'left',
			sortable: false,
			filterable: false,
			accessor: (u) => u.ID
		},
		{
			key: 'username',
			label: $t('users.table.username'),
			type: 'text',
			hideable: false,
			accessor: (u) => u.Username
		},
		{
			key: 'email',
			label: 'Email',
			type: 'text',
			accessor: (u) => u.Email || '—'
		},
		{
			key: 'role',
			label: $t('users.table.role'),
			type: 'text',
			sortable: false,
			filterType: 'select',
			filterOptions: roles.map((r) => ({ label: r.Name, value: r.Name })),
			accessor: (u) => u.Role?.Name || '—'
		},
		{
			key: 'status',
			label: $t('users.table.status'),
			type: 'text',
			filterType: 'select',
			filterOptions: [
				{ label: 'Approved', value: 'approved' },
				{ label: 'Pending', value: 'pending' }
			],
			accessor: (u) => (u.IsActive ? 'Approved' : 'Pending')
		},
		{
			key: 'actions',
			label: $t('users.table.actions'),
			align: 'right',
			sortable: false,
			filterable: false,
			hideable: false
		}
	]);

	const loadUsers = async () => {
		listLoading = true;
		try {
			const effectiveStatus = columnFilters.status || (activeTab !== 'all' ? activeTab : '');
			const params: Record<string, unknown> = {
				page: currentPage,
				limit: pageSize
			};
			if (effectiveStatus) params.status = effectiveStatus;
			if (searchTerm.trim()) params.q = searchTerm.trim();
			if (columnFilters.username?.trim()) params.username = columnFilters.username.trim();
			if (columnFilters.email?.trim()) params.email = columnFilters.email.trim();
			if (columnFilters.role?.trim()) params.role = columnFilters.role.trim();
			if (sortState) {
				params.sortBy = sortState.key;
				params.sortDir = sortState.direction === 'ascending' ? 'asc' : 'desc';
			}

			const response = await usersApi.list(params);
			const data = response.users || [];
			users = data;
			totalUsers = Number(response.totalItems ?? data.length);

			if (data.length === 0) {
				selectedUser = null;
				applyFormFromUser(null);
			} else if (!selectedUser || !data.find((u) => u.ID === selectedUser?.ID)) {
				selectedUser = data[0];
				applyFormFromUser(data[0]);
			}
		} catch (error: any) {
			const errorMessage = error.response?.data?.error || 'Unable to load users';
			toast.error('Failed to Load Users', { description: errorMessage });
		} finally {
			listLoading = false;
		}
	};

	// Load users when activeTab changes
	let initialLoadDone = $state(false);
	let savingUser = $state(false);

	onMount(async () => {
		try {
			await Promise.all([
				loadUsers(),
				rolesApi
					.list()
					.then((data) => (roles = data))
					.catch((err) => {
						console.error('Failed to load roles:', err);
						toast.error('Failed to load roles');
					})
			]);
		} finally {
			initialLoadDone = true;
		}
	});

	$effect(() => {
		if (initialLoadDone) {
			activeTab;
			loadUsers();
		}
	});

	const handleSearch = () => {
		loadUsers();
	};

	const selectUser = (user: UserSummary) => {
		selectedUser = user;
		applyFormFromUser(user);
	};

	const editUser = (user: UserSummary) => {
		selectUser(user);
		editDrawerOpen = true;
	};

	const openUserDetails = (user: UserSummary) => {
		selectUser(user);
		detailResourceId = user.ID;
		detailModalSubtitle = user.Username;
		detailModalOpen = true;
	};

	const updateUser = async () => {
		if (!selectedUser) return;
		savingUser = true;
		try {
			await usersApi.update(selectedUser.ID, {
				username: form.username,
				role: form.role,
				firstName: form.firstName || undefined,
				lastName: form.lastName || undefined,
				email: form.email || undefined,
				phoneNumber: form.phoneNumber || undefined,
				address: form.address || undefined
			});
			if (form.password) {
				await usersApi.resetPassword(selectedUser.ID, form.password);
				form.password = '';
			}
			toast.success('User updated');
			editDrawerOpen = false;
			await loadUsers();
		} catch (error: any) {
			const errorMessage = error.response?.data?.error || 'Unable to update user';
			toast.error('Failed to Update User', { description: errorMessage });
		} finally {
			savingUser = false;
		}
	};

	const sendResetLink = async () => {
		if (!selectedUser?.Email) {
			toast.error('This user has no email address');
			return;
		}
		try {
			await usersApi.requestPasswordReset(selectedUser.Email);
			toast.success('Reset link requested', { description: selectedUser.Email });
		} catch (error: any) {
			toast.error('Could not request a reset link', {
				description: error.response?.data?.error || 'Please try again later'
			});
		}
	};

	const approveUser = async (userId?: number) => {
		const targetId = userId ?? selectedUser?.ID;
		if (!targetId) return;
		try {
			await usersApi.approve(targetId);
			toast.success('User approved');
			await loadUsers();
		} catch (error: any) {
			const errorMessage = error.response?.data?.error || 'Unable to approve user';
			toast.error('Failed to Approve User', { description: errorMessage });
		}
	};

	let deleteDialogOpen = $state(false);
	let deleteTargetUser = $state<{ id: number; username: string } | null>(null);

	const deleteUser = (userId?: number, username?: string) => {
		const targetId = userId ?? selectedUser?.ID;
		const targetUsername = username ?? selectedUser?.Username ?? '';
		if (!targetId) return;
		deleteTargetUser = { id: targetId, username: targetUsername };
		deleteDialogOpen = true;
	};

	const confirmDeleteUser = async () => {
		if (!deleteTargetUser) return;
		try {
			await usersApi.remove(deleteTargetUser.id);
			toast.success('User removed');
			if (selectedUser?.ID === deleteTargetUser.id) {
				selectedUser = null;
				applyFormFromUser(null);
			}
			await loadUsers();
		} catch (error: any) {
			const errorMessage = error.response?.data?.error || 'Unable to delete user';
			toast.error('Failed to Delete User', { description: errorMessage });
		}
		deleteTargetUser = null;
	};
</script>

<div class="mx-auto w-full max-w-7xl px-4 py-8 sm:px-6 lg:px-8 lg:py-10">
	<!-- Page header -->
	<header class="page-header" data-animate="fade-up">
		<div>
			<p class="flex items-center gap-2 overline">
				<span class="inline-flex rounded-md bg-primary/10 p-1.5 text-primary">
					<UserCheck class="h-3.5 w-3.5" />
				</span>
				Staff · Access
			</p>
			<h1 class="page-title mt-1">{$t('users.title')}</h1>
			<p class="page-sub">{$t('users.subtitle')}</p>
		</div>
		<div class="flex flex-wrap items-center gap-2">
			<span class="badge-neutral">{$t('users.badges.role_control')}</span>
			<span class="badge-neutral">{$t('users.badges.status_filters')}</span>
			<span class="badge-neutral">{$t('users.badges.inline_edits')}</span>
		</div>
	</header>

	<DetailsModal
		bind:open={detailModalOpen}
		resourceId={detailResourceId}
		endpoint="/users"
		title="User Details"
		subtitle={detailModalSubtitle}
		buildSections={buildUserSections}
	/>

	<!-- MAIN CONTENT -->
	<div class="mt-6 space-y-4" data-animate="fade-up" style="animation-delay: 80ms;">
		<DataGrid
			caption="Users"
			rows={users}
			columns={userColumns}
			getRowKey={(u) => u.ID}
			loading={listLoading}
			serverSide
			bind:page={currentPage}
			bind:pageSize={pageSize}
			totalItems={totalUsers}
			bind:searchValue={searchTerm}
			searchPlaceholder={$t('users.filters.search_placeholder')}
			exportFilename="users"
			itemLabel="users"
			onPageChange={(p) => {
				currentPage = p;
				void loadUsers();
			}}
			onPageSizeChange={(s) => {
				pageSize = s;
				currentPage = 1;
				void loadUsers();
			}}
			onSearchChange={(q) => {
				searchTerm = q;
				currentPage = 1;
				void loadUsers();
			}}
			onFilterChange={(f) => {
				columnFilters = f;
				currentPage = 1;
				void loadUsers();
			}}
			onSortChange={(s) => {
				sortState = s;
				currentPage = 1;
				void loadUsers();
			}}
			onRefresh={() => void loadUsers()}
			onRowClick={(item) => openUserDetails(item)}
			rowClass={(item) =>
				selectedUser?.ID === item.ID
					? 'bg-muted/60 shadow-[inset_2px_0_0_0_hsl(var(--primary))]'
					: ''
			}
		>
			{#snippet toolbarLeft()}
				<div
					class="inline-flex flex-wrap items-center gap-0.5 rounded-lg border border-border/70 bg-muted/40 p-0.5 text-xs"
					role="tablist"
				>
					{#each tabFilters as tab (tab.value)}
						<button
							type="button"
							role="tab"
							aria-selected={tab.value === activeTab}
							class="rounded-md px-2.5 py-1 font-medium transition-colors {tab.value === activeTab
								? 'bg-card text-foreground shadow-xs'
								: 'text-muted-foreground hover:text-foreground'}"
							onclick={() => {
								activeTab = tab.value;
								currentPage = 1;
							}}
						>
							{$t(tab.label)}
						</button>
					{/each}
				</div>
			{/snippet}

			{#snippet cell({ row: item, column })}
				{#if column.key === 'id'}
					<span class="num-mono text-xs text-muted-foreground">#{item.ID}</span>
				{:else if column.key === 'username'}
					<span class="font-medium text-foreground">{item.Username}</span>
				{:else if column.key === 'email'}
					<span class="text-xs text-muted-foreground">{item.Email || '—'}</span>
				{:else if column.key === 'role'}
					<span class="badge-info">{item.Role?.Name || '—'}</span>
				{:else if column.key === 'status'}
					<span class={item.IsActive ? 'badge-success' : 'badge-warning'}>
						{item.IsActive ? $t('users.status.approved') : $t('users.status.pending')}
					</span>
				{:else if column.key === 'actions'}
					<div class="flex items-center justify-end gap-1" onclick={(e) => e.stopPropagation()}>
						<Button
							size="sm"
							variant="ghost"
							disabled={item.IsActive}
							class="h-8 px-2.5 text-xs font-semibold text-success hover:bg-success/10 hover:text-success"
							onclick={() => approveUser(item.ID)}
						>
							Approve
						</Button>
						<Button
							size="sm"
							variant="ghost"
							class="h-8 px-2.5 text-xs font-medium text-muted-foreground hover:text-foreground"
							onclick={() => editUser(item)}
						>
							<Pencil class="mr-1 h-3.5 w-3.5" />
							{$t('users.table.edit')}
						</Button>
						<Button
							size="sm"
							variant="ghost"
							class="h-8 px-2.5 text-xs font-medium text-danger hover:bg-danger/10 hover:text-danger"
							onclick={() => deleteUser(item.ID, item.Username)}
						>
							{$t('users.table.delete')}
						</Button>
					</div>
				{/if}
			{/snippet}
		</DataGrid>
	</div>
</div>

<FormDrawer
	bind:open={editDrawerOpen}
	size="lg"
	overline="Access Control · User Profile"
	title={selectedUser ? `Edit ${selectedUser.Username}` : $t('users.form.title')}
	subtitle={$t('users.form.subtitle')}
	icon={UserCheck}
>
	{#if selectedUser}
		<form
			id="user-profile-edit-form"
			method="POST"
			onsubmit={(e) => {
				e.preventDefault();
				updateUser();
			}}
			class="space-y-5"
		>
			<fieldset class="form-section space-y-4">
				<legend class="form-legend">{$t('users.form.sections.credentials')}</legend>
				<div class="grid grid-cols-1 gap-4 sm:grid-cols-2">
					<div>
						<label for="user-username" class="field-label">
							{$t('users.form.fields.username')}
							<span class="text-danger" aria-hidden="true">*</span>
						</label>
						<Input
							id="user-username"
							required
							autocomplete="username"
							autocorrect="off"
							autocapitalize="none"
							spellcheck="false"
							class="glass-input h-10 w-full px-3 text-sm"
							placeholder={$t('users.form.fields.username')}
							bind:value={form.username}
						/>
					</div>

					<div>
						<label for="user-password" class="field-label">Reset Password</label>
						<Input
							id="user-password"
							type="password"
							autocomplete="new-password"
							class="glass-input h-10 w-full px-3 text-sm"
							placeholder={$t('users.form.fields.password_placeholder')}
							bind:value={form.password}
						/>
					</div>
				</div>

				<div>
					<label class="field-label">Assigned Role</label>
					<Select
						bind:value={form.role}
						options={roleOptions}
						placeholder={$t('users.form.fields.select_role')}
						style="h-10"
					/>
				</div>
			</fieldset>

			<fieldset class="form-section space-y-4">
				<legend class="form-legend">{$t('users.form.sections.personal')}</legend>
				<div class="grid grid-cols-1 gap-4 sm:grid-cols-2">
					<div>
						<label for="user-first" class="field-label">{$t('users.form.fields.first_name')}</label>
						<Input
							id="user-first"
							autocomplete="given-name"
							class="glass-input h-10 w-full px-3 text-sm"
							placeholder={$t('users.form.fields.first_name')}
							bind:value={form.firstName}
						/>
					</div>

					<div>
						<label for="user-last" class="field-label">{$t('users.form.fields.last_name')}</label>
						<Input
							id="user-last"
							autocomplete="family-name"
							class="glass-input h-10 w-full px-3 text-sm"
							placeholder={$t('users.form.fields.last_name')}
							bind:value={form.lastName}
						/>
					</div>

					<div>
						<label for="user-email" class="field-label">{$t('users.form.fields.email')}</label>
						<Input
							id="user-email"
							type="email"
							autocomplete="email"
							autocorrect="off"
							autocapitalize="none"
							spellcheck="false"
							class="glass-input h-10 w-full px-3 text-sm"
							placeholder={$t('users.form.fields.email')}
							bind:value={form.email}
						/>
					</div>

					<div>
						<label for="user-phone" class="field-label">{$t('users.form.fields.phone')}</label>
						<Input
							id="user-phone"
							type="tel"
							autocomplete="tel"
							class="glass-input num-mono h-10 w-full px-3 text-sm"
							placeholder={$t('users.form.fields.phone')}
							bind:value={form.phoneNumber}
						/>
					</div>
				</div>

				<div>
					<label for="user-address" class="field-label">{$t('users.form.fields.address')}</label>
					<textarea
						id="user-address"
						rows="2"
						autocomplete="street-address"
						class="glass-textarea w-full px-3 py-2 text-sm"
						placeholder={$t('users.form.fields.address')}
						bind:value={form.address}
					></textarea>
				</div>
			</fieldset>
		</form>
	{/if}

	{#snippet footer()}
		{#if selectedUser && auth.hasPermission('users.manage')}
			<div class="flex flex-wrap items-center justify-between gap-2">
				<div class="flex flex-wrap items-center gap-1.5">
					<Button
						type="button"
						variant="outline"
						size="sm"
						class="h-9 text-xs"
						onclick={sendResetLink}
						disabled={!selectedUser.Email}
					>
						<Mail class="mr-1.5 h-3.5 w-3.5" />
						Reset Link
					</Button>
					{#if !selectedUser.IsActive}
						<Button
							type="button"
							variant="outline"
							size="sm"
							class="h-9 text-xs text-success"
							onclick={() => approveUser()}
						>
							{$t('users.form.buttons.approve')}
						</Button>
					{/if}
					<Button
						type="button"
						variant="ghost"
						size="sm"
						class="h-9 text-xs text-danger hover:bg-danger/10"
						onclick={() => deleteUser()}
					>
						{$t('users.form.buttons.delete')}
					</Button>
				</div>

				<div class="flex items-center gap-2">
					<Button type="button" variant="ghost" onclick={() => (editDrawerOpen = false)}>
						Cancel
					</Button>
					<Button
						type="submit"
						form="user-profile-edit-form"
						class="btn-soothe h-10 px-5 text-sm font-semibold"
						disabled={savingUser}
					>
						{#if savingUser}
							<Loader2 class="mr-2 h-4 w-4 animate-spin" />
						{/if}
						{$t('users.form.buttons.save')}
					</Button>
				</div>
			</div>
		{:else}
			<div class="flex justify-end">
				<Button type="button" variant="secondary" onclick={() => (editDrawerOpen = false)}>
					Close
				</Button>
			</div>
		{/if}
	{/snippet}
</FormDrawer>

<ConfirmDialog
	bind:open={deleteDialogOpen}
	title="Delete user"
	description={deleteTargetUser
		? `This will permanently delete the user "${deleteTargetUser.username}". This action cannot be undone.`
		: ''}
	confirmText={deleteTargetUser?.username ?? ''}
	confirmLabel="Delete"
	onConfirm={confirmDeleteUser}
/>
