<script lang="ts">
	import { reports, type LocationReport, type PlaceKind } from '#lib/api.ts';
	import { errorText } from '#lib/errors.ts';
	import { t } from '#lib/i18n/index.svelte.ts';
	import type { MessageKey } from '#lib/i18n/messages.ts';
	import PlaceBadge from '#lib/components/PlaceBadge.svelte';

	let rep = $state<LocationReport | null>(null);
	let error = $state('');

	async function load() {
		error = '';
		try {
			rep = await reports.locations();
		} catch (e) {
			error = errorText(e);
		}
	}
	$effect(() => {
		load();
	});

	const kinds: PlaceKind[] = ['office', 'branch', 'vpn', 'other', 'outside', 'unknown'];
	const kindLabel = (k: PlaceKind) => t(('kind.' + k) as MessageKey);
</script>

<section class="card">
	<div class="mb-2 flex flex-wrap items-center gap-3">
		<h1 class="text-lg font-semibold">{t('loc.title')}</h1>
		<button class="btn ml-auto" onclick={load}>{t('common.refresh')}</button>
	</div>
	<p class="mb-4 text-sm text-slate-500">{t('loc.note')}</p>

	{#if error}
		<p class="text-sm text-red-700" role="alert">{error}</p>
	{:else if rep}
		{#if !rep.database}
			<p class="mb-4 text-sm text-amber-800">{t('reports.needsDB')}</p>
		{:else if !rep.configured}
			<p class="mb-4 text-sm text-amber-800">{t('loc.notConfigured')}</p>
		{/if}

		<div class="mb-6 grid grid-cols-2 gap-3 sm:grid-cols-3 lg:grid-cols-6" data-testid="kind-tiles">
			{#each kinds as k (k)}
				{@const row = rep.kinds[k]}
				<div class="rounded border border-slate-200 bg-white p-3">
					<div class="text-xs text-slate-500">{kindLabel(k)}</div>
					<div class="text-2xl font-semibold tabular-nums">{row?.total ?? 0}</div>
					<div class="text-xs text-slate-500">
						{row?.online ?? 0}
						{t('loc.online').toLowerCase()}
					</div>
				</div>
			{/each}
		</div>

		<div class="overflow-x-auto">
			<table class="w-full text-left text-sm" data-testid="locations-table">
				<thead class="border-b border-slate-200 text-slate-500">
					<tr>
						<th class="py-2 pr-4 font-normal">{t('loc.place')}</th>
						<th class="py-2 pr-4 font-normal">{t('loc.kind')}</th>
						<th class="py-2 pr-4 text-right font-normal">{t('loc.total')}</th>
						<th class="py-2 pr-4 text-right font-normal">{t('loc.online')}</th>
					</tr>
				</thead>
				<tbody>
					{#each rep.locations as l (l.name + '/' + l.kind)}
						<tr class="border-b border-slate-100">
							<td class="py-1.5 pr-4 font-medium">
								<a class="hover:underline" href="/nodes?location={encodeURIComponent(l.name || kindLabel(l.kind))}"
									>{l.name || kindLabel(l.kind)}</a
								>
								{#if l.online_unexpected}<span class="ml-1 text-xs font-normal text-slate-500"
										>({t('loc.flag')})</span
									>{/if}
							</td>
							<td class="py-1.5 pr-4">{kindLabel(l.kind)}</td>
							<td class="py-1.5 pr-4 text-right tabular-nums">{l.total}</td>
							<td
								class={[
									'py-1.5 pr-4 text-right tabular-nums',
									l.online_unexpected && l.online > 0 && 'font-semibold text-red-700'
								]}>{l.online}</td
							>
						</tr>
					{/each}
				</tbody>
			</table>
		</div>
	{/if}
</section>

{#if rep && rep.configured}
	<section class="card mt-4" data-testid="unexpected">
		<h2 class="mb-1 font-semibold">{t('loc.unexpectedTitle')} ({rep.unexpected.length})</h2>
		<p class="mb-3 text-sm text-slate-500">{t('loc.unexpectedNote')}</p>
		{#if rep.unexpected.length === 0}
			<p class="text-sm text-emerald-700">{t('loc.unexpectedNone')}</p>
		{:else}
			<table class="w-full text-left text-sm">
				<thead class="border-b border-slate-200 text-slate-500">
					<tr>
						<th class="py-2 pr-4 font-normal">{t('nodes.name')}</th>
						<th class="py-2 pr-4 font-normal">{t('nodes.user')}</th>
						<th class="py-2 pr-4 font-normal">{t('nodes.location')}</th>
						<th class="py-2 pr-4 font-normal">{t('nodes.os')}</th>
					</tr>
				</thead>
				<tbody>
					{#each rep.unexpected as n (n.id)}
						<tr class="border-b border-slate-100">
							<td class="py-1.5 pr-4 font-medium"
								><a class="hover:underline" href="/nodes/{n.id}">{n.name}</a></td
							>
							<td class="py-1.5 pr-4">{n.user.name}</td>
							<td class="py-1.5 pr-4"><PlaceBadge place={n.location} online={n.online} /></td>
							<td class="py-1.5 pr-4">{n.extra?.os ?? ''}</td>
						</tr>
					{/each}
				</tbody>
			</table>
		{/if}
	</section>
{/if}
