<script lang="ts">
	import { i18n, t } from '#lib/i18n/index.svelte.ts';

	let { value, empty }: { value: string | null | undefined; empty?: string } = $props();

	const units: [Intl.RelativeTimeFormatUnit, number][] = [
		['year', 365 * 86400],
		['month', 30 * 86400],
		['day', 86400],
		['hour', 3600],
		['minute', 60]
	];

	const text = $derived.by(() => {
		if (!value) return empty ?? t('common.never');
		const secs = (new Date(value).getTime() - Date.now()) / 1000;
		if (Math.abs(secs) < 60) return t('time.justNow');
		const rtf = new Intl.RelativeTimeFormat(i18n.locale, { numeric: 'auto' });
		for (const [unit, size] of units) {
			if (Math.abs(secs) >= size) return rtf.format(Math.round(secs / size), unit);
		}
		return t('time.justNow');
	});
	const full = $derived(
		value
			? new Intl.DateTimeFormat(i18n.locale, { dateStyle: 'medium', timeStyle: 'short' }).format(
					new Date(value)
				)
			: ''
	);
</script>

{#if value}<time datetime={value} title={full}>{text}</time>{:else}<span class="text-slate-400">{text}</span>{/if}
