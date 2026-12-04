import { writable } from 'svelte/store';
import { browser } from '$app/environment';
import type { AxiosError, AxiosInstance } from 'axios';

export interface OfflineCheckoutSummary {
	offlineOrderRef: string;
	terminalId: string;
	total: number;
	itemCount: number;
	itemsPreview: string;
	paymentMethod: string;
	customerName?: string;
	occurredAt: string;
}

export interface QueuedMutation {
	id: string;
	method: 'POST' | 'PUT' | 'PATCH' | 'DELETE';
	url: string;
	data?: unknown;
	headers?: Record<string, string>;
	summary?: OfflineCheckoutSummary;
	timestamp: number;
	retries: number;
}

export interface ConflictEntry extends QueuedMutation {
	errorStatus: number;
	errorMessage: string;
	failedAt: number;
}

export interface SyncQueueResult {
	synced: number;
	reconciled: number;
	conflicts: number;
	failed: number;
}

const DB_NAME = 'quantify-offline';
const DB_VERSION = 2;
const STORE_MUTATIONS = 'mutations';
const STORE_CONFLICTS = 'conflicts';

export const pendingCount = writable(0);
export const conflictCount = writable(0);
export const pendingItems = writable<QueuedMutation[]>([]);
export const conflictItems = writable<ConflictEntry[]>([]);
export const isSyncing = writable(false);
export const offlineDrawerOpen = writable(false);
export const offlineDrawerTab = writable<'conflicts' | 'pending' | 'cache'>('pending');

export function openOfflineDrawer(tab: 'conflicts' | 'pending' | 'cache' = 'pending'): void {
	offlineDrawerTab.set(tab);
	offlineDrawerOpen.set(true);
}

function openDB(): Promise<IDBDatabase> {
	return new Promise((resolve, reject) => {
		if (!browser || typeof indexedDB === 'undefined') {
			reject(new Error('IndexedDB unavailable'));
			return;
		}
		const req = indexedDB.open(DB_NAME, DB_VERSION);
		req.onupgradeneeded = () => {
			const db = req.result;
			if (!db.objectStoreNames.contains(STORE_MUTATIONS)) {
				db.createObjectStore(STORE_MUTATIONS, { keyPath: 'id' });
			}
			if (!db.objectStoreNames.contains(STORE_CONFLICTS)) {
				db.createObjectStore(STORE_CONFLICTS, { keyPath: 'id' });
			}
		};
		req.onsuccess = () => resolve(req.result);
		req.onerror = () => reject(req.error);
	});
}

function extractErrorMessage(err: unknown): string {
	const axiosErr = err as AxiosError<{ error?: string; message?: string }>;
	return (
		axiosErr?.response?.data?.error ||
		axiosErr?.response?.data?.message ||
		axiosErr?.message ||
		'Server rejected offline checkout'
	);
}

export async function enqueue(
	mutation: Omit<QueuedMutation, 'id' | 'timestamp' | 'retries'>
): Promise<QueuedMutation> {
	const db = await openDB();
	const id = crypto.randomUUID();
	const headers = {
		...mutation.headers,
		// Replays must carry the exact same key so checkout is idempotent.
		'Idempotency-Key': mutation.headers?.['Idempotency-Key'] || id
	};
	const entry: QueuedMutation = {
		...mutation,
		headers,
		id,
		timestamp: Date.now(),
		retries: 0
	};
	await new Promise<void>((resolve, reject) => {
		const tx = db.transaction(STORE_MUTATIONS, 'readwrite');
		tx.objectStore(STORE_MUTATIONS).add(entry);
		tx.oncomplete = () => resolve();
		tx.onerror = () => reject(tx.error);
	});
	await updateCount();
	return entry;
}

export async function getAll(): Promise<QueuedMutation[]> {
	if (!browser) return [];
	try {
		const db = await openDB();
		return await new Promise<QueuedMutation[]>((resolve, reject) => {
			const req = db.transaction(STORE_MUTATIONS).objectStore(STORE_MUTATIONS).getAll();
			req.onsuccess = () =>
				resolve(
					((req.result as QueuedMutation[]) ?? []).sort((a, b) => a.timestamp - b.timestamp)
				);
			req.onerror = () => reject(req.error);
		});
	} catch {
		return [];
	}
}

export async function getAllConflicts(): Promise<ConflictEntry[]> {
	if (!browser) return [];
	try {
		const db = await openDB();
		return await new Promise<ConflictEntry[]>((resolve, reject) => {
			const req = db.transaction(STORE_CONFLICTS).objectStore(STORE_CONFLICTS).getAll();
			req.onsuccess = () =>
				resolve(((req.result as ConflictEntry[]) ?? []).sort((a, b) => b.failedAt - a.failedAt));
			req.onerror = () => reject(req.error);
		});
	} catch {
		return [];
	}
}

export async function remove(id: string): Promise<void> {
	const db = await openDB();
	await new Promise<void>((resolve) => {
		const tx = db.transaction(STORE_MUTATIONS, 'readwrite');
		tx.objectStore(STORE_MUTATIONS).delete(id);
		tx.oncomplete = () => resolve();
	});
	await updateCount();
}

async function moveToConflicts(
	mutation: QueuedMutation,
	errorStatus: number,
	errorMessage: string
): Promise<void> {
	const db = await openDB();
	const entry: ConflictEntry = {
		...mutation,
		retries: (mutation.retries ?? 0) + 1,
		errorStatus,
		errorMessage,
		failedAt: Date.now()
	};
	await new Promise<void>((resolve, reject) => {
		const tx = db.transaction([STORE_MUTATIONS, STORE_CONFLICTS], 'readwrite');
		tx.objectStore(STORE_MUTATIONS).delete(mutation.id);
		tx.objectStore(STORE_CONFLICTS).put(entry);
		tx.oncomplete = () => resolve();
		tx.onerror = () => reject(tx.error);
	});
	await updateCount();
}

export async function discardConflict(id: string): Promise<void> {
	const db = await openDB();
	await new Promise<void>((resolve) => {
		const tx = db.transaction(STORE_CONFLICTS, 'readwrite');
		tx.objectStore(STORE_CONFLICTS).delete(id);
		tx.oncomplete = () => resolve();
	});
	await updateCount();
}

export async function retryConflict(
	id: string,
	axiosInstance: AxiosInstance
): Promise<{ ok: boolean; oversold?: boolean; error?: string }> {
	const conflicts = await getAllConflicts();
	const entry = conflicts.find((c) => c.id === id);
	if (!entry) return { ok: false, error: 'Conflict entry not found' };

	try {
		const res = await axiosInstance.request<{ oversold?: boolean }>({
			method: entry.method,
			url: entry.url,
			data: entry.data,
			headers: { ...entry.headers, 'X-Offline-Replay': 'true' }
		});
		await discardConflict(id);
		return { ok: true, oversold: Boolean(res?.data?.oversold) };
	} catch (e) {
		const status = (e as AxiosError)?.response?.status ?? 0;
		const message = extractErrorMessage(e);
		const db = await openDB();
		await new Promise<void>((resolve) => {
			const tx = db.transaction(STORE_CONFLICTS, 'readwrite');
			tx.objectStore(STORE_CONFLICTS).put({
				...entry,
				retries: (entry.retries ?? 0) + 1,
				errorStatus: status,
				errorMessage: message,
				failedAt: Date.now()
			});
			tx.oncomplete = () => resolve();
		});
		await updateCount();
		return { ok: false, error: message };
	}
}

export async function retryAllConflicts(
	axiosInstance: AxiosInstance
): Promise<{ resolved: number; reconciled: number; remaining: number }> {
	const conflicts = await getAllConflicts();
	let resolved = 0;
	let reconciled = 0;
	let remaining = 0;
	for (const c of conflicts) {
		const res = await retryConflict(c.id, axiosInstance);
		if (res.ok) {
			resolved++;
			if (res.oversold) reconciled++;
		} else {
			remaining++;
		}
	}
	return { resolved, reconciled, remaining };
}

export async function exportConflictsJson(): Promise<void> {
	if (!browser) return;
	const conflicts = await getAllConflicts();
	const blob = new Blob([JSON.stringify(conflicts, null, 2)], { type: 'application/json' });
	const url = URL.createObjectURL(blob);
	const a = document.createElement('a');
	a.href = url;
	a.download = `quantify-offline-conflicts-${new Date().toISOString().slice(0, 10)}.json`;
	document.body.appendChild(a);
	a.click();
	a.remove();
	URL.revokeObjectURL(url);
}

export async function updateCount(): Promise<void> {
	if (!browser) return;
	const [allPending, allConflicts] = await Promise.all([getAll(), getAllConflicts()]);
	pendingItems.set(allPending);
	conflictItems.set(allConflicts);
	pendingCount.set(allPending.length);
	conflictCount.set(allConflicts.length);
}

let activeSync: Promise<SyncQueueResult> | null = null;

export function syncQueue(axiosInstance: AxiosInstance): Promise<SyncQueueResult> {
	if (activeSync) return activeSync;
	isSyncing.set(true);
	activeSync = (async () => {
		const queue = await getAll();
		let synced = 0;
		let reconciled = 0;
		let conflicts = 0;
		let failed = 0;
		// Replay in chronological order so dependent checkouts settle deterministically.
		for (const mutation of queue) {
			try {
				const res = await axiosInstance.request<{ oversold?: boolean }>({
					method: mutation.method,
					url: mutation.url,
					data: mutation.data,
					headers: { ...mutation.headers, 'X-Offline-Replay': 'true' }
				});
				await remove(mutation.id);
				synced++;
				if (res?.data?.oversold) {
					reconciled++;
				}
			} catch (e) {
				const status = (e as AxiosError)?.response?.status;
				if (
					status &&
					status >= 400 &&
					status < 500 &&
					status !== 401 &&
					status !== 408 &&
					status !== 429
				) {
					// Never silently drop a completed offline sale! Move it to the
					// operator-visible Conflict Queue so it can be inspected, retried,
					// exported, or manually reconciled.
					await moveToConflicts(mutation, status, extractErrorMessage(e));
					conflicts++;
				} else {
					// Network, auth, throttling, and 5xx errors stay queued for retry.
					failed++;
				}
			}
		}
		await updateCount();
		return { synced, reconciled, conflicts, failed };
	})().finally(() => {
		activeSync = null;
		isSyncing.set(false);
	});
	return activeSync;
}

if (browser) void updateCount();
