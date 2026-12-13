<script lang="ts">
	import { reports, type CleanupReport, type CleanupResult, type Node } from '#lib/api.ts';
	import { errorText } from '#lib/errors.ts';
	import { t, tf } from '#lib/i18n/index.svelte.ts';
	import { isAdmin } from '#lib/session.svelte.ts';
	import Badge from '#lib/components/Badge.svelte';
	import Modal from '#lib/components/Modal.svelte';
	import PlaceBadge from '#lib/components/PlaceBadge.svelte';
	import Time from '#lib/components/Time.svelte';

	let rep = $state<CleanupReport | null>(null);
	let error = $state('');
	let selected = $state<Record<number, Node>>({});
	let confirming = $state(false);
	let typed = $state('');
	let busy = $state(false);
	let actionError = $state('');
	let result = $state<CleanupResult | null>(null);

	async function load() {
		error = '';
		try {
			rep = await reports.cleanup();
			// Keep only selections that are still in the report.
			const ids = new Set([
				...rep.stale.map((s) => s.node.id),
				...rep.duplicates.flatMap((d) => [d.keep.id, d.older.id])
			]);
			selected = Object.fromEntries(Object.entries(selected).filter(([id]) => ids.has(Number(id))));
		} catch (e) {
			error = errorText(e);
		}
	}
	$effect(() => {
		load();
	});

	const chosen = $derived(Object.values(selected).sort((a, b) => a.name.localeCompare(b.name)));
	const admin = $derived(isAdmin());

	function toggle(n: Node) {
		if (selected[n.id]) delete selected[n.id];
		else selected[n.id] = n;
	}

	function openConfirm() {
		typed = '';
		actionError = '';
		confirming = true;
	}

	async function remove() {
		busy = true;
		actionError = '';
		try {
			result = await reports.deleteNodes(chosen.map((n) => ({ id: n.id, name: n.name })));
			const failed = new Set(result.results.filter((r) => !r.ok).map((r) => r.id));
			selected = Object.fromEntries(Object.entries(selected).filter(([id]) => failed.has(Number(id))));
			confirming = false;
			await load();
		} catch (e) {
			actionError = errorText(e);
		} finally {
			busy = false;
		}
	}
</script>

{#snippet pick(n: Node)}
	{#if admin}
		<input
			type="checkbox"
			class="h-4 w-4"
			checked={!!selected[n.id]}
			onchange={() => toggle(n)}
			aria-label="{t('cleanup.select')}: {n.name}"
		/>
	{/if}
{/snippet}

{#snippet nodeCell(n: Node)}
	<a class="font-medium hover:underline" href="/nodes/{n.id}">{n.name}</a>
	{#if n.extra?.hostname && n.extra.hostname.toLowerCase() !== n.name.toLowerCase()}
		<span class="text-xs text-slate-500">({n.extra.hostname})</span>
	{/if}
{/snippet}

{#if result}
	<div class="card mb-4 border-emerald-200 bg-emerald-50 text-sm" role="status" data-testid="cleanup-result">
		{tf('cleanup.done', {
			file: result.backup,
			ok: result.results.filter((r) => r.ok).length,
			n: result.results.length
		})}
		{#each result.results.filter((r) => !r.ok) as r (r.id)}
			<div class="text-red-700">{r.name}: {tf('cleanup.failedRow', { err: r.error ?? '' })}</div>
		{/each}
	</div>
{/if}

{#if error}
	<p class="card text-sm text-red-700" role="alert">{error}</p>
{:else if rep}
	{#if admin}
		<div class="card sticky top-0 z-10 mb-4 flex flex-wrap items-center gap-3">
			<span class="text-sm" data-testid="selected-count">{tf('cleanup.selected', { n: chosen.length })}</span>
			<button
				class="btn btn-danger"
				disabled={chosen.length === 0 || !rep.backups_enabled}
				onclick={openConfirm}>{t('cleanup.deleteSelected')}</button
			>
			{#if !rep.backups_enabled}
				<span class="text-sm text-amber-800">{t('cleanup.noBackup')}</span>
			{/if}
			<button class="btn ml-auto" onclick={load}>{t('common.refresh')}</button>
		</div>
	{/if}

	<section class="card" data-testid="stale">
		<h2 class="mb-1 font-semibold">{t('cleanup.staleTitle')} ({rep.stale.length})</h2>
		<p class="mb-3 text-sm text-slate-500">
			{tf('cleanup.staleNote', { warn: rep.warn_days, remove: rep.remove_days })}
		</p>
		{#if rep.stale.length === 0}
			<p class="text-sm text-slate-500">{t('cleanup.staleNone')}</p>
		{:else}
			<div class="overflow-x-auto">
				<table class="w-full text-left text-sm">
					<thead class="border-b border-slate-200 text-slate-500">
						<tr>
							{#if admin}<th class="w-8 py-2"></th>{/if}
							<th class="py-2 pr-4 font-normal">{t('nodes.name')}</th>
							<th class="py-2 pr-4 font-normal">{t('nodes.user')}</th>
							<th class="py-2 pr-4 font-normal">{t('nodes.lastSeen')}</th>
							<th class="py-2 pr-4 font-normal">{t('nodes.location')}</th>
							<th class="py-2 pr-4 font-normal">{t('nodes.os')}</th>
						</tr>
					</thead>
					<tbody>
						{#each rep.stale as s (s.node.id)}
							<tr class="border-b border-slate-100">
								{#if admin}<td class="py-1.5">{@render pick(s.node)}</td>{/if}
								<td class="py-1.5 pr-4">{@render nodeCell(s.node)}</td>
								<td class="py-1.5 pr-4">{s.node.user.name}</td>
								<td class="py-1.5 pr-4 whitespace-nowrap">
									{#if s.offline_days < 0}
										{t('cleanup.neverSeen')}
									{:else}
										{tf('cleanup.offlineDays', { n: s.offline_days })}
										<span class="text-xs text-slate-500">(<Time value={s.node.last_seen} />)</span>
									{/if}
									{#if s.remove}<Badge tone="red">{t('cleanup.removeCandidate')}</Badge>{/if}
								</td>
								<td class="py-1.5 pr-4"><PlaceBadge place={s.node.location} /></td>
								<td class="py-1.5 pr-4 text-slate-600">
									{s.node.extra?.os ?? ''}
									{#if s.node.extra?.client_version}
										<span class="text-slate-400">· {s.node.extra.client_version.split('-')[0]}</span>
									{/if}
								</td>
							</tr>
						{/each}
					</tbody>
				</table>
			</div>
		{/if}
	</section>

	<section class="card mt-4" data-testid="duplicates">
		<h2 class="mb-1 font-semibold">{t('cleanup.dupTitle')} ({rep.duplicates.length})</h2>
		<p class="mb-3 text-sm text-slate-500">{tf('cleanup.dupNote', { days: rep.duplicate_days })}</p>
		{#if rep.duplicates.length === 0}
			<p class="text-sm text-slate-500">{t('cleanup.dupNone')}</p>
		{:else}
			<div class="overflow-x-auto">
				<table class="w-full text-left text-sm">
					<thead class="border-b border-slate-200 text-slate-500">
						<tr>
							<th class="py-2 pr-4 font-normal">{t('cleanup.older')}</th>
							<th class="py-2 pr-4 font-normal">{t('cleanup.keep')}</th>
							<th class="py-2 pr-4 font-normal">{t('cleanup.match')}</th>
						</tr>
					</thead>
					<tbody>
						{#each rep.duplicates as d (d.older.id + '-' + d.keep.id)}
							<tr class="border-b border-slate-100 align-top">
								{#each [d.older, d.keep] as n (n.id)}
									<td class="py-1.5 pr-4">
										<div class="flex items-start gap-2">
											{@render pick(n)}
											<div>
												{@render nodeCell(n)}
												<div class="text-xs text-slate-500">
													{n.user.name} ·
													{#if n.online}
														<span class="text-emerald-700">{t('nodes.online')}</span>
													{:else}
														<Time value={n.last_seen} />
													{/if}
												</div>
											</div>
										</div>
									</td>
								{/each}
								<td class="py-1.5 pr-4">
									<code class="text-xs">{d.match_older}</code>
									{#if d.match_keep !== d.match_older}↔ <code class="text-xs">{d.match_keep}</code>{/if}
									<div class="text-xs text-slate-500">
										{d.same_user ? t('cleanup.sameUser') : t('cleanup.otherUser')}
									</div>
								</td>
							</tr>
						{/each}
					</tbody>
				</table>
			</div>
		{/if}
	</section>
{/if}

<Modal bind:open={confirming} title={tf('cleanup.confirmTitle', { n: chosen.length })} wide>
	<p class="mb-3 text-sm">{t('cleanup.confirmText')}</p>
	<ul class="mb-4 max-h-72 overflow-y-auto rounded border border-slate-200 text-sm" data-testid="confirm-list">
		{#each chosen as n (n.id)}
			<li class="flex flex-wrap gap-x-3 border-b border-slate-100 px-3 py-1.5 last:border-0">
				<span class="font-medium">{n.name}</span>
				<span class="text-slate-500">{n.user.name}</span>
				<span class="text-slate-500">{n.ips.join(', ')}</span>
				<span class="text-slate-500">
					{#if n.online}{t('nodes.online')}{:else}<Time value={n.last_seen} />{/if}
				</span>
			</li>
		{/each}
	</ul>
	<label class="block text-sm">
		{tf('cleanup.confirmType', { n: chosen.length })}
		<input class="input mt-1 max-w-32" bind:value={typed} inputmode="numeric" data-testid="confirm-count" />
	</label>
	{#if actionError}<p class="mt-3 text-sm text-red-700" role="alert">{actionError}</p>{/if}
	{#snippet footer()}
		<button class="btn" onclick={() => (confirming = false)}>{t('common.cancel')}</button>
		<button
			class="btn btn-danger"
			disabled={busy || typed.trim() !== String(chosen.length)}
			onclick={remove}>{t('cleanup.confirm')}</button
		>
	{/snippet}
</Modal>
