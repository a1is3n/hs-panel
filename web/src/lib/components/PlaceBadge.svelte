<script lang="ts">
	import type { Place } from '#lib/api.ts';
	import { t } from '#lib/i18n/index.svelte.ts';
	import type { MessageKey } from '#lib/i18n/messages.ts';
	import Badge from './Badge.svelte';

	let { place, online = false }: { place: Place | undefined; online?: boolean } = $props();

	const tone = $derived(
		!place || place.kind === 'unknown'
			? 'grey'
			: online && place.online_unexpected
				? 'red'
				: place.kind === 'outside'
					? 'amber'
					: 'blue'
	);
</script>

{#if place}
	<Badge {tone}>{place.name || t(('kind.' + place.kind) as MessageKey)}</Badge>
{/if}
