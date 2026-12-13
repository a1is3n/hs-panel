<script lang="ts">
	import { listEvents, type NodeEvent } from '#lib/api.ts';
	import { errorText } from '#lib/errors.ts';
	import { t } from '#lib/i18n/index.svelte.ts';
	import { onEvents } from '#lib/live.svelte.ts';
	import EventText from './EventText.svelte';
	import Time from './Time.svelte';

	let { nodeId }: { nodeId: number } = $props();

	const pageSize = 50;
	let events = $state<NodeEvent[]>([]);
	let more = $state(false);
	let error = $state('');

	async function load(before?: number) {
		error = '';
		try {
			const got = await listEvents({ node: nodeId, before, limit: pageSize });
			events = before ? [...events, ...got] : got;
			more = got.length === pageSize;
		} catch (e) {
			error = errorText(e);
		}
	}
	$effect(() => {
		load();
		return onEvents((evs) => {
			const mine = evs.filter((e) => e.node_id === nodeId && !events.some((x) => x.id === e.id));
			if (mine.length) events = [...mine.reverse(), ...events];
		});
	});
</script>

<section class="card mb-4" data-testid="node-activity">
	<h2 class="mb-2 text-sm font-medium">{t('nodes.activity')}</h2>
	{#if error}
		<p class="text-sm text-red-700" role="alert">{error}</p>
	{:else if events.length === 0}
		<p class="text-sm text-slate-500">{t('nodes.noActivity')}</p>
	{:else}
		<ul class="space-y-1.5 text-sm">
			{#each events as ev (ev.id)}
				<li class="flex flex-wrap items-center gap-3">
					<span class="w-40 shrink-0 text-xs text-slate-500"><Time value={ev.at} /></span>
					<EventText {ev} />
				</li>
			{/each}
		</ul>
		{#if more}
			<button class="btn mt-3" onclick={() => load(events.at(-1)?.id)}>{t('events.more')}</button>
		{/if}
	{/if}
	<p class="mt-3 text-xs text-slate-500">{t('events.retentionNote')}</p>
</section>
