import { goto } from '$app/navigation';
import { session, setSession, type SessionInfo } from './session.svelte.ts';

/** Error with the server's stable error code (translated by the UI). */
export class ApiError extends Error {
	constructor(
		public status: number,
		public code: string,
		public retryAfter?: number
	) {
		super(code);
	}
}

interface Options {
	method?: string;
	body?: unknown;
	signal?: AbortSignal;
	/** Statuses that carry a normal body (e.g. 503 for health). */
	okStatuses?: number[];
	/** Do not redirect to /login on 401 (used by the session probe). */
	noRedirect?: boolean;
}

export async function api<T>(path: string, o: Options = {}): Promise<T> {
	const headers: Record<string, string> = { Accept: 'application/json' };
	const method = o.method ?? 'GET';
	if (o.body !== undefined) headers['Content-Type'] = 'application/json';
	if (method !== 'GET' && session.info) headers['X-CSRF-Token'] = session.info.csrf_token;

	const res = await fetch('/api/v1' + path, {
		method,
		headers,
		body: o.body === undefined ? undefined : JSON.stringify(o.body),
		signal: o.signal,
		credentials: 'same-origin'
	});

	if (res.ok || o.okStatuses?.includes(res.status)) {
		return res.status === 204 ? (undefined as T) : ((await res.json()) as T);
	}
	let code = 'http_' + res.status;
	try {
		code = ((await res.json()) as { error?: string }).error ?? code;
	} catch {
		/* non-JSON error body */
	}
	if (res.status === 401 && !o.noRedirect && path !== '/auth/login') {
		setSession(null);
		const next = location.pathname + location.search;
		await goto('/login?next=' + encodeURIComponent(next));
	}
	const ra = Number(res.headers.get('Retry-After'));
	throw new ApiError(res.status, code, Number.isFinite(ra) && ra > 0 ? ra : undefined);
}

// ---- auth ----

export const login = (username: string, password: string) =>
	api<SessionInfo>('/auth/login', { method: 'POST', body: { username, password } });

export const logout = () => api<void>('/auth/logout', { method: 'POST' });

export const me = () => api<SessionInfo>('/auth/me', { noRedirect: true });

// ---- health ----

export interface HeadscaleHealth {
	grpc_ok: boolean;
	database_ok: boolean;
	grpc_latency_ns: number;
	version?: string;
	error?: string;
}

export interface HealthReport {
	ok: boolean;
	panel_version: string;
	headscale: HeadscaleHealth;
	database?: { ok: boolean; nodes: number; error?: string };
	time: string;
}

/** GET /health. 503 still carries a report body. */
export const getHealth = (signal?: AbortSignal) =>
	api<HealthReport>('/health', { signal, okStatuses: [503] });

// ---- audit ----

export interface AuditEntry {
	id: number;
	at: string;
	actor: string;
	role: string;
	action: string;
	target: string;
	result: 'ok' | 'denied' | 'failed' | 'error';
	detail: Record<string, unknown>;
	ip: string;
}

export const listAudit = (before?: number, limit = 100) => {
	const q = new URLSearchParams({ limit: String(limit) });
	if (before) q.set('before', String(before));
	return api<{ entries: AuditEntry[] }>('/audit?' + q);
};
