<script lang="ts">
	import { nodes as nodesApi, type PingResult } from '#lib/api.ts';
	import { errorText } from '#lib/errors.ts';
	import { t, tf } from '#lib/i18n/index.svelte.ts';

	let { nodeId }: { nodeId: number } = $props();

	let busy = $state(false);
	let result = $state<PingResult | null>(null);
	let error = $state('');

	async function check() {
		busy = true;
		result = null;
		error = '';
		try {
			result = await nodesApi.ping(nodeId);
		} catch (e) {
			error = errorText(e);
		} finally {
			busy = false;
		}
	}
</script>

<div class="mt-2 mb-4 flex flex-wrap items-center gap-3" data-testid="ping-check">
	<button class="btn-sm" onclick={check} disabled={busy} title={t('nodes.pingHelp')}>
		{busy ? t('nodes.pinging') : t('nodes.ping')}
	</button>
	{#if result?.status === 'ok'}
		<span class="text-sm text-emerald-700" role="status"
			>{tf('nodes.pingOK', { ms: result.latency_ms ?? 0 })}</span
		>
	{:else if result?.status === 'timeout'}
		<span class="text-sm text-amber-700" role="status">{t('nodes.pingTimeout')}</span>
	{:else if result?.status === 'not_connected'}
		<span class="text-sm text-slate-600" role="status">{t('nodes.pingNotConnected')}</span>
	{:else if error}
		<span class="text-sm text-red-700" role="alert">{error}</span>
	{/if}
</div>
