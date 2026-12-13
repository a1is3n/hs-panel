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

/** GET /api/v1/health. 503 still carries a report body. */
export async function getHealth(signal?: AbortSignal): Promise<HealthReport> {
	const res = await fetch('/api/v1/health', { signal, headers: { Accept: 'application/json' } });
	if (!res.ok && res.status !== 503) throw new Error(`HTTP ${res.status}`);
	return (await res.json()) as HealthReport;
}
