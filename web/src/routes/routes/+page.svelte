<script lang="ts">
	import { listRoutes, type Route } from '#lib/api.ts';
	import { errorText } from '#lib/errors.ts';
	import { t } from '#lib/i18n/index.svelte.ts';
	import Badge from '#lib/components/Badge.svelte';

	let list = $state<Route[]>([]);
	let loading = $state(true);
	let error = $state('');

	async function load() {
		loading = true;
		try {
			list = await listRoutes();
		} catch (e) {
			error = errorText(e);
		} finally {
			loading = false;
		}
	}
	$effect(() => {
		load();
	});
</script>

<section class="card">
	<div class="mb-4 flex items-center gap-3">
		<h1 class="text-lg font-semibold">{t('routes.title')}</h1>
		<button class="btn ml-auto" onclick={load} disabled={loading}>{t('common.refresh')}</button>
	</div>
	{#if error}<p class="mb-4 text-sm text-red-600" role="alert">{error}</p>{/if}
	{#if !loading && list.length === 0}
		<p class="text-sm text-slate-500">{t('routes.empty')}</p>
	{:else}
		<table class="w-full text-left text-sm">
			<thead class="border-b border-slate-200 text-slate-500">
				<tr>
					<th class="th">{t('routes.node')}</th>
					<th class="th">{t('nodes.user')}</th>
					<th class="th">{t('routes.prefix')}</th>
					<th class="th">{t('routes.state')}</th>
					<th class="th"><span class="sr-only">{t('common.actions')}</span></th>
				</tr>
			</thead>
			<tbody>
				{#each list as r (r.node_id + r.prefix)}
					<tr class="border-b border-slate-100">
						<td class="td">
							{r.node_name}
							{#if !r.online}<span class="text-xs text-slate-400">({t('nodes.offline')})</span>{/if}
						</td>
						<td class="td">{r.user.name || '—'}</td>
						<td class="td font-mono text-xs">
							{r.prefix}
							{#if r.exit_node}<Badge tone="amber">{t('nodes.exitNode')}</Badge>{/if}
						</td>
						<td class="td">
							<span class="flex flex-wrap gap-1">
								{#if r.serving}<Badge tone="green">{t('nodes.serving')}</Badge>
								{:else if r.approved && r.advertised}<Badge tone="green">{t('routes.approved')}</Badge>
								{:else if r.advertised}<Badge tone="amber">{t('routes.pending')}</Badge>
								{:else}<Badge>{t('routes.notAdvertised')}</Badge>{/if}
							</span>
						</td>
						<td class="td text-right"><a class="btn-sm" href="/nodes/{r.node_id}">{t('routes.manage')}</a></td>
					</tr>
				{/each}
			</tbody>
		</table>
	{/if}
</section>
