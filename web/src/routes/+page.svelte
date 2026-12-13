<script lang="ts">
	import { getHealth, type HealthReport } from '#lib/api.ts';
	import { t } from '#lib/i18n/index.svelte.ts';

	let report = $state<HealthReport | null>(null);
	let failed = $state(false);
	let loading = $state(true);

	async function load() {
		loading = true;
		try {
			report = await getHealth();
			failed = false;
		} catch {
			failed = true;
		} finally {
			loading = false;
		}
	}

	$effect(() => {
		load();
		const id = setInterval(load, 15_000);
		return () => clearInterval(id);
	});

	const ms = (ns: number) => `${(ns / 1e6).toFixed(1)} ms`;
</script>

<section class="rounded-lg border border-slate-200 bg-white p-6 shadow-sm">
	<div class="mb-4 flex items-center justify-between">
		<h1 class="text-lg font-semibold">{t('health.title')}</h1>
		<button class="rounded border border-slate-300 px-3 py-1 text-sm hover:bg-slate-100" onclick={load} disabled={loading}>
			{t('common.refresh')}
		</button>
	</div>

	{#if failed}
		<p class="text-red-600">{t('health.unreachable')}</p>
	{:else if !report}
		<p class="text-slate-500">{t('health.loading')}</p>
	{:else}
		<p class={['mb-4 font-medium', report.ok ? 'text-emerald-700' : 'text-amber-700']}>
			{report.ok ? t('health.ok') : t('health.degraded')}
		</p>
		<dl class="grid grid-cols-[max-content_1fr] gap-x-6 gap-y-2 text-sm">
			<dt class="text-slate-500">{t('health.grpc')}</dt>
			<dd>{report.headscale.grpc_ok ? `${t('common.ok')} · ${ms(report.headscale.grpc_latency_ns)}` : t('common.error')}</dd>
			<dt class="text-slate-500">{t('health.database')}</dt>
			<dd>{report.headscale.database_ok ? t('common.ok') : t('common.error')}</dd>
			<dt class="text-slate-500">{t('health.dbReadonly')}</dt>
			<dd>
				{#if !report.database}
					{t('health.notConfigured')}
				{:else if report.database.ok}
					{t('common.ok')} · {report.database.nodes} {t('health.nodes')}
				{:else}
					{t('common.error')}
				{/if}
			</dd>
			<dt class="text-slate-500">{t('health.version')}</dt>
			<dd>{report.headscale.version ?? '—'}</dd>
			<dt class="text-slate-500">{t('health.panelVersion')}</dt>
			<dd>{report.panel_version}</dd>
		</dl>
		{#if report.headscale.error}
			<p class="mt-4 font-mono text-xs break-all text-red-600">{report.headscale.error}</p>
		{/if}
	{/if}
</section>
