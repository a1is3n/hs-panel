<script lang="ts">
	import { t } from '#lib/i18n/index.svelte.ts';

	let {
		onup,
		ondown,
		onedit,
		ondelete,
		first = false,
		last = false
	}: {
		onup?: () => void;
		ondown?: () => void;
		onedit: () => void;
		ondelete: () => void;
		first?: boolean;
		last?: boolean;
	} = $props();
</script>

<span class="flex shrink-0 items-center gap-1">
	{#if onup}
		<button class="btn-sm" disabled={first} onclick={onup} aria-label={t('pol.up')} title={t('pol.up')}>↑</button>
		<button class="btn-sm" disabled={last} onclick={ondown} aria-label={t('pol.down')} title={t('pol.down')}>↓</button>
	{/if}
	<button class="btn-sm" onclick={onedit}>{t('pol.edit')}</button>
	<button class="btn-sm" onclick={ondelete}>{t('common.delete')}</button>
</span>
