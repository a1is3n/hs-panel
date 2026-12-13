<script lang="ts">
	import { live } from '#lib/live.svelte.ts';
	import { t } from '#lib/i18n/index.svelte.ts';
	import Time from './Time.svelte';
</script>

<span class="inline-flex items-center gap-1.5 text-xs text-slate-500" data-testid="live-status">
	<span
		class="inline-block h-2 w-2 rounded-full {live.connected && !live.headscaleDown
			? 'bg-emerald-500'
			: 'bg-slate-300'}"
		aria-hidden="true"
	></span>
	{live.connected ? t('events.live') : t('events.offline')}
	{#if live.at}
		· <Time value={live.at} />
	{/if}
</span>
{#if live.headscaleDown}
	<p class="w-full text-sm text-amber-700" role="status">{t('events.headscaleDown')}</p>
{/if}
