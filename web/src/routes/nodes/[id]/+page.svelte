<script lang="ts">
	import { goto } from '$app/navigation';
	import { page } from '$app/state';
	import { nodes as nodesApi, type Node } from '#lib/api.ts';
	import { errorText } from '#lib/errors.ts';
	import { t } from '#lib/i18n/index.svelte.ts';
	import type { MessageKey } from '#lib/i18n/messages.ts';
	import { canPing, isAdmin } from '#lib/session.svelte.ts';
	import Badge from '#lib/components/Badge.svelte';
	import Modal from '#lib/components/Modal.svelte';
	import PlaceBadge from '#lib/components/PlaceBadge.svelte';
	import Time from '#lib/components/Time.svelte';
	import NodeActivity from '#lib/components/NodeActivity.svelte';
	import PingCheck from '#lib/components/PingCheck.svelte';
	import { live } from '#lib/live.svelte.ts';
	import { untrack } from 'svelte';

	const id = $derived(Number(page.params.id));

	let node = $state<Node | null>(null);
	let error = $state('');
	let busy = $state(false);

	async function load() {
		error = '';
		try {
			node = await nodesApi.get(id);
			resetForms();
		} catch (e) {
			error = errorText(e);
		}
	}
	$effect(() => {
		load();
	});
	// Keep the online state current from the shared stream; the forms stay as they are.
	$effect(() => {
		const ln = live.nodes?.find((n) => n.id === id);
		if (!ln) return;
		untrack(() => {
			if (node && node.id === ln.id) {
				node.online = ln.online;
				node.last_seen = ln.last_seen;
			}
		});
	});

	// Editable copies.
	let name = $state('');
	let tags = $state('');
	let approved = $state<string[]>([]);
	function resetForms() {
		if (!node) return;
		name = node.name;
		tags = node.tags.join(' ');
		approved = [...node.approved_routes];
		extraRoutes = [];
	}

	async function run(op: () => Promise<Node | void>) {
		busy = true;
		error = '';
		try {
			const n = await op();
			if (n) {
				// Write responses lack database extras; keep what we had.
				node = { ...n, extra: n.extra ?? node?.extra };
				resetForms();
			}
			return true;
		} catch (e) {
			error = errorText(e);
			return false;
		} finally {
			busy = false;
		}
	}

	// Routes the node advertises, plus approved ones it no longer advertises.
	// Routes added by hand (approved before the client advertises them).
	let extraRoutes = $state<string[]>([]);
	let newRoute = $state('');
	const routeRows = $derived(
		node
			? [...new Set([...node.available_routes, ...node.approved_routes, ...extraRoutes])].sort()
			: []
	);
	function addRoute(e: SubmitEvent) {
		e.preventDefault();
		const r = newRoute.trim();
		if (!r) return;
		if (!extraRoutes.includes(r)) extraRoutes = [...extraRoutes, r];
		if (!approved.includes(r)) approved = [...approved, r];
		newRoute = '';
	}
	const routesChanged = $derived(
		node ? [...approved].sort().join() !== [...node.approved_routes].sort().join() : false
	);
	// Host details from the read-only database; empty ones are left out.
	const extraRows = $derived.by(() => {
		const x = node?.extra;
		if (!x) return [];
		const rows: [MessageKey, string][] = [
			['nodes.hostname', x.hostname ?? ''],
			['nodes.os', [x.os, x.os_version, x.device_model].filter(Boolean).join(' · ')],
			[
				'nodes.client',
				(x.client_version ?? '') + (node?.version_status === 'outdated' ? ` (${t('ver.outdated')})` : '')
			],
			['nodes.endpoints', (x.endpoints ?? []).join(', ')]
		];
		return rows.filter(([, v]) => v !== '');
	});
	const isExit = (r: string) => r === '0.0.0.0/0' || r === '::/0';

	let expireOpen = $state(false);
	let deleteOpen = $state(false);
	let deleteName = $state('');

	async function doDelete() {
		if (await run(() => nodesApi.remove(id))) await goto('/nodes');
	}
</script>

<p class="mb-3 text-sm"><a class="text-slate-500 hover:underline" href="/nodes">← {t('nav.nodes')}</a></p>

{#if error}
	<p class="mb-4 rounded border border-red-200 bg-red-50 p-3 text-sm text-red-700" role="alert">{error}</p>
{/if}

{#if node}
	<section class="card mb-4">
		<div class="mb-4 flex flex-wrap items-center gap-2">
			<h1 class="text-lg font-semibold">{node.name}</h1>
			{#if node.online}<Badge tone="green">{t('nodes.online')}</Badge>
				<p class="mt-1 text-xs text-slate-500" data-testid="online-note">{t('nodes.onlineNote')}</p>
			{:else}<Badge>{t('nodes.offline')}</Badge>{/if}
			{#if node.expired}<Badge tone="red">{t('nodes.expired')}</Badge>{/if}
		</div>
		{#if node.online && canPing()}<PingCheck nodeId={id} />{/if}
		<dl class="grid grid-cols-[max-content_1fr] gap-x-6 gap-y-1.5 text-sm">
			<dt class="text-slate-500">{t('nodes.user')}</dt>
			<dd>{node.user.name || '—'}</dd>
			<dt class="text-slate-500">{t('nodes.ip')}</dt>
			<dd class="font-mono text-xs">{node.ips.join(', ')}</dd>
			<dt class="text-slate-500">{t('nodes.lastSeen')}</dt>
			<dd>{#if node.online}—{:else}<Time value={node.last_seen} />{/if}</dd>
			{#if node.location}
				<dt class="text-slate-500">{t('nodes.location')}</dt>
				<dd data-testid="node-location">
					<PlaceBadge place={node.location} online={node.online} />
					{#if node.online && node.location.online_unexpected}
						<span class="text-xs text-red-700">{t('loc.flag')}</span>
					{:else if !node.online && node.last_seen}
						<span class="text-xs text-slate-500">{t('loc.lastSeen')} <Time value={node.last_seen} /></span>
					{/if}
				</dd>
			{/if}
			<dt class="text-slate-500">{t('nodes.created')}</dt>
			<dd><Time value={node.created_at} /></dd>
			<dt class="text-slate-500">{t('nodes.expiry')}</dt>
			<dd><Time value={node.expiry} empty={t('nodes.noExpiry')} /></dd>
			<dt class="text-slate-500">{t('nodes.method')}</dt>
			<dd>{node.register_method}</dd>
			{#each extraRows as [label, value] (label)}
				<dt class="text-slate-500">{t(label)}</dt>
				<dd class={label === 'nodes.endpoints' ? 'font-mono text-xs' : ''}>{value}</dd>
			{/each}
		</dl>
		{#if extraRows.length > 0}<p class="mt-3 text-xs text-slate-400">{extraRows.map(([l]) => t(l)).join(', ')}: {t('nodes.fromDb')}</p>{/if}
	</section>

	<section class="card mb-4 space-y-5">
		<form
			class="flex flex-wrap items-end gap-2"
			onsubmit={(e) => {
				e.preventDefault();
				run(() => nodesApi.rename(id, name.trim()));
			}}
		>
			<label class="block min-w-64 flex-1 text-sm">
				{t('nodes.name')}
				<input class="input mt-1" bind:value={name} disabled={!isAdmin()} required maxlength="63" />
			</label>
			{#if isAdmin()}
				<button class="btn" disabled={busy || name.trim() === node.name}>{t('nodes.rename')}</button>
			{/if}
		</form>

		<form
			class="flex flex-wrap items-end gap-2"
			onsubmit={(e) => {
				e.preventDefault();
				run(() => nodesApi.setTags(id, tags.split(/[\s,]+/).filter(Boolean)));
			}}
		>
			<label class="block min-w-64 flex-1 text-sm">
				{t('nodes.tags')}
				<input class="input mt-1 font-mono" bind:value={tags} disabled={!isAdmin()} placeholder={t('nodes.tagsHint')} />
			</label>
			{#if isAdmin()}
				<button class="btn" disabled={busy || tags.trim() === node.tags.join(' ')}>{t('common.save')}</button>
			{/if}
		</form>

		<div>
			<h2 class="mb-1 text-sm font-medium">{t('nodes.routes')}</h2>
			{#if routeRows.length === 0}
				<p class="text-sm text-slate-500">{t('nodes.noRoutes')}</p>
			{/if}
			{#if routeRows.length > 0}
				<p class="mb-2 text-xs text-slate-500">{t('nodes.routesHelp')}</p>
				<ul class="space-y-1">
					{#each routeRows as r (r)}
						<li class="flex items-center gap-2 text-sm">
							<label class="flex items-center gap-2">
								<input type="checkbox" value={r} bind:group={approved} disabled={!isAdmin()} />
								<span class="font-mono text-xs">{r}</span>
							</label>
							{#if isExit(r)}<Badge tone="amber">{t('nodes.exitNode')}</Badge>{/if}
							{#if node.subnet_routes.includes(r)}<Badge tone="green">{t('nodes.serving')}</Badge>{/if}
							{#if !node.available_routes.includes(r)}<Badge>{t('routes.notAdvertised')}</Badge>{/if}
						</li>
					{/each}
				</ul>
			{/if}
			{#if isAdmin()}
				<form class="mt-3 flex flex-wrap items-end gap-2" onsubmit={addRoute}>
					<label class="block text-sm">
						{t('nodes.addRoute')}
						<input class="input mt-1 font-mono" bind:value={newRoute} placeholder="10.0.0.0/8" autocomplete="off" />
					</label>
					<button class="btn" type="submit" disabled={!newRoute.trim()}>{t('nodes.add')}</button>
				</form>
				<p class="mt-1 text-xs text-slate-500">{t('nodes.addRouteHelp')}</p>
				<button
					class="btn-primary mt-3"
					disabled={busy || !routesChanged}
					onclick={() => run(() => nodesApi.setRoutes(id, approved))}>{t('nodes.saveRoutes')}</button
				>
			{/if}
		</div>
	</section>

	<NodeActivity nodeId={id} />

	{#if isAdmin()}
		<section class="card flex flex-wrap gap-2">
			<button class="btn" disabled={busy || node.expired} onclick={() => (expireOpen = true)}>{t('nodes.expire')}</button>
			<button
				class="btn-danger"
				disabled={busy}
				onclick={() => {
					deleteName = '';
					deleteOpen = true;
				}}>{t('nodes.delete')}</button
			>
		</section>
	{/if}

	<Modal bind:open={expireOpen} title={t('nodes.expire')}>
		<p class="text-sm">{t('nodes.expireConfirm')}</p>
		{#snippet footer()}
			<button class="btn" onclick={() => (expireOpen = false)}>{t('common.cancel')}</button>
			<button
				class="btn-danger"
				disabled={busy}
				onclick={async () => {
					expireOpen = false;
					await run(() => nodesApi.expire(id));
				}}>{t('nodes.expire')}</button
			>
		{/snippet}
	</Modal>

	<Modal bind:open={deleteOpen} title={t('nodes.delete')}>
		<label class="block text-sm">
			{t('nodes.deleteConfirm')} <strong class="font-mono">{node.name}</strong>
			<input class="input mt-2 font-mono" bind:value={deleteName} autocomplete="off" />
		</label>
		{#snippet footer()}
			<button class="btn" onclick={() => (deleteOpen = false)}>{t('common.cancel')}</button>
			<button class="btn-danger" disabled={busy || deleteName !== node?.name} onclick={doDelete}>{t('common.delete')}</button>
		{/snippet}
	</Modal>
{/if}
