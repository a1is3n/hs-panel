import { goto } from '$app/navigation';
import { session, setSession, type SessionInfo } from './session.svelte.ts';

/** Error with the server's stable error code (translated by the UI). */
export class ApiError extends Error {
	constructor(
		public status: number,
		public code: string,
		public retryAfter?: number,
		/** Headscale's own explanation, when it rejected a change. */
		public detail?: string,
		public body?: Record<string, unknown>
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
	let body: Record<string, unknown> | undefined;
	try {
		body = (await res.json()) as Record<string, unknown>;
		if (typeof body.error === 'string') code = body.error;
	} catch {
		/* non-JSON error body */
	}
	if (res.status === 401 && !o.noRedirect && path !== '/auth/login') {
		setSession(null);
		const next = location.pathname + location.search;
		await goto('/login?next=' + encodeURIComponent(next));
	}
	const ra = Number(res.headers.get('Retry-After'));
	const detail = typeof body?.message === 'string' ? body.message : undefined;
	throw new ApiError(
		res.status,
		code,
		Number.isFinite(ra) && ra > 0 ? ra : undefined,
		detail,
		body
	);
}

// ---- auth ----

export const login = (username: string, password: string) =>
	api<SessionInfo>('/auth/login', {
		method: 'POST',
		body: { username, password }
	});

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

// ---- Headscale objects ----

export interface UserRef {
	id: number;
	name: string;
}

export interface NodeExtra {
	hostname?: string;
	os?: string;
	os_version?: string;
	client_version?: string;
	device_model?: string;
	endpoints?: string[];
	updated_at?: string;
}

export interface Node {
	id: number;
	name: string;
	user: UserRef;
	ips: string[];
	online: boolean;
	last_seen: string | null;
	expiry: string | null;
	expired: boolean;
	created_at: string | null;
	register_method: string;
	tags: string[];
	approved_routes: string[];
	available_routes: string[];
	subnet_routes: string[];
	extra?: NodeExtra;
	location?: Place;
	version_status?: 'current' | 'outdated' | 'unknown';
}

export interface User {
	id: number;
	name: string;
	display_name: string;
	email: string;
	provider: string;
	created_at: string | null;
	node_count: number;
}

export interface PreAuthKey {
	id: number;
	user: UserRef | null;
	reusable: boolean;
	ephemeral: boolean;
	used: boolean;
	expiration: string | null;
	expired: boolean;
	created_at: string | null;
	tags: string[];
}

export interface CreatedPreAuthKey {
	key: PreAuthKey;
	secret: string;
	commands?: Record<string, string>;
}

export interface ApiKey {
	id: number;
	prefix: string;
	expiration: string | null;
	expired: boolean;
	created_at: string | null;
	last_seen: string | null;
	current: boolean;
}

export interface Route {
	node_id: number;
	node_name: string;
	user: UserRef;
	online: boolean;
	prefix: string;
	exit_node: boolean;
	advertised: boolean;
	approved: boolean;
	serving: boolean;
}

const post = <T>(path: string, body?: unknown) => api<T>(path, { method: 'POST', body });
const put = <T>(path: string, body: unknown) => api<T>(path, { method: 'PUT', body });
const del = (path: string) => api<void>(path, { method: 'DELETE' });

export const nodes = {
	list: () => api<{ nodes: Node[]; at: string }>('/nodes').then((r) => r.nodes),
	get: (id: number) => api<Node>(`/nodes/${id}`),
	rename: (id: number, name: string) => post<Node>(`/nodes/${id}/rename`, { name }),
	expire: (id: number) => post<Node>(`/nodes/${id}/expire`),
	ping: (id: number) => post<PingResult>(`/nodes/${id}/ping`),
	remove: (id: number) => del(`/nodes/${id}`),
	setTags: (id: number, tags: string[]) => put<Node>(`/nodes/${id}/tags`, { tags }),
	setRoutes: (id: number, routes: string[]) => put<Node>(`/nodes/${id}/routes`, { routes }),
	register: (user: string, auth_id: string) => post<Node>('/nodes/register', { user, auth_id })
};

export const users = {
	list: () => api<{ users: User[] }>('/users').then((r) => r.users),
	create: (name: string, display_name: string, email: string) =>
		post<User>('/users', { name, display_name, email }),
	rename: (id: number, name: string) => post<User>(`/users/${id}/rename`, { name }),
	remove: (id: number) => del(`/users/${id}`)
};

export const preAuthKeys = {
	list: () => api<{ keys: PreAuthKey[] }>('/preauthkeys').then((r) => r.keys),
	create: (o: {
		user_id: number;
		reusable: boolean;
		ephemeral: boolean;
		expires_in: string;
		tags: string[];
	}) => post<CreatedPreAuthKey>('/preauthkeys', o),
	expire: (id: number) => post<void>(`/preauthkeys/${id}/expire`),
	remove: (id: number) => del(`/preauthkeys/${id}`)
};

export const apiKeys = {
	list: () => api<{ keys: ApiKey[] }>('/apikeys').then((r) => r.keys),
	expire: (prefix: string) => post<void>(`/apikeys/${encodeURIComponent(prefix)}/expire`),
	remove: (prefix: string) => del(`/apikeys/${encodeURIComponent(prefix)}`)
};

export const listRoutes = () => api<{ routes: Route[] }>('/routes').then((r) => r.routes);

// ---- policy ----

export interface Policy {
	policy: string;
	sha256: string;
	updated_at: string | null;
	editable: boolean;
}

export interface PolicyVersion {
	id: number;
	at: string;
	actor: string;
	source: 'panel' | 'restore' | 'external';
	sha256: string;
	size: number;
	note: string;
	policy?: string;
}

export const policy = {
	get: () => api<Policy>('/policy'),
	check: (text: string) => post<{ ok: boolean }>('/policy/check', { policy: text }),
	save: (text: string, base_sha256: string, note: string) =>
		put<{ policy?: Policy; unchanged?: boolean; version?: number }>('/policy', {
			policy: text,
			base_sha256,
			note
		}),
	versions: () => api<{ versions: PolicyVersion[] }>('/policy/versions').then((r) => r.versions),
	version: (id: number) => api<PolicyVersion>(`/policy/versions/${id}`),
	restore: (id: number, base_sha256: string) =>
		post<{ policy?: Policy; unchanged?: boolean }>(`/policy/versions/${id}/restore`, {
			base_sha256
		})
};

// ---- node events ----

export type NodeEventType =
	'added' | 'removed' | 'online' | 'offline' | 'renamed' | 'endpoints' | 'client_version' | 'os';

export interface NodeEvent {
	id: number;
	at: string;
	node_id: number;
	node_name: string;
	user: string;
	type: NodeEventType;
	old: string;
	new: string;
}

export const listEvents = (q: {
	node?: number;
	types?: string[];
	before?: number;
	limit?: number;
}) => {
	const p = new URLSearchParams();
	if (q.node) p.set('node', String(q.node));
	if (q.types?.length) p.set('type', q.types.join(','));
	if (q.before) p.set('before', String(q.before));
	p.set('limit', String(q.limit ?? 100));
	return api<{ events: NodeEvent[] }>('/events?' + p).then((r) => r.events);
};

// ---- ping ----

export interface PingResult {
	status: 'ok' | 'timeout' | 'not_connected';
	latency_ms?: number;
}

// ---- reports ----

export type PlaceKind = 'office' | 'branch' | 'vpn' | 'other' | 'outside' | 'unknown';

export interface Place {
	name?: string;
	kind: PlaceKind;
	online_unexpected?: boolean;
}

export interface LocationRow {
	name: string;
	kind: PlaceKind;
	online_unexpected: boolean;
	total: number;
	online: number;
}

export interface LocationReport {
	at: string;
	configured: boolean;
	database: boolean;
	locations: LocationRow[];
	kinds: Partial<Record<PlaceKind, LocationRow>>;
	unexpected: Node[];
}

export interface StaleRow {
	node: Node;
	/** -1 for a node never seen. */
	offline_days: number;
	remove: boolean;
}

export interface DuplicateRow {
	keep: Node;
	older: Node;
	match_keep: string;
	match_older: string;
	same_user: boolean;
}

export interface CleanupReport {
	at: string;
	warn_days: number;
	remove_days: number;
	duplicate_days: number;
	backups_enabled: boolean;
	stale: StaleRow[];
	duplicates: DuplicateRow[];
}

export interface CleanupResult {
	backup: string;
	results: { id: number; name: string; ok: boolean; error?: string }[];
}

export interface Count {
	key: string;
	count: number;
}

export interface VersionReport {
	at: string;
	database: boolean;
	latest?: string;
	latest_by_os?: Record<string, string>;
	source?: 'url' | 'pinned';
	checked_at?: string;
	error?: string;
	versions: Count[];
	systems: Count[];
	outdated: { node: Node; latest: string }[];
}

export const reports = {
	locations: () => api<LocationReport>('/reports/locations'),
	cleanup: () => api<CleanupReport>('/reports/cleanup'),
	versions: () => api<VersionReport>('/reports/versions'),
	/** Backs up Headscale's database, then deletes the confirmed nodes. */
	deleteNodes: (nodes: { id: number; name: string }[]) =>
		post<CleanupResult>('/cleanup/delete', { nodes })
};
