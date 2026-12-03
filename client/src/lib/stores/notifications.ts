import { browser } from '$app/environment';
import { API_BASE_URL } from '$lib/api';
import { notificationsApi } from '$lib/api/resources';
import type { Notification } from '$lib/types';
import { get, writable } from 'svelte/store';
import { auth, checkUserPermission } from './auth';

type NotificationStoreState = {
	items: Notification[];
	unreadCount: number;
	loading: boolean;
	connected: boolean;
	error: string | null;
};

const deriveDefaultWsUrl = () => {
	const explicit = import.meta.env.VITE_WS_BASE_URL;
	const rawBase = explicit || API_BASE_URL || 'http://localhost:8080/api/v1';
	try {
		const url = new URL(rawBase);
		// Ensure browser hostname matches the SPA origin when both are loopback
		// so SameSite/host-only HttpOnly cookies are actually sent on /ws upgrade.
		if (
			browser &&
			window.location.hostname === 'localhost' &&
			url.hostname === '127.0.0.1'
		) {
			url.hostname = 'localhost';
		}
		url.pathname = '/ws';
		url.search = '';
		url.hash = '';
		if (url.protocol === 'https:') url.protocol = 'wss:';
		else if (url.protocol === 'http:') url.protocol = 'ws:';
		return url.toString();
	} catch {
		const host = browser ? window.location.hostname : 'localhost';
		return `ws://${host}:8080/ws`;
	}
};

const WS_BASE_URL = deriveDefaultWsUrl();
const MAX_NOTIFICATIONS = 25;

const initialState: NotificationStoreState = {
	items: [],
	unreadCount: 0,
	loading: false,
	connected: false,
	error: null
};

function createNotificationStore() {
	const { subscribe, set, update } = writable<NotificationStoreState>(initialState);

	let currentUserId: number | null = null;
	let socket: WebSocket | null = null;
	let reconnectHandle: ReturnType<typeof setTimeout> | null = null;
	let initializing = false;
	let reconnectAttempts = 0;
	let authRejected = false;

	const cleanupSocket = () => {
		if (reconnectHandle) {
			clearTimeout(reconnectHandle);
			reconnectHandle = null;
		}
		if (socket) {
			socket.onclose = null;
			socket.onerror = null;
			socket.onopen = null;
			socket.onmessage = null;
			socket.close();
			socket = null;
		}
	};

	const resetState = () => {
		cleanupSocket();
		set(initialState);
	};

	const fetchNotifications = async () => {
		if (!browser || !currentUserId) return;
		if (initializing) return;
		initializing = true;
		update((state) => ({ ...state, loading: true, error: null }));
		try {
			const [items, count] = await Promise.all([
				notificationsApi.list(currentUserId, { limit: MAX_NOTIFICATIONS }),
				notificationsApi.unreadCount(currentUserId)
			]);
			update((state) => ({
				...state,
				items,
				unreadCount: count,
				loading: false,
				error: null
			}));
		} catch (error: unknown) {
			const respErr = error as { response?: { data?: { error?: string } }; message?: string };
			const message =
				respErr?.response?.data?.error || respErr?.message || 'Unable to load notifications';
			update((state) => ({ ...state, loading: false, error: message }));
		} finally {
			initializing = false;
		}
	};

	const connectSocket = () => {
		if (!browser || !currentUserId) return;

		cleanupSocket();

		let authTimeout: ReturnType<typeof setTimeout> | null = null;

		// The opaque session cookie authenticates the WebSocket handshake. The first
		// message carries no token — it only tells the server to finish auth.
		socket = new WebSocket(WS_BASE_URL);

		socket.onopen = () => {
			socket?.send(JSON.stringify({ type: 'auth' }));
			authTimeout = setTimeout(() => {
				socket?.close();
			}, 5000);
		};

		socket.onclose = () => {
			if (authTimeout) clearTimeout(authTimeout);
			update((state) => ({ ...state, connected: false }));
			if (browser && currentUserId && !authRejected) {
				const delay = Math.min(30000, 1000 * Math.pow(2, reconnectAttempts));
				reconnectAttempts = Math.min(reconnectAttempts + 1, 5);
				reconnectHandle = setTimeout(connectSocket, delay);
			}
		};

		socket.onerror = () => {
			update((state) => ({ ...state, connected: false }));
		};

		socket.onmessage = (event) => {
			try {
				const payload = JSON.parse(event.data);

				if (payload?.type === 'auth_ok') {
					if (authTimeout) clearTimeout(authTimeout);
					reconnectAttempts = 0;
					authRejected = false;
					update((state) => ({ ...state, connected: true }));
					return;
				}

				if (payload?.type === 'auth_error') {
					if (authTimeout) clearTimeout(authTimeout);
					authRejected = true;
					socket?.close();
					return;
				}

				if (browser && payload?.event === 'BULK_JOB_STATUS') {
					window.dispatchEvent(new CustomEvent('bulk-job-status', { detail: payload }));
					return;
				}

				if (
					browser &&
					(payload?.event === 'RETURN_UPDATED' || payload?.event === 'RETURN_REQUESTED')
				) {
					window.dispatchEvent(new CustomEvent('return-updated', { detail: payload }));
					return;
				}

				const notification = payload as Notification;
				update((state) => {
					const nextItems = [
						notification,
						...state.items.filter((item) => item.ID !== notification.ID)
					].slice(0, MAX_NOTIFICATIONS);
					const unreadCount = notification.IsRead ? state.unreadCount : state.unreadCount + 1;
					return { ...state, items: nextItems, unreadCount };
				});
				if (browser) {
					window.dispatchEvent(new CustomEvent('notification-received', { detail: notification }));
				}
			} catch (error) {
				console.error('Failed to parse websocket payload', error);
			}
		};
	};

	const ensureSession = () => {
		if (!browser) return;
		const authState = get(auth);
		const nextUserId = authState.user?.ID ?? null;
		const hasPermission = checkUserPermission(
			authState.user,
			authState.permissions ?? [],
			'notifications.read'
		);

		if (!nextUserId || !hasPermission) {
			currentUserId = null;
			resetState();
			return;
		}

		const userChanged = nextUserId !== currentUserId;
		currentUserId = nextUserId;

		if (userChanged) {
			fetchNotifications();
			connectSocket();
		}
	};

	if (browser) {
		auth.subscribe(() => {
			ensureSession();
		});
		ensureSession();
	}

	const markNotificationRead = async (notificationId: number) => {
		if (!currentUserId) throw new Error('User not authenticated');
		await notificationsApi.markRead(currentUserId, notificationId);
		update((state) => {
			let decrement = 0;
			const items = state.items.map((item) => {
				if (item.ID === notificationId && !item.IsRead) {
					decrement = 1;
					return { ...item, IsRead: true, ReadAt: new Date().toISOString() };
				}
				return item;
			});
			return { ...state, items, unreadCount: Math.max(0, state.unreadCount - decrement) };
		});
	};

	const markNotificationUnread = async (notificationId: number) => {
		if (!currentUserId) throw new Error('User not authenticated');
		await notificationsApi.markUnread(currentUserId, notificationId);
		update((state) => {
			let increment = 0;
			const items = state.items.map((item) => {
				if (item.ID === notificationId && item.IsRead) {
					increment = 1;
					return { ...item, IsRead: false, ReadAt: null };
				}
				return item;
			});
			return { ...state, items, unreadCount: state.unreadCount + increment };
		});
	};

	const markAllAsRead = async () => {
		if (!currentUserId) throw new Error('User not authenticated');
		await notificationsApi.markAllRead(currentUserId);
		update((state) => ({
			...state,
			items: state.items.map((item) =>
				item.IsRead ? item : { ...item, IsRead: true, ReadAt: new Date().toISOString() }
			),
			unreadCount: 0
		}));
	};

	const deleteNotification = async (notificationId: number) => {
		if (!currentUserId) throw new Error('User not authenticated');
		await notificationsApi.remove(currentUserId, notificationId);
		update((state) => {
			const target = state.items.find((item) => item.ID === notificationId);
			const decrement = target && !target.IsRead ? 1 : 0;
			return {
				...state,
				items: state.items.filter((item) => item.ID !== notificationId),
				unreadCount: Math.max(0, state.unreadCount - decrement)
			};
		});
	};

	const clearReadNotifications = async () => {
		if (!currentUserId) throw new Error('User not authenticated');
		const res = await notificationsApi.clearRead(currentUserId);
		update((state) => ({
			...state,
			items: state.items.filter((item) => !item.IsRead)
		}));
		return res;
	};

	const syncUnreadCount = (count: number) => {
		update((state) => ({ ...state, unreadCount: Math.max(0, count) }));
	};

	const refresh = async () => {
		await fetchNotifications();
	};

	return {
		subscribe,
		update,
		markNotificationRead,
		markNotificationUnread,
		markAllAsRead,
		deleteNotification,
		clearReadNotifications,
		syncUnreadCount,
		refresh
	};
}

export const notifications = createNotificationStore();
