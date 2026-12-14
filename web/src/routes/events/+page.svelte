<script lang="ts">
	import { listEvents, type NodeEvent } from '#lib/api.ts';
	import { errorText } from '#lib/errors.ts';
	import { t } from '#lib/i18n/index.svelte.ts';
	import type { MessageKey } from '#lib/i18n/messages.ts';
	import { onEvents } from '#lib/live.svelte.ts';
	import EventText from '#lib/components/EventText.svelte';
	import LiveStatus from '#lib/components/LiveStatus.svelte';
	import Time from '#lib/components/Time.svelte';
	import Pager from '#lib/components/Pager.svelte';
	import { pageOf } from '#lib/pager.svelte.ts';

	type Group = 'all' | 'connections' | 'changes';
	const groups: [Group, MessageKey, string[]][] = [
		['all', 'events.all', []],
		['connections', 'events.connections', ['online', 'offline']],
		['changes', 'events.changes', ['added', 'removed', 'renamed', 'endpoints', 'client_version', 'os']]
	];

	const pageSize = 100;
	let group = $state<Group>('all');
	let q = $state('');
	let page = $state(0);
	$effect(() => {
		void [q, group];
		page = 0;
	});
	let events = $state<NodeEvent[]>([]);
	let loading = $state(true);
	let more = $state(false);
	let error = $state('');

	const types = $derived(groups.find((g) => g[0] === group)![2]);

	async function load(before?: number) {
		loading = true;
		error = '';
		try {
			const got = await listEvents({ types, before, limit: pageSize });
			events = before ? [...events, ...got] : got;
			more = got.length === pageSize;
		} catch (e) {
			error = errorText(e);
		} finally {
			loading = false;
		}
	}
	$effect(() => {
		load();
		return onEvents((evs) => {
			const fresh = evs.filter(
				(e) => (types.length === 0 || types.includes(e.type)) && !events.some((x) => x.id === e.id)
			);
			if (fresh.length) events = [...fresh.reverse(), ...events];
		});
	});

	const shown = $derived.by(() => {
		const needle = q.trim().toLowerCase();
		if (!needle) return events;
		return events.filter((e) => `${e.node_name} ${e.user}`.toLowerCase().includes(needle));
	});
</script>

<section class="card">
	<div class="mb-4 flex flex-wrap items-center gap-3">
		<h1 class="text-lg font-semibold">{t('events.title')}</h1>
		<LiveStatus />
	</div>

	<div class="mb-4 flex flex-wrap items-center gap-3">
		<input class="input max-w-xs" bind:value={q} placeholder={t('events.searchHint')} />
		<div class="flex gap-1" role="group">
			{#each groups as [g, label] (g)}
				<button
					class="btn {group === g ? 'btn-primary' : ''}"
					aria-pressed={group === g}
					onclick={() => (group = g)}>{t(label)}</button
				>
			{/each}
		</div>
	</div>

	{#if error}
		<p class="text-sm text-red-700" role="alert">{error}</p>
	{:else if !loading && shown.length === 0}
		<p class="text-sm text-slate-500">{t('events.empty')}</p>
	{:else}
		<div class="overflow-x-auto">
			<table class="w-full text-left text-sm" data-testid="events-table">
				<thead class="border-b border-slate-200 text-slate-500">
					<tr>
						<th class="py-2 pr-4 font-normal">{t('events.time')}</th>
						<th class="py-2 pr-4 font-normal">{t('events.node')}</th>
						<th class="py-2 pr-4 font-normal">{t('events.user')}</th>
						<th class="py-2 pr-4 font-normal">{t('events.what')}</th>
					</tr>
				</thead>
				<tbody>
					{#each pageOf(shown, page) as ev (ev.id)}
						<tr class="border-b border-slate-100">
							<td class="py-1.5 pr-4 whitespace-nowrap tabular-nums text-slate-500"><Time value={ev.at} /></td>
							<td class="py-1.5 pr-4 font-medium">
								{#if ev.type === 'removed'}
									{ev.node_name}
								{:else}
									<a class="hover:underline" href="/nodes/{ev.node_id}">{ev.node_name}</a>
								{/if}
							</td>
							<td class="py-1.5 pr-4">{ev.user}</td>
							<td class="py-1.5"><EventText {ev} /></td>
						</tr>
					{/each}
				</tbody>
			</table>
		</div>
		<Pager total={shown.length} bind:page hasMore={more} {loading} onMore={() => load(events.at(-1)?.id)} />
	{/if}
	<p class="mt-4 text-xs text-slate-500">{t('events.retentionNote')}</p>
</section>
