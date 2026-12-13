<script lang="ts">
	import { t } from '#lib/i18n/index.svelte.ts';

	let { text }: { text: string } = $props();
	let copied = $state(false);

	async function copy() {
		await navigator.clipboard.writeText(text);
		copied = true;
		setTimeout(() => (copied = false), 1500);
	}
</script>

<button type="button" class="btn-sm" onclick={copy}>{copied ? t('common.copied') : t('common.copy')}</button>
