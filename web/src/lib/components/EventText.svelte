<script lang="ts">
	import type { NodeEvent } from '#lib/api.ts';
	import { t, tf } from '#lib/i18n/index.svelte.ts';
	import Badge from './Badge.svelte';

	let { ev }: { ev: NodeEvent } = $props();

	const tone = $derived(
		ev.type === 'online' ? 'green' : ev.type === 'offline' ? 'grey' : ev.type === 'removed' ? 'red' : 'blue'
	);
	const list = (s: string) => {
		try {
			const v = JSON.parse(s) as string[];
			return v.length ? v.join(', ') : '—';
		} catch {
			return s;
		}
	};
</script>

<span class="inline-flex flex-wrap items-center gap-2">
	<Badge {tone}>{t(`event.${ev.type}`)}</Badge>
	{#if ev.type === 'renamed'}
		<span class="text-xs">{tf('event.fromTo', { from: ev.old, to: ev.new })}</span>
	{:else if ev.type === 'client_version' || ev.type === 'os'}
		<span class="text-xs">{tf('event.fromTo', { from: ev.old || '—', to: ev.new })}</span>
	{:else if ev.type === 'endpoints'}
		<span class="font-mono text-xs text-slate-600" title={list(ev.old)}>{list(ev.new)}</span>
	{/if}
</span>
