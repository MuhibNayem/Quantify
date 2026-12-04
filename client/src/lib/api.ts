// client/src/lib/api.ts
import axios from 'axios';
import { browser } from '$app/environment';
import { auth } from './stores/auth';
import {
	enqueue,
	syncQueue,
	updateCount,
	type OfflineCheckoutSummary,
	type QueuedMutation
} from './offline-queue';

// Default to the same hostname the SPA was loaded from so the session cookies
// are same-site (SameSite=Lax) during local development.
const defaultHost = typeof window !== 'undefined' ? window.location.hostname : 'localhost';
export const API_BASE_URL =
	import.meta.env.VITE_API_BASE_URL || `http://${defaultHost}:8080/api/v1`;
export const AUTH_BASE_URL = import.meta.env.VITE_AUTH_BASE_URL || `${API_BASE_URL}/auth`;

const api = axios.create({
	baseURL: API_BASE_URL,
	// Session cookies are httpOnly; the browser sends them automatically.
	withCredentials: true
});

let refreshPromise: Promise<string | undefined> | null = null;

function runRefreshOnce(): Promise<string | undefined> {
	if (!refreshPromise) {
		refreshPromise = axios
			.post(`${AUTH_BASE_URL}/refresh`, {}, { withCredentials: true })
			.then((res) => {
				const token = typeof res.data?.csrfToken === 'string' ? res.data.csrfToken : undefined;
				setCsrfToken(token);
				return token;
			})
			.finally(() => {
				refreshPromise = null;
			});
	}
	return refreshPromise;
}

function readCookie(name: string): string {
	if (!browser) return '';
	const match = document.cookie.match(new RegExp(`(?:^|; )${name}=([^;]*)`));
	return match ? decodeURIComponent(match[1]) : '';
}

// Memory fallback for cross-subdomain deployments where the CSRF cookie is
// scoped to the API host. Auth responses carry the token explicitly.
let csrfTokenMemory = '';

export function setCsrfToken(token?: string) {
	csrfTokenMemory = token || '';
}

const unsafeMethods = ['POST', 'PUT', 'PATCH', 'DELETE'];

// Attach the double-submit CSRF header. The token itself is a non-secret
// cookie readable by the SPA; the access/refresh tokens are httpOnly.
api.interceptors.request.use(
	(config) => {
		if (unsafeMethods.includes(config.method?.toUpperCase() ?? '')) {
			const csrf = csrfTokenMemory || readCookie('csrf_token');
			if (csrf) config.headers['X-CSRF-Token'] = csrf;
		}
		return config;
	},
	(error) => Promise.reject(error)
);

// Offline mutation queue: only checkout is safe to replay without an
// operator-visible conflict workflow. Other mutations must fail while offline
// rather than being silently applied later.
function isOfflineReplayable(config: { method?: string; url?: string }) {
	return (
		config.method?.toLowerCase() === 'post' &&
		Boolean(config.url?.includes('/sales/checkout'))
	);
}

function extractOfflineSummary(
	headers?: Record<string, unknown>
): OfflineCheckoutSummary | undefined {
	if (!headers) return undefined;
	const raw = headers['X-Offline-Summary'] ?? headers['x-offline-summary'];
	if (typeof raw !== 'string' || !raw) return undefined;
	try {
		return JSON.parse(raw) as OfflineCheckoutSummary;
	} catch {
		return undefined;
	}
}

function stripInternalOfflineHeaders(
	headers?: Record<string, unknown>
): Record<string, string> {
	const clean: Record<string, string> = {};
	if (!headers) return clean;
	for (const [k, v] of Object.entries(headers)) {
		if (k.toLowerCase() === 'x-offline-summary') continue;
		if (typeof v === 'string') clean[k] = v;
	}
	return clean;
}

api.interceptors.request.use(
	async (config) => {
		const isMutation = ['post', 'put', 'patch', 'delete'].includes(
			config.method?.toLowerCase() ?? ''
		);
		if (browser && isOfflineReplayable(config)) {
			if (!config.headers['Idempotency-Key']) {
				config.headers['Idempotency-Key'] = crypto.randomUUID();
			}
		}
		if (browser && !navigator.onLine && isMutation) {
			if (!isOfflineReplayable(config)) {
				return config;
			}
			const rawHeaders = config.headers as unknown as Record<string, unknown>;
			await enqueue({
				method: config.method!.toUpperCase() as QueuedMutation['method'],
				url: config.url!,
				data: typeof config.data === 'string' ? JSON.parse(config.data) : config.data,
				headers: stripInternalOfflineHeaders(rawHeaders),
				summary: extractOfflineSummary(rawHeaders)
			});
			const controller = new AbortController();
			config.signal = controller.signal;
			controller.abort('queued-offline');
		}
		// Never leak internal UI summary header onto the wire when online.
		if (config.headers && 'X-Offline-Summary' in config.headers) {
			delete (config.headers as Record<string, unknown>)['X-Offline-Summary'];
		}
		return config;
	},
	(error) => Promise.reject(error)
);

const isAuthEndpoint = (url?: string) =>
	Boolean(
		url &&
			(url.includes('/auth/login') ||
				url.includes('/auth/refresh') ||
				url.includes('/auth/logout') ||
				url.includes('/auth/forgot-password') ||
				url.includes('/auth/reset-password') ||
				url.includes('/auth/oidc/exchange'))
	);

function redirectToLogin() {
	if (!browser || window.location.pathname.startsWith('/login')) return;
	const returnTo = `${window.location.pathname}${window.location.search}`;
	window.location.assign(`/login?returnTo=${encodeURIComponent(returnTo)}`);
}

api.interceptors.response.use(
	(response) => {
		if (response.data && typeof response.data.csrfToken === 'string') {
			setCsrfToken(response.data.csrfToken);
		}
		return response;
	},
	async (error) => {
		if (axios.isCancel(error) || error?.message === 'queued-offline') {
			return Promise.resolve({
				data: { queued: true, offline: true },
				status: 202,
				statusText: 'Queued Offline',
				headers: {},
				config: error.config
			});
		}

		const originalRequest = error.config;
		if (
			originalRequest &&
			isOfflineReplayable(originalRequest) &&
			!error.response &&
			!originalRequest.headers?.['X-Offline-Replay'] &&
			!originalRequest.headers?.['x-offline-replay']
		) {
			// A transport failure may happen after the server committed the
			// checkout. The same idempotency key makes replay safe. Do not
			// enqueue a mutation that is already a queue replay.
			const rawHeaders = originalRequest.headers as unknown as Record<string, unknown>;
			await enqueue({
				method: 'POST',
				url: originalRequest.url!,
				data:
					typeof originalRequest.data === 'string'
						? JSON.parse(originalRequest.data)
						: originalRequest.data,
				headers: stripInternalOfflineHeaders(rawHeaders),
				summary: extractOfflineSummary(rawHeaders)
			});
			return Promise.resolve({
				data: { queued: true, offline: true, networkError: true },
				status: 202,
				statusText: 'Queued After Transport Error',
				headers: {},
				config: originalRequest
			});
		}
		if (error.response?.status === 401 && originalRequest && !originalRequest._retry) {
			if (isAuthEndpoint(originalRequest.url)) {
				return Promise.reject(error);
			}

			originalRequest._retry = true;
			try {
				// Deduplicate concurrent 401 refreshes so parallel boot requests
				// never stampede /auth/refresh or rotate CSRF out from under each other.
				await runRefreshOnce();
				return api(originalRequest);
			} catch (refreshError) {
				console.error('Session refresh failed:', refreshError);
				await auth.logout();
				redirectToLogin();
			}
		}

		return Promise.reject(error);
	}
);

// Replay queued mutations automatically when connectivity returns, and once
// at startup so a queued checkout is not stranded until the next network event.
if (browser) {
	const replay = async () => {
		await updateCount();
		const result = await syncQueue(api);
		if (result.synced > 0 || result.conflicts > 0 || result.reconciled > 0) {
			window.dispatchEvent(new CustomEvent('offline-sync', { detail: result }));
		}
	};
	window.addEventListener('online', replay);
	if (navigator.onLine) void replay();
}

export default api;
