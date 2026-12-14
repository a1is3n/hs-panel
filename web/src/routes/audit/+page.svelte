<script lang="ts">
	import { listAudit, type AuditEntry } from '#lib/api.ts';
	import { errorText } from '#lib/errors.ts';
	import { i18n, t } from '#lib/i18n/index.svelte.ts';
	import type { MessageKey } from '#lib/i18n/messages.ts';
	import Pager from '#lib/components/Pager.svelte';
	import { pageOf } from '#lib/pager.svelte.ts';

	let entries = $state<AuditEntry[]>([]);
	let done = $state(false);
	let loading = $state(false);
	let error = $state('');
	const pageSize = 100;
	let page = $state(0);

	async function load(more = false) {
		loading = true;
		error = '';
		try {
			const before = more ? entries.at(-1)?.id : undefined;
			const r = await listAudit(before, pageSize);
			entries = more ? [...entries, ...r.entries] : r.entries;
			done = r.entries.length < pageSize;
		} catch (e) {
			error = errorText(e);
		} finally {
			loading = false;
		}
	}

	$effect(() => {
		load();
	});

	const fmt = $derived(
		new Intl.DateTimeFormat(i18n.locale, { dateStyle: 'short', timeStyle: 'medium' })
	);
	const resultClass: Record<string, string> = {
		ok: 'text-emerald-700',
		denied: 'text-amber-700',
		failed: 'text-red-700',
		error: 'text-red-700'
	};
	const reasonKeys = new Set([
		'invalid_credentials',
		'no_role',
		'rate_limited',
		'provider_unavailable'
	]);
	const detail = (d: Record<string, unknown>) =>
		Object.entries(d ?? {})
			.map(([k, v]) =>
				k === 'reason' && typeof v === 'string' && reasonKeys.has(v)
					? t(('reason.' + v) as MessageKey)
					: `${k}: ${typeof v === 'string' ? v : JSON.stringify(v)}`
			)
			.join(', ');
</script>

<section class="rounded-lg border border-slate-200 bg-white p-6 shadow-sm">
	<div class="mb-4 flex items-center justify-between">
		<h1 class="text-lg font-semibold">{t('audit.title')}</h1>
		<button
			class="rounded border border-slate-300 px-3 py-1 text-sm hover:bg-slate-100"
			onclick={() => load()}
			disabled={loading}>{t('common.refresh')}</button
		>
	</div>
	{#if error}
		<p class="mb-4 text-sm text-red-600" role="alert">{error}</p>
	{/if}
	{#if entries.length === 0 && !loading}
		<p class="text-sm text-slate-500">{t('audit.empty')}</p>
	{:else}
		<div class="overflow-x-auto">
			<table class="w-full text-left text-sm">
				<thead class="border-b border-slate-200 text-slate-500">
					<tr>
						<th class="py-2 pr-4 font-normal">{t('audit.time')}</th>
						<th class="py-2 pr-4 font-normal">{t('audit.actor')}</th>
						<th class="py-2 pr-4 font-normal">{t('audit.action')}</th>
						<th class="py-2 pr-4 font-normal">{t('audit.result')}</th>
						<th class="py-2 pr-4 font-normal">{t('audit.ip')}</th>
						<th class="py-2 font-normal">{t('audit.detail')}</th>
					</tr>
				</thead>
				<tbody>
					{#each pageOf(entries, page) as e (e.id)}
						<tr class="border-b border-slate-100">
							<td class="py-1.5 pr-4 whitespace-nowrap tabular-nums">{fmt.format(new Date(e.at))}</td>
							<td class="py-1.5 pr-4">{e.actor}</td>
							<td class="py-1.5 pr-4 font-mono text-xs">{e.action}</td>
							<td class={['py-1.5 pr-4', resultClass[e.result]]}>
								{t(('result.' + e.result) as MessageKey)}
							</td>
							<td class="py-1.5 pr-4 font-mono text-xs">{e.ip}</td>
							<td class="py-1.5 text-xs text-slate-500">{detail(e.detail)}</td>
						</tr>
					{/each}
				</tbody>
			</table>
		</div>
		<Pager total={entries.length} bind:page hasMore={!done} {loading} onMore={() => load(true)} />
	{/if}
</section>
