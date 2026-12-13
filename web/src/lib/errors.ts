import { ApiError } from './api.ts';
import { t, tf } from './i18n/index.svelte.ts';
import type { MessageKey } from './i18n/messages.ts';

const known = new Set([
	'invalid_credentials',
	'no_role',
	'provider_unavailable',
	'cross_origin',
	'csrf',
	'forbidden'
]);

/** Human-readable, translated message for an API error. */
export function errorText(e: unknown): string {
	if (e instanceof ApiError) {
		if (e.code === 'rate_limited') return tf('error.rate_limited', { s: e.retryAfter ?? 60 });
		if (known.has(e.code)) return t(('error.' + e.code) as MessageKey);
		return tf('error.generic', { code: e.code });
	}
	return tf('error.generic', { code: e instanceof Error ? e.message : String(e) });
}
