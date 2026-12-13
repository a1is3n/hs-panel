<script lang="ts">
	import { reports, type VersionReport } from '#lib/api.ts';
	import { errorText } from '#lib/errors.ts';
	import { t, tf } from '#lib/i18n/index.svelte.ts';
	import Time from '#lib/components/Time.svelte';

	let rep = $state<VersionReport | null>(null);
	let error = $state('');

	async function load() {
		error = '';
		try {
			rep = await reports.versions();
		} catch (e) {
			error = errorText(e);
		}
	}
	$effect(() => {
		load();
	});

	const total = $derived(rep ? rep.versions.reduce((a, c) => a + c.count, 0) : 0);
	const pct = (n: number) => (total ? Math.round((n / total) * 100) : 0);
	const isOld = (v: string) => {
		if (!rep?.latest || !v) return false;
		const a = v.split('.').map(Number);
		const b = rep.latest.split('.').map(Number);
		for (let i = 0; i < 3; i++) if (a[i] !== b[i]) return a[i] < b[i];
		return false;
	};
</script>

{#if error}
	<p class="card text-sm text-red-700" role="alert">{error}</p>
{:else if rep}
	<section class="card">
		<div class="mb-4 flex flex-wrap items-center gap-3">
			<h1 class="text-lg font-semibold">{t('ver.title')}</h1>
			<button class="btn ml-auto" onclick={load}>{t('common.refresh')}</button>
		</div>
		{#if !rep.database}
			<p class="mb-4 text-sm text-amber-800">{t('reports.needsDB')}</p>
		{/if}
		<p class="mb-1 text-sm" data-testid="latest">
			{t('ver.latest')}:
			<span class="font-semibold">{rep.latest ?? t('ver.latestUnknown')}</span>
			{#if rep.latest_by_os}
				{#each Object.entries(rep.latest_by_os).filter(([, v]) => v !== rep?.latest) as [os, v] (os)}
					<span class="text-slate-500">· {os} {v}</span>
				{/each}
			{/if}
		</p>
		<p class="mb-4 text-xs text-slate-500">
			{#if rep.source === 'pinned'}
				{t('ver.sourcePinned')}
			{:else if rep.source === 'url' && rep.checked_at}
				{t('ver.sourceUrl')} <Time value={rep.checked_at} />
			{/if}
			{#if rep.error}<span class="text-amber-800">{tf('ver.checkFailed', { err: rep.error })}</span>{/if}
		</p>

		<div class="grid gap-6 md:grid-cols-2">
			<div>
				<h2 class="mb-2 font-medium">{t('ver.distribution')}</h2>
				<table class="w-full text-sm" data-testid="version-dist">
					<tbody>
						{#each rep.versions as v (v.key)}
							<tr>
								<td class="w-28 py-1 pr-3 whitespace-nowrap tabular-nums">
									{v.key || t('ver.unknownVersion')}
								</td>
								<td class="py-1">
									<div class="h-3 rounded bg-slate-100">
										<div
											class={['h-3 rounded', isOld(v.key) ? 'bg-amber-400' : v.key ? 'bg-emerald-500' : 'bg-slate-300']}
											style="width: {pct(v.count)}%"
										></div>
									</div>
								</td>
								<td class="w-20 py-1 pl-3 text-right tabular-nums">{v.count} <span class="text-slate-400">{pct(v.count)}%</span></td>
							</tr>
						{/each}
					</tbody>
				</table>
			</div>
			<div>
				<h2 class="mb-2 font-medium">{t('ver.systems')}</h2>
				<table class="w-full text-sm" data-testid="os-dist">
					<tbody>
						{#each rep.systems as s (s.key)}
							<tr class="border-b border-slate-100">
								<td class="py-1 pr-3">{s.key || t('ver.unknownVersion')}</td>
								<td class="py-1 text-right tabular-nums">{s.count}</td>
							</tr>
						{/each}
					</tbody>
				</table>
			</div>
		</div>
	</section>

	<section class="card mt-4" data-testid="outdated">
		<h2 class="mb-1 font-semibold">{t('ver.outdatedTitle')} ({rep.outdated.length})</h2>
		<p class="mb-3 text-sm text-slate-500">{t('ver.outdatedNote')}</p>
		{#if !rep.latest}
			<p class="text-sm text-slate-500">{t('ver.latestUnknown')}</p>
		{:else if rep.outdated.length === 0}
			<p class="text-sm text-emerald-700">{t('ver.outdatedNone')}</p>
		{:else}
			<div class="overflow-x-auto">
				<table class="w-full text-left text-sm">
					<thead class="border-b border-slate-200 text-slate-500">
						<tr>
							<th class="py-2 pr-4 font-normal">{t('nodes.name')}</th>
							<th class="py-2 pr-4 font-normal">{t('nodes.user')}</th>
							<th class="py-2 pr-4 font-normal">{t('ver.version')}</th>
							<th class="py-2 pr-4 font-normal">{t('nodes.os')}</th>
							<th class="py-2 pr-4 font-normal">{t('nodes.lastSeen')}</th>
						</tr>
					</thead>
					<tbody>
						{#each rep.outdated as o (o.node.id)}
							<tr class="border-b border-slate-100">
								<td class="py-1.5 pr-4 font-medium"
									><a class="hover:underline" href="/nodes/{o.node.id}">{o.node.name}</a></td
								>
								<td class="py-1.5 pr-4">{o.node.user.name}</td>
								<td class="py-1.5 pr-4 tabular-nums">
									{o.node.extra?.client_version?.split('-')[0]}
									<span class="text-slate-400">→ {o.latest}</span>
								</td>
								<td class="py-1.5 pr-4">{o.node.extra?.os}</td>
								<td class="py-1.5 pr-4">
									{#if o.node.online}{t('nodes.online')}{:else}<Time value={o.node.last_seen} />{/if}
								</td>
							</tr>
						{/each}
					</tbody>
				</table>
			</div>
		{/if}
	</section>
{/if}
