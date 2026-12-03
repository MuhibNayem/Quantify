<script lang="ts">
	import { onMount } from 'svelte';
	import { goto } from '$app/navigation';
	import { resolve } from '$app/paths';
	import { fly } from 'svelte/transition';
	import { toast } from 'svelte-sonner';
	import { auth, checkUserPermission } from '$lib/stores/auth';
	import { notifications } from '$lib/stores/notifications';
	import { notificationsApi } from '$lib/api/resources';
	import type { Notification } from '$lib/types';
	import { Button } from '$lib/components/ui/button';
	import { Input } from '$lib/components/ui/input';
	import { Badge } from '$lib/components/ui/badge';
	import { Skeleton } from '$lib/components/ui/skeleton';
	import { Select } from '$lib/components/ui/select';
	import * as Dialog from '$lib/components/ui/dialog';
	import EmptyState from '$lib/components/ui/empty-state.svelte';
	import TimeAgo from '$lib/components/ui/time-ago.svelte';
	import {
		AlertTriangle,
		ArrowUpRight,
		Bell,
		BellRing,
		Check,
		CheckCheck,
		ChevronLeft,
		ChevronRight,
		Inbox,
		Layers,
		Mail,
		MailOpen,
		RefreshCcw,
		RotateCcw,
		Search,
		Settings2,
		SlidersHorizontal,
		Trash2,
		X
	} from 'lucide-svelte';

	type ReadFilter = 'all' | 'unread' | 'read';

	let items = $state<Notification[]>([]);
	let total = $state(0);
	let unreadCount = $state(0);
	let availableTypes = $state<string[]>([]);
	let loading = $state(true);
	let syncing = $state(false);
	let busyIds = $state<Record<number, boolean>>({});
	let bulkBusy = $state(false);

	let statusFilter = $state<ReadFilter>('all');
	let typeFilter = $state('');
	let searchQuery = $state('');
	let debouncedSearch = $state('');
	let pageSize = $state(20);
	let currentPage = $state(1);

	let selectedNotification = $state<Notification | null>(null);
	let detailOpen = $state(false);

	let searchTimer: ReturnType<typeof setTimeout> | null = null;
	let requestSeq = 0;

	const canRead = $derived(
		checkUserPermission($auth.user, $auth.permissions ?? [], 'notifications.read')
	);
	const canWrite = $derived(
		checkUserPermission($auth.user, $auth.permissions ?? [], 'notifications.write')
	);

	const formatTypeLabel = (type: string) =>
		type
			.split('_')
			.filter(Boolean)
			.map((part) => part.charAt(0).toUpperCase() + part.slice(1).toLowerCase())
			.join(' ');

	const typeOptions = $derived([
		{ value: '', label: 'All notification types' },
		...availableTypes.map((type) => ({ value: type, label: formatTypeLabel(type) }))
	]);

	const pageSizeOptions = [
		{ value: '20', label: '20 per page' },
		{ value: '50', label: '50 per page' }
	];

	const readCount = $derived(Math.max(0, total - unreadCount));
	const totalPages = $derived(Math.max(1, Math.ceil(total / pageSize)));
	const rangeStart = $derived(total === 0 ? 0 : (currentPage - 1) * pageSize + 1);
	const rangeEnd = $derived(Math.min(total, currentPage * pageSize));
	const hasActiveFilters = $derived(
		statusFilter !== 'all' || typeFilter !== '' || debouncedSearch.trim() !== ''
	);

	const dateTimeFormatter = new Intl.DateTimeFormat('en-US', {
		dateStyle: 'medium',
		timeStyle: 'short'
	});

	const formatDateTime = (value?: string | null) => {
		if (!value) return '—';
		const d = new Date(value);
		return Number.isNaN(d.getTime()) ? '—' : dateTimeFormatter.format(d);
	};

	const parsePayload = (raw?: string | null): Record<string, unknown> | null => {
		if (!raw) return null;
		try {
			const parsed = JSON.parse(raw);
			return parsed && typeof parsed === 'object' ? (parsed as Record<string, unknown>) : null;
		} catch {
			return null;
		}
	};

	const extractRoute = (n: Notification): string | null => {
		const payload = parsePayload(n.Payload);
		const route = payload?.route;
		return typeof route === 'string' && route.startsWith('/') ? route : null;
	};

	const accentForType = (type: string) => {
		switch (type) {
			case 'ALERT':
			case 'LOW_STOCK':
			case 'EXPIRY_ALERT':
				return {
					badge: 'badge-warning',
					iconWrap: 'bg-warning/15 text-warning border-warning/25',
					icon: AlertTriangle
				};
			case 'OUT_OF_STOCK':
				return {
					badge: 'badge-danger',
					iconWrap: 'bg-danger/15 text-danger border-danger/25',
					icon: AlertTriangle
				};
			case 'BULK_JOB_STATUS':
				return {
					badge: 'badge-success',
					iconWrap: 'bg-success/15 text-success border-success/25',
					icon: Layers
				};
			case 'RETURN_REQUESTED':
			case 'RETURN_UPDATED':
				return {
					badge: 'badge-info',
					iconWrap: 'bg-info/15 text-info border-info/25',
					icon: RotateCcw
				};
			case 'SYSTEM':
				return {
					badge: 'badge-info',
					iconWrap: 'bg-primary/15 text-primary border-primary/25',
					icon: BellRing
				};
			default:
				return {
					badge: 'badge-neutral',
					iconWrap: 'bg-muted/70 text-muted-foreground border-border',
					icon: Bell
				};
		}
	};

	const getDateBucket = (isoDate?: string): string => {
		if (!isoDate) return 'Earlier';
		const date = new Date(isoDate);
		if (Number.isNaN(date.getTime())) return 'Earlier';
		const now = new Date();
		const startOfToday = new Date(now.getFullYear(), now.getMonth(), now.getDate()).getTime();
		const startOfItem = new Date(date.getFullYear(), date.getMonth(), date.getDate()).getTime();
		const diffDays = Math.round((startOfToday - startOfItem) / 86400000);
		if (diffDays <= 0) return 'Today';
		if (diffDays === 1) return 'Yesterday';
		if (diffDays < 7) return 'This Week';
		return 'Earlier';
	};

	const groupedNotifications = $derived.by(() => {
		const groups: Array<{ label: string; items: Notification[] }> = [];
		const byLabel = new Map<string, Notification[]>();
		for (const item of items) {
			const label = getDateBucket(item.TriggeredAt || item.CreatedAt || '');
			let bucket = byLabel.get(label);
			if (!bucket) {
				bucket = [];
				byLabel.set(label, bucket);
				groups.push({ label, items: bucket });
			}
			bucket.push(item);
		}
		return groups;
	});

	const loadInbox = async (opts: { silent?: boolean } = {}) => {
		const userId = $auth.user?.ID;
		if (!userId || !canRead) return;
		const reqId = ++requestSeq;
		if (opts.silent) {
			syncing = true;
		} else {
			loading = true;
		}
		try {
			const res = await notificationsApi.listPage(userId, {
				isRead: statusFilter === 'all' ? undefined : statusFilter === 'read',
				type: typeFilter || undefined,
				search: debouncedSearch.trim() || undefined,
				limit: pageSize,
				offset: (currentPage - 1) * pageSize
			});
			if (reqId !== requestSeq) return;
			items = Array.isArray(res.items) ? res.items : [];
			total = Number(res.total ?? 0);
			unreadCount = Number(res.unreadCount ?? 0);
			availableTypes = Array.isArray(res.types) ? res.types : [];
			notifications.syncUnreadCount(unreadCount);

			const maxPage = Math.max(1, Math.ceil(total / pageSize));
			if (currentPage > maxPage && total > 0) {
				currentPage = maxPage;
				await loadInbox({ silent: opts.silent });
			}
		} catch (error: unknown) {
			if (reqId !== requestSeq) return;
			const err = error as { response?: { data?: { error?: string } }; message?: string };
			toast.error('Failed to load notifications', {
				description: err?.response?.data?.error || err?.message || 'Unable to load inbox'
			});
		} finally {
			if (reqId === requestSeq) {
				loading = false;
				syncing = false;
			}
		}
	};

	const setFilterStatus = (next: ReadFilter) => {
		if (statusFilter === next) return;
		statusFilter = next;
		currentPage = 1;
		loadInbox({ silent: true });
	};

	const onSearchInput = (value: string) => {
		searchQuery = value;
		if (searchTimer) clearTimeout(searchTimer);
		searchTimer = setTimeout(() => {
			debouncedSearch = value;
			currentPage = 1;
			loadInbox({ silent: true });
		}, 250);
	};

	const clearFilters = () => {
		searchQuery = '';
		debouncedSearch = '';
		statusFilter = 'all';
		typeFilter = '';
		currentPage = 1;
		loadInbox({ silent: true });
	};

	const toggleRead = async (n: Notification, event?: MouseEvent) => {
		event?.stopPropagation();
		if (!canWrite) return;
		busyIds = { ...busyIds, [n.ID]: true };
		try {
			if (n.IsRead) {
				await notifications.markNotificationUnread(n.ID);
				items = items.map((item) =>
					item.ID === n.ID ? { ...item, IsRead: false, ReadAt: null } : item
				);
				unreadCount = unreadCount + 1;
				if (statusFilter === 'read') {
					items = items.filter((item) => item.ID !== n.ID);
					total = Math.max(0, total - 1);
				}
				if (selectedNotification?.ID === n.ID) {
					selectedNotification = { ...n, IsRead: false, ReadAt: null };
				}
				toast.success('Marked as unread');
			} else {
				await notifications.markNotificationRead(n.ID);
				const readAt = new Date().toISOString();
				items = items.map((item) => (item.ID === n.ID ? { ...item, IsRead: true, ReadAt: readAt } : item));
				unreadCount = Math.max(0, unreadCount - 1);
				if (statusFilter === 'unread') {
					items = items.filter((item) => item.ID !== n.ID);
					total = Math.max(0, total - 1);
				}
				if (selectedNotification?.ID === n.ID) {
					selectedNotification = { ...n, IsRead: true, ReadAt: readAt };
				}
				toast.success('Marked as read');
			}
			notifications.syncUnreadCount(unreadCount);
		} catch (error: unknown) {
			const err = error as { response?: { data?: { error?: string } } };
			toast.error('Unable to update notification', {
				description: err?.response?.data?.error || 'Request failed'
			});
		} finally {
			const next = { ...busyIds };
			delete next[n.ID];
			busyIds = next;
		}
	};

	const removeNotification = async (n: Notification, event?: MouseEvent) => {
		event?.stopPropagation();
		if (!canWrite) return;
		busyIds = { ...busyIds, [n.ID]: true };
		try {
			await notifications.deleteNotification(n.ID);
			items = items.filter((item) => item.ID !== n.ID);
			total = Math.max(0, total - 1);
			if (!n.IsRead) {
				unreadCount = Math.max(0, unreadCount - 1);
				notifications.syncUnreadCount(unreadCount);
			}
			if (selectedNotification?.ID === n.ID) {
				detailOpen = false;
				selectedNotification = null;
			}
			toast.success('Notification removed');
			if (items.length === 0 && currentPage > 1) {
				currentPage = currentPage - 1;
				await loadInbox({ silent: true });
			}
		} catch (error: unknown) {
			const err = error as { response?: { data?: { error?: string } } };
			toast.error('Unable to delete notification', {
				description: err?.response?.data?.error || 'Request failed'
			});
		} finally {
			const next = { ...busyIds };
			delete next[n.ID];
			busyIds = next;
		}
	};

	const handleMarkAllRead = async () => {
		if (!canWrite || unreadCount === 0) return;
		bulkBusy = true;
		try {
			await notifications.markAllAsRead();
			unreadCount = 0;
			notifications.syncUnreadCount(0);
			toast.success('All notifications marked as read');
			await loadInbox({ silent: true });
		} catch (error: unknown) {
			const err = error as { response?: { data?: { error?: string } } };
			toast.error('Failed to mark all as read', {
				description: err?.response?.data?.error || 'Request failed'
			});
		} finally {
			bulkBusy = false;
		}
	};

	const handleClearRead = async () => {
		if (!canWrite || readCount === 0) return;
		bulkBusy = true;
		try {
			const res = await notifications.clearReadNotifications();
			toast.success(
				res.deleted > 0 ? `Cleared ${res.deleted} read notification(s)` : 'No read notifications to clear'
			);
			currentPage = 1;
			await loadInbox({ silent: true });
		} catch (error: unknown) {
			const err = error as { response?: { data?: { error?: string } } };
			toast.error('Failed to clear read notifications', {
				description: err?.response?.data?.error || 'Request failed'
			});
		} finally {
			bulkBusy = false;
		}
	};

	const openNotification = async (n: Notification) => {
		if (!n.IsRead && canWrite) {
			try {
				await notifications.markNotificationRead(n.ID);
				const readAt = new Date().toISOString();
				items = items.map((item) => (item.ID === n.ID ? { ...item, IsRead: true, ReadAt: readAt } : item));
				unreadCount = Math.max(0, unreadCount - 1);
				notifications.syncUnreadCount(unreadCount);
				n = { ...n, IsRead: true, ReadAt: readAt };
			} catch {
				// Best-effort mark-read when opening
			}
		}

		const route = extractRoute(n);
		if (route) {
			await goto(resolve(route as '/'));
			return;
		}

		selectedNotification = n;
		detailOpen = true;
	};

	$effect(() => {
		if ($auth.isAuthenticated && !canRead) {
			toast.error('Access Denied', {
				description: 'You do not have permission to view notifications.'
			});
			goto('/');
		}
	});

	$effect(() => {
		if ($auth.user?.ID && canRead) {
			loadInbox();
		}
	});

	onMount(() => {
		const onReceived = () => {
			loadInbox({ silent: true });
		};
		window.addEventListener('notification-received', onReceived);
		return () => {
			window.removeEventListener('notification-received', onReceived);
			if (searchTimer) clearTimeout(searchTimer);
		};
	});
</script>

<div class="mx-auto w-full max-w-7xl px-4 py-8 sm:px-6 lg:px-8 lg:py-10">
	<!-- Page Header -->
	<header class="page-header" data-animate="fade-up">
		<div class="space-y-1.5">
			<div class="flex flex-wrap items-center gap-2.5">
				<p class="flex items-center gap-2 overline">
					<span class="inline-flex rounded-md bg-primary/10 p-1.5 text-primary">
						<Inbox class="h-3.5 w-3.5" />
					</span>
					Inbox · Activity History
				</p>
				<span
					class="glass-pill inline-flex items-center gap-1.5 rounded-full px-2.5 py-0.5 text-[11px] font-medium text-muted-foreground"
				>
					<span
						class="h-1.5 w-1.5 rounded-full {$notifications.connected
							? 'bg-success shadow-[0_0_8px_hsl(var(--success))]'
							: 'bg-warning'}"
					></span>
					{$notifications.connected ? 'Live' : 'Synced'}
				</span>
			</div>
			<h1 class="page-title">Notification Center</h1>
			<p class="page-sub">
				Review every real-time alert, return request, bulk job update, and system notice across your
				workspace.
			</p>
		</div>

		<div class="flex flex-wrap items-center gap-2">
			<Button
				variant="outline"
				class="gap-1.5"
				onclick={() => loadInbox({ silent: true })}
				disabled={syncing || loading}
			>
				<RefreshCcw class="h-3.5 w-3.5 {syncing ? 'animate-spin' : ''}" />
				Refresh
			</Button>

			{#if canWrite}
				<Button
					variant="outline"
					class="gap-1.5"
					onclick={handleMarkAllRead}
					disabled={bulkBusy || unreadCount === 0}
				>
					<CheckCheck class="h-3.5 w-3.5 text-success" />
					Mark all read
				</Button>
				<Button
					variant="outline"
					class="gap-1.5"
					onclick={handleClearRead}
					disabled={bulkBusy || readCount === 0}
				>
					<Trash2 class="h-3.5 w-3.5 text-muted-foreground" />
					Clear read
				</Button>
			{/if}

			<Button href="/settings" class="btn-soft gap-1.5">
				<Settings2 class="h-3.5 w-3.5" />
				Preferences
			</Button>
		</div>
	</header>

	<!-- Summary Strip -->
	<div class="mt-6 grid grid-cols-1 gap-4 sm:grid-cols-3" data-animate="fade-up">
		<div class="panel flex items-center justify-between p-4">
			<div>
				<p class="overline">Matching Inbox</p>
				<p class="num mt-1 text-2xl font-bold tracking-tight text-foreground">{total}</p>
			</div>
			<span class="flex h-10 w-10 items-center justify-center rounded-xl bg-primary/10 text-primary">
				<Inbox class="h-5 w-5" />
			</span>
		</div>

		<div class="panel flex items-center justify-between p-4">
			<div>
				<p class="overline">Unread</p>
				<p class="num mt-1 text-2xl font-bold tracking-tight text-foreground">{unreadCount}</p>
			</div>
			<span class="flex h-10 w-10 items-center justify-center rounded-xl bg-danger/10 text-danger">
				<Mail class="h-5 w-5" />
			</span>
		</div>

		<div class="panel flex items-center justify-between p-4">
			<div>
				<p class="overline">Read</p>
				<p class="num mt-1 text-2xl font-bold tracking-tight text-foreground">{readCount}</p>
			</div>
			<span class="flex h-10 w-10 items-center justify-center rounded-xl bg-success/10 text-success">
				<MailOpen class="h-5 w-5" />
			</span>
		</div>
	</div>

	<!-- Filter Bar + History Feed -->
	<section class="panel mt-6 overflow-hidden" data-animate="fade-up">
		<!-- Unified Toolbar -->
		<div
			class="flex flex-col gap-3 border-b border-border/60 p-4 lg:flex-row lg:items-center lg:justify-between"
		>
			<!-- Status Segmented Pill -->
			<div
				class="glass-pill inline-flex w-fit items-center gap-1 rounded-xl p-1"
				role="tablist"
				aria-label="Filter notifications by read status"
			>
				<button
					type="button"
					role="tab"
					aria-selected={statusFilter === 'all'}
					onclick={() => setFilterStatus('all')}
					class="rounded-lg px-3 py-1.5 text-xs font-semibold transition-all {statusFilter === 'all'
						? 'bg-primary text-primary-foreground shadow-sm'
						: 'text-muted-foreground hover:text-foreground'}"
				>
					All
				</button>
				<button
					type="button"
					role="tab"
					aria-selected={statusFilter === 'unread'}
					onclick={() => setFilterStatus('unread')}
					class="inline-flex items-center gap-1.5 rounded-lg px-3 py-1.5 text-xs font-semibold transition-all {statusFilter ===
					'unread'
						? 'bg-primary text-primary-foreground shadow-sm'
						: 'text-muted-foreground hover:text-foreground'}"
				>
					Unread
					{#if unreadCount > 0}
						<span
							class="num rounded-full px-1.5 py-0.5 text-[10px] leading-none {statusFilter === 'unread'
								? 'bg-white/20 text-white'
								: 'bg-danger/15 text-danger'}"
						>
							{unreadCount}
						</span>
					{/if}
				</button>
				<button
					type="button"
					role="tab"
					aria-selected={statusFilter === 'read'}
					onclick={() => setFilterStatus('read')}
					class="rounded-lg px-3 py-1.5 text-xs font-semibold transition-all {statusFilter === 'read'
						? 'bg-primary text-primary-foreground shadow-sm'
						: 'text-muted-foreground hover:text-foreground'}"
				>
					Read
				</button>
			</div>

			<!-- Search + Type Filter -->
			<div class="flex flex-col gap-2.5 sm:flex-row sm:items-center">
				<div class="relative min-w-0 flex-1 sm:w-64">
					<Search
						class="pointer-events-none absolute top-1/2 left-3 h-3.5 w-3.5 -translate-y-1/2 text-muted-foreground"
					/>
					<Input
						value={searchQuery}
						oninput={(e) => onSearchInput(e.currentTarget.value)}
						placeholder="Search title or message…"
						class="glass-input h-10 w-full pr-8 pl-9 text-sm"
						aria-label="Search notifications"
					/>
					{#if searchQuery}
						<button
							type="button"
							onclick={() => onSearchInput('')}
							aria-label="Clear search"
							class="absolute top-1/2 right-2.5 -translate-y-1/2 rounded p-0.5 text-muted-foreground hover:bg-muted hover:text-foreground"
						>
							<X class="h-3.5 w-3.5" />
						</button>
					{/if}
				</div>

				<div class="w-full sm:w-52">
					<Select
						bind:value={typeFilter}
						options={typeOptions}
						placeholder="All notification types"
						style="h-10"
						onchange={() => {
							currentPage = 1;
							loadInbox({ silent: true });
						}}
					/>
				</div>

				{#if hasActiveFilters}
					<Button variant="ghost" size="sm" class="h-10 gap-1 px-3 text-xs" onclick={clearFilters}>
						<SlidersHorizontal class="h-3.5 w-3.5" />
						Reset
					</Button>
				{/if}
			</div>
		</div>

		<!-- Feed Content -->
		{#if loading}
			<div class="divide-y divide-border/50">
				{#each Array(5) as _, idx (idx)}
					<div class="flex items-start gap-4 p-4 sm:px-6" aria-hidden="true">
						<Skeleton class="h-10 w-10 shrink-0 rounded-xl" />
						<div class="min-w-0 flex-1 space-y-2">
							<Skeleton class="h-4 w-48" />
							<Skeleton class="h-4 w-full max-w-xl" />
							<Skeleton class="h-3 w-32" />
						</div>
					</div>
				{/each}
			</div>
		{:else if items.length === 0}
			<EmptyState
				illustration="alerts"
				icon={Bell}
				title={hasActiveFilters ? 'No matching notifications' : "You're all caught up"}
				description={hasActiveFilters
					? 'Try clearing your search term or switching filters to inspect earlier activity.'
					: 'Alerts, order updates, return requests, and background job completions will appear here.'}
				actionLabel={hasActiveFilters ? 'Reset filters' : ''}
				onAction={hasActiveFilters ? clearFilters : undefined}
			/>
		{:else}
			<div>
				{#each groupedNotifications as group (group.label)}
					<div
						class="border-b border-border/50 bg-muted/25 px-4 py-2 text-[11px] font-semibold tracking-wider text-muted-foreground uppercase sm:px-6"
					>
						{group.label}
					</div>
					<div class="divide-y divide-border/50">
						{#each group.items as notification (notification.ID)}
							{@const accent = accentForType(notification.Type)}
							{@const TypeIcon = accent.icon}
							{@const route = extractRoute(notification)}
							<div
								in:fly={{ y: 6, duration: 180 }}
								class="group flex flex-col gap-3 px-4 py-4 transition-colors sm:flex-row sm:items-start sm:justify-between sm:px-6 {notification.IsRead
									? 'hover:bg-muted/35'
									: 'bg-primary/[0.045] hover:bg-primary/[0.075]'}"
							>
								<button
									type="button"
									class="flex min-w-0 flex-1 items-start gap-3.5 text-left"
									onclick={() => openNotification(notification)}
								>
									<span
										class="mt-0.5 flex h-10 w-10 shrink-0 items-center justify-center rounded-xl border {accent.iconWrap}"
									>
										<TypeIcon class="h-4 w-4" />
									</span>

									<div class="min-w-0 flex-1 space-y-1">
										<div class="flex flex-wrap items-center gap-2">
											{#if !notification.IsRead}
												<span
													class="h-2 w-2 shrink-0 rounded-full bg-danger"
													title="Unread notification"
												></span>
											{/if}
											<p class="text-sm font-semibold text-foreground">{notification.Title}</p>
											<Badge class={accent.badge}>{formatTypeLabel(notification.Type)}</Badge>
										</div>

										<p class="text-sm leading-relaxed text-muted-foreground">
											{notification.Message}
										</p>

										<div class="flex flex-wrap items-center gap-x-3 gap-y-1 pt-0.5 text-xs text-muted-foreground">
											<span class="font-medium text-foreground/75">
												<TimeAgo date={notification.TriggeredAt || notification.CreatedAt || ''} />
											</span>
											<span aria-hidden="true">·</span>
											<span>{formatDateTime(notification.TriggeredAt || notification.CreatedAt)}</span>
											{#if route}
												<span
													class="inline-flex items-center gap-1 font-semibold text-primary group-hover:underline"
												>
													Open module
													<ArrowUpRight class="h-3 w-3" />
												</span>
											{/if}
										</div>
									</div>
								</button>

								{#if canWrite}
									<div class="flex shrink-0 items-center justify-end gap-1 sm:self-center">
										<Button
											variant="ghost"
											size="sm"
											class="h-8 gap-1 px-2.5 text-xs text-muted-foreground hover:text-foreground"
											disabled={Boolean(busyIds[notification.ID])}
											aria-label={notification.IsRead ? 'Mark as unread' : 'Mark as read'}
											title={notification.IsRead ? 'Mark as unread' : 'Mark as read'}
											onclick={(e) => toggleRead(notification, e)}
										>
											{#if notification.IsRead}
												<Mail class="h-3.5 w-3.5" />
												<span class="hidden md:inline">Unread</span>
											{:else}
												<Check class="h-3.5 w-3.5 text-success" />
												<span class="hidden md:inline">Read</span>
											{/if}
										</Button>

										<Button
											variant="ghost"
											size="icon"
											class="h-8 w-8 text-muted-foreground hover:bg-danger/10 hover:text-danger"
											disabled={Boolean(busyIds[notification.ID])}
											aria-label="Delete notification"
											title="Delete notification"
											onclick={(e) => removeNotification(notification, e)}
										>
											<Trash2 class="h-3.5 w-3.5" />
										</Button>
									</div>
								{/if}
							</div>
						{/each}
					</div>
				{/each}
			</div>
		{/if}

		<!-- Pagination Footer -->
		{#if total > 0}
			<div
				class="flex flex-col gap-3 border-t border-border/60 px-4 py-3 text-xs text-muted-foreground sm:flex-row sm:items-center sm:justify-between sm:px-6"
			>
				<p class="num">
					Showing <span class="font-semibold text-foreground">{rangeStart}–{rangeEnd}</span> of
					<span class="font-semibold text-foreground">{total}</span> notifications
				</p>

				<div class="flex flex-wrap items-center gap-3">
					<div class="w-36">
						<Select
							value={String(pageSize)}
							options={pageSizeOptions}
							style="h-9 text-xs"
							onchange={(val) => {
								pageSize = Number(val) || 20;
								currentPage = 1;
								loadInbox({ silent: true });
							}}
						/>
					</div>

					<div class="flex items-center gap-1.5">
						<Button
							variant="outline"
							size="sm"
							class="h-9 px-2.5"
							disabled={currentPage <= 1 || loading}
							onclick={() => {
								currentPage = Math.max(1, currentPage - 1);
								loadInbox({ silent: true });
							}}
							aria-label="Previous page"
						>
							<ChevronLeft class="h-4 w-4" />
						</Button>
						<span class="num px-2 font-medium text-foreground">
							Page {currentPage} of {totalPages}
						</span>
						<Button
							variant="outline"
							size="sm"
							class="h-9 px-2.5"
							disabled={currentPage >= totalPages || loading}
							onclick={() => {
								currentPage = Math.min(totalPages, currentPage + 1);
								loadInbox({ silent: true });
							}}
							aria-label="Next page"
						>
							<ChevronRight class="h-4 w-4" />
						</Button>
					</div>
				</div>
			</div>
		{/if}
	</section>
</div>

<!-- Notification Detail Dialog -->
<Dialog.Root bind:open={detailOpen}>
	<Dialog.Content class="sm:max-w-lg">
		{#if selectedNotification}
			{@const accent = accentForType(selectedNotification.Type)}
			{@const parsedPayload = parsePayload(selectedNotification.Payload)}
			{@const detailRoute = extractRoute(selectedNotification)}
			<Dialog.Header>
				<div class="flex flex-wrap items-center gap-2">
					<Badge class={accent.badge}>{formatTypeLabel(selectedNotification.Type)}</Badge>
					<Badge class={selectedNotification.IsRead ? 'badge-neutral' : 'badge-danger'}>
						{selectedNotification.IsRead ? 'Read' : 'Unread'}
					</Badge>
				</div>
				<Dialog.Title class="mt-2">{selectedNotification.Title}</Dialog.Title>
				<Dialog.Description>
					Triggered {formatDateTime(selectedNotification.TriggeredAt || selectedNotification.CreatedAt)}
				</Dialog.Description>
			</Dialog.Header>

			<div class="space-y-4 py-2">
				<div class="surface-1 rounded-xl p-4 text-sm leading-relaxed text-foreground">
					{selectedNotification.Message}
				</div>

				{#if parsedPayload && Object.keys(parsedPayload).length > 0}
					<div class="space-y-1.5">
						<p class="overline">Details</p>
						<div class="surface-1 divide-y divide-border/50 rounded-xl px-4 py-1 text-xs">
							{#each Object.entries(parsedPayload) as [key, value]}
								<div class="flex items-center justify-between gap-4 py-2">
									<span class="font-medium text-muted-foreground capitalize">{key}</span>
									<span class="num-mono truncate font-medium text-foreground">
										{typeof value === 'object' ? JSON.stringify(value) : String(value)}
									</span>
								</div>
							{/each}
						</div>
					</div>
				{/if}
			</div>

			<Dialog.Footer class="gap-2">
				{#if canWrite}
					<Button
						variant="outline"
						onclick={() => selectedNotification && toggleRead(selectedNotification)}
					>
						{selectedNotification.IsRead ? 'Mark as unread' : 'Mark as read'}
					</Button>
				{/if}
				{#if detailRoute}
					<Button
						class="btn-soothe gap-1.5"
						onclick={() => {
							detailOpen = false;
							goto(resolve(detailRoute as '/'));
						}}
					>
						Open module
						<ArrowUpRight class="h-4 w-4" />
					</Button>
				{:else}
					<Button variant="secondary" onclick={() => (detailOpen = false)}>Close</Button>
				{/if}
			</Dialog.Footer>
		{/if}
	</Dialog.Content>
</Dialog.Root>
