import { ApiError } from './api.ts';
import { t, tf } from './i18n/index.svelte.ts';
import type { MessageKey } from './i18n/messages.ts';

const known = new Set([
	'invalid_credentials',
	'no_role',
	'provider_unavailable',
	'cross_origin',
	'csrf',
	'forbidden',
	'not_found',
	'invalid_name',
	'invalid_tag',
	'invalid_route',
	'invalid_expiry',
	'user_or_tags_required',
	'own_api_key',
	'headscale_unavailable',
	'headscale_auth',
	'already_exists',
	'invalid_policy',
	'invalid_policy_text',
	'policy_changed',
	'ping_unavailable',
	'ping_busy',
	'ping_failed',
	'ping_unrecognised',
	'backup_failed',
	'backup_unavailable',
	'node_changed'
]);

/** Human-readable, translated message for an API error. */
export function errorText(e: unknown): string {
	if (e instanceof ApiError) {
		if (e.code === 'rate_limited') return tf('error.rate_limited', { s: e.retryAfter ?? 60 });
		if (e.code === 'user_has_nodes')
			return tf('error.user_has_nodes', { n: Number(e.body?.nodes ?? 0) });
		// Headscale explained why it refused the change; show its words.
		if (e.detail && !known.has(e.code)) return tf('error.headscale', { msg: e.detail });
		if (e.detail) return `${t(('error.' + e.code) as MessageKey)} (${e.detail})`;
		if (known.has(e.code)) return t(('error.' + e.code) as MessageKey);
		return tf('error.generic', { code: e.code });
	}
	return tf('error.generic', {
		code: e instanceof Error ? e.message : String(e)
	});
}
