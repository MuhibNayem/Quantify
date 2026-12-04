<script lang="ts">
	import { onMount } from 'svelte';
	import { notifications } from '$lib/stores/notifications';
	import { auth, checkUserPermission } from '$lib/stores/auth';
	import type { Notification } from '$lib/types';
	import { notificationsApi } from '$lib/api/resources';
	import { optimistic } from '$lib/optimistic';
	import { Popover, PopoverTrigger, PopoverContent } from '$lib/components/ui/popover';
	import { Button } from '$lib/components/ui/button';
	import { Badge } from '$lib/components/ui/badge';
	import { Skeleton } from '$lib/components/ui/skeleton';
	import { ArrowRight, Bell, CheckCheck, Loader2, RefreshCcw } from 'lucide-svelte';
	import { toast } from 'svelte-sonner';
	import TimeAgo from '$lib/components/ui/time-ago.svelte';
	import EmptyState from '$lib/components/ui/empty-state.svelte';

	let popoverOpen = $state(false);
	const canReadNotifications = $derived(
		checkUserPermission($auth.user, $auth.permissions ?? [], 'notifications.read')
	);
	const canWriteNotifications = $derived(
		checkUserPermission($auth.user, $auth.permissions ?? [], 'notifications.write')
	);

	const handleMarkAll = async () => {
		if (!canWriteNotifications) {
			toast.error('Permission denied', { description: 'You cannot manage notifications.' });
			return;
		}
		const userId = $auth.user?.ID;
		if (!userId) return;

		const previousItems = $notifications.items.map((i) => ({ ...i }));
		const previousUnread = $notifications.unreadCount;

		try {
			await optimistic(
				() => {
					notifications.update((state) => ({
						...state,
						items: state.items.map((item) =>
							item.IsRead ? item : { ...item, IsRead: true, ReadAt: new Date().toISOString() }
						),
						unreadCount: 0
					}));
				},
				() => {
					notifications.update((state) => ({
						...state,
						items: previousItems,
						unreadCount: previousUnread
					}));
				},
				() => notificationsApi.markAllRead(userId),
				{ success: 'Notifications cleared', error: 'Failed to mark notifications' }
			);
		} catch {
			// optimistic() already rolled back and toasted
		}
	};

	const handleMarkRead = async (notificationId: number) => {
		if (!canWriteNotifications) return;
		const userId = $auth.user?.ID;
		if (!userId) return;

		const target = $notifications.items.find((n) => n.ID === notificationId);
		const wasUnread = target ? !target.IsRead : false;

		try {
			await optimistic(
				() => {
					notifications.update((state) => {
						const items = state.items.map((item) =>
							item.ID === notificationId && !item.IsRead
								? { ...item, IsRead: true, ReadAt: new Date().toISOString() }
								: item
						);
						return {
							...state,
							items,
							unreadCount: Math.max(0, state.unreadCount - (wasUnread ? 1 : 0))
						};
					});
				},
				() => {
					if (!wasUnread) return;
					notifications.update((state) => {
						const items = state.items.map((item) =>
							item.ID === notificationId ? { ...item, IsRead: false, ReadAt: null } : item
						);
						return { ...state, items, unreadCount: state.unreadCount + 1 };
					});
				},
				() => notificationsApi.markRead(userId, notificationId),
				{ success: 'Marked as read', error: 'Failed to mark notification' }
			);
		} catch {
			// optimistic() already rolled back and toasted
		}
	};

	import { goto } from '$app/navigation';
	import { resolve } from '$app/paths';

	const handleRefresh = async () => {
		try {
			await notifications.refresh();
			toast.success('Notifications synced');
		} catch (error: unknown) {
			const respErr = error as { response?: { data?: { error?: string } }; message?: string };
			const message =
				respErr?.response?.data?.error || respErr?.message || 'Unable to refresh notifications';
			toast.error('Refresh failed', { description: message });
		}
	};

	const handleNotificationClick = async (notification: Notification) => {
		// 1. Mark as read
		if (!notification.IsRead) {
			await handleMarkRead(notification.ID);
		}

		// 2. Deep link if route exists
		if (notification.Payload) {
			try {
				const payload = JSON.parse(notification.Payload);
				if (typeof payload.route === 'string' && payload.route.startsWith('/')) {
					// Note: lowercase 'route' from JSON tag
					popoverOpen = false; // Close popover
					await goto(resolve(payload.route as '/'));
				}
			} catch (e) {
				console.error('Failed to parse notification payload', e);
			}
		}
	};

	const notificationAccent = (type: string) => {
		switch (type) {
			case 'ALERT':
			case 'LOW_STOCK':
			case 'EXPIRY_ALERT':
				return 'badge-warning';
			case 'OUT_OF_STOCK':
				return 'badge-danger';
			case 'RETURN_REQUESTED':
			case 'RETURN_UPDATED':
			case 'SYSTEM':
				return 'badge-info';
			case 'BULK_JOB_STATUS':
				return 'badge-success';
			default:
				return 'badge-neutral';
		}
	};

	const formatNotificationType = (type: string) =>
		type
			.split('_')
			.filter(Boolean)
			.map((w) => w.charAt(0).toUpperCase() + w.slice(1).toLowerCase())
			.join(' ');

	onMount(() => {
		// ensures store is initialised when component mounts
		notifications.refresh().catch(() => {
			// refresh is already invoked via auth trigger; ignore errors here
		});
	});
</script>

{#if canReadNotifications}
	<Popover bind:open={popoverOpen}>
		<PopoverTrigger>
			{#snippet child({ props })}
				<Button
					{...props}
					variant="ghost"
					size="icon"
					class="relative transition-colors"
					aria-label="Notifications"
				>
					<Bell class="h-4 w-4 text-muted-foreground" />
					{#if $notifications.unreadCount > 0}
						<span
							class="num absolute -top-1 -right-1 flex h-5 min-w-[1.35rem] items-center justify-center rounded-full bg-danger px-1 text-[0.65rem] font-semibold text-destructive-foreground shadow-sm"
						>
							{$notifications.unreadCount > 9 ? '9+' : $notifications.unreadCount}
						</span>
					{/if}
				</Button>
			{/snippet}
		</PopoverTrigger>
		<PopoverContent class="w-[360px] rounded-xl p-0">
			<div class="flex items-center justify-between border-b border-border px-4 py-3">
				<div>
					<p class="text-sm font-semibold text-foreground">Notifications</p>
					<p class="text-xs text-muted-foreground">Real-time updates tailored for you</p>
				</div>
				<div class="flex items-center gap-2">
					<Button
						variant="ghost"
						size="icon"
						class="h-8 w-8 rounded-md"
						onclick={handleRefresh}
						aria-label="Refresh notifications"
					>
						{#if $notifications.loading}
							<Loader2 class="h-4 w-4 animate-spin text-muted-foreground" />
						{:else}
							<RefreshCcw class="h-4 w-4 text-muted-foreground" />
						{/if}
					</Button>
					{#if canWriteNotifications}
						<Button
							variant="ghost"
							size="sm"
							class="rounded-md px-3 text-muted-foreground"
							onclick={handleMarkAll}
							disabled={$notifications.unreadCount === 0 || $notifications.loading}
						>
							<CheckCheck class="mr-1 h-4 w-4 text-success" /> Mark all
						</Button>
					{/if}
				</div>
			</div>

			<div class="custom-scrollbar max-h-[24rem] divide-y divide-border overflow-y-auto">
				{#if $notifications.loading && $notifications.items.length === 0}
					{#each [0, 1, 2] as idx (idx)}
						<div class="space-y-2 p-4" aria-hidden="true">
							<Skeleton class="h-3 w-1/3" />
							<Skeleton class="h-4 w-4/5" />
							<Skeleton class="h-4 w-1/2" />
						</div>
					{/each}
				{:else if $notifications.items.length === 0}
					<EmptyState
						icon={Bell}
						title="You're all caught up"
						description="No new notifications at the moment."
					/>
				{:else}
					{#each $notifications.items as notification (notification.ID)}
						<button
							type="button"
							class={`w-full p-4 text-left transition-colors hover:bg-muted/60 ${
								notification.IsRead ? 'bg-transparent' : 'bg-primary/[0.05]'
							}`}
							onclick={() => handleNotificationClick(notification)}
						>
							<div class="flex items-start justify-between gap-2">
								<div class="flex items-center gap-2">
									<Badge class={notificationAccent(notification.Type)}
										>{formatNotificationType(notification.Type)}</Badge
									>
									<span class="text-xs text-muted-foreground"
										><TimeAgo date={notification.TriggeredAt} /></span
									>
								</div>
								{#if !notification.IsRead}
									<span class="mt-1 h-2 w-2 rounded-full bg-danger"></span>
								{/if}
							</div>
							<p class="mt-2 text-sm font-semibold text-foreground">{notification.Title}</p>
							<p class="line-clamp-2 text-sm text-muted-foreground">{notification.Message}</p>
						</button>
					{/each}
				{/if}
			</div>

			{#if $notifications.error}
				<div class="border-t border-danger/25 bg-danger/10 px-4 py-2 text-xs text-danger">
					{$notifications.error}
				</div>
			{/if}

			<div class="border-t border-border/70 p-2">
				<button
					type="button"
					class="flex w-full items-center justify-center gap-1.5 rounded-lg px-3 py-2 text-xs font-semibold text-primary transition-colors hover:bg-primary/10"
					onclick={() => {
						popoverOpen = false;
						goto('/notifications');
					}}
				>
					View all in Notification Center
					<ArrowRight class="h-3.5 w-3.5" />
				</button>
			</div>
		</PopoverContent>
	</Popover>
{/if}
