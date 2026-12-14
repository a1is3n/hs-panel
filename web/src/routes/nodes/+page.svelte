<script lang="ts">
	import { goto } from '$app/navigation';
	import { page as appPage } from '$app/state';
	import { nodes as nodesApi, users as usersApi, type Node, type User } from '#lib/api.ts';
	import { errorText } from '#lib/errors.ts';
	import { t, tf } from '#lib/i18n/index.svelte.ts';
	import { isAdmin } from '#lib/session.svelte.ts';
	import type { MessageKey } from '#lib/i18n/messages.ts';
	import Badge from '#lib/components/Badge.svelte';
	import Modal from '#lib/components/Modal.svelte';
	import PlaceBadge from '#lib/components/PlaceBadge.svelte';
	import Time from '#lib/components/Time.svelte';
	import LiveStatus from '#lib/components/LiveStatus.svelte';
	import Pager from '#lib/components/Pager.svelte';
	import { pageOf } from '#lib/pager.svelte.ts';
	import { live } from '#lib/live.svelte.ts';

	type Filter = 'all' | 'online' | 'offline' | 'expired';
	type SortKey = 'name' | 'user' | 'last_seen';

	let list = $state<Node[]>([]);
	let loading = $state(true);
	let error = $state('');
	let q = $state('');
	let filter = $state<Filter>('all');
	let sortKey = $state<SortKey>('name');
	let sortAsc = $state(true);
	// Location filter: a place label as shown in the Location column; '' = all.
	// Pre-set by links from the locations report (/nodes?location=…).
	let place = $state(appPage.url.searchParams.get('location') ?? '');
	let page = $state(0);
	// A new search, filter or sort starts at the first page.
	$effect(() => {
		void [q, filter, place, sortKey, sortAsc];
		page = 0;
	});

	async function load() {
		loading = true;
		error = '';
		try {
			list = await nodesApi.list();
		} catch (e) {
			error = errorText(e);
		} finally {
			loading = false;
		}
	}
	$effect(() => {
		load();
	});
	// The shared event stream replaces the list after every poll.
	$effect(() => {
		if (live.nodes) {
			list = live.nodes;
			loading = false;
			error = '';
		}
	});

	const shown = $derived.by(() => {
		const needle = q.trim().toLowerCase();
		const out = list.filter((n) => {
			if (place && placeLabel(n) !== place) return false;
			if (filter === 'online' && !n.online) return false;
			if (filter === 'offline' && n.online) return false;
			if (filter === 'expired' && !n.expired) return false;
			if (!needle) return true;
			return [n.name, n.user.name, n.extra?.hostname ?? '', n.extra?.os ?? '', placeLabel(n), ...n.ips, ...n.tags]
				.join(' ')
				.toLowerCase()
				.includes(needle);
		});
		const key = (n: Node) =>
			sortKey === 'name' ? n.name : sortKey === 'user' ? n.user.name : (n.last_seen ?? '');
		out.sort((a, b) => key(a).localeCompare(key(b)) * (sortAsc ? 1 : -1));
		return out;
	});

	const placeLabel = (n: Node) =>
		n.location ? n.location.name || t(('kind.' + n.location.kind) as MessageKey) : '';
	// Places present in the list, most nodes first.
	const places = $derived.by(() => {
		const count = new Map<string, number>();
		for (const n of list) {
			const l = placeLabel(n);
			if (l) count.set(l, (count.get(l) ?? 0) + 1);
		}
		return [...count].sort((a, b) => b[1] - a[1] || a[0].localeCompare(b[0]));
	});

	function sortBy(k: SortKey) {
		if (sortKey === k) sortAsc = !sortAsc;
		else {
			sortKey = k;
			sortAsc = k !== 'last_seen';
		}
	}
	const arrow = (k: SortKey) => (sortKey === k ? (sortAsc ? ' ↑' : ' ↓') : '');

	// ---- register ----
	let regOpen = $state(false);
	let regUser = $state('');
	let regId = $state('');
	let regError = $state('');
	let regBusy = $state(false);
	let userList = $state<User[]>([]);

	async function openRegister() {
		regError = '';
		regId = '';
		regOpen = true;
		try {
			userList = await usersApi.list();
			regUser ||= userList[0]?.name ?? '';
		} catch (e) {
			regError = errorText(e);
		}
	}
	async function register(e: SubmitEvent) {
		e.preventDefault();
		regBusy = true;
		regError = '';
		try {
			const n = await nodesApi.register(regUser, regId);
			regOpen = false;
			await goto(`/nodes/${n.id}`);
		} catch (err) {
			regError = errorText(err);
		} finally {
			regBusy = false;
		}
	}

	const filters: [Filter, Parameters<typeof t>[0]][] = [
		['all', 'nodes.filterAll'],
		['online', 'nodes.filterOnline'],
		['offline', 'nodes.filterOffline'],
		['expired', 'nodes.filterExpired']
	];
</script>

<section class="card">
	<div class="mb-4 flex flex-wrap items-center gap-3">
		<h1 class="text-lg font-semibold">{t('nodes.title')}</h1>
		<span class="text-sm text-slate-500">{tf('nodes.count', { n: shown.length })}</span>
		<LiveStatus />
		<div class="ml-auto flex gap-2">
			{#if isAdmin()}
				<button class="btn-primary" onclick={openRegister}>{t('nodes.register')}</button>
			{/if}
			<button class="btn" onclick={load} disabled={loading}>{t('common.refresh')}</button>
		</div>
	</div>

	<div class="mb-4 flex flex-wrap items-center gap-3">
		<input
			class="input max-w-xs"
			type="search"
			placeholder={t('nodes.searchHint')}
			aria-label={t('common.search')}
			bind:value={q}
		/>
		<div class="flex gap-1" role="group">
			{#each filters as [f, label] (f)}
				<button
					class={['btn-sm', filter === f && 'border-slate-800 bg-slate-800 text-white hover:bg-slate-700']}
					aria-pressed={filter === f}
					onclick={() => (filter = f)}>{t(label)}</button
				>
			{/each}
		</div>
		<label class="flex items-center gap-2 text-sm">
			<span class="sr-only">{t('nodes.location')}</span>
			<select class="rounded border border-slate-300 px-2 py-1" bind:value={place} data-testid="place-filter">
				<option value="">{t('nodes.allPlaces')}</option>
				{#each places as [label, n] (label)}
					<option value={label}>{label} ({n})</option>
				{/each}
				{#if place && !places.some(([l]) => l === place)}<option value={place}>{place} (0)</option>{/if}
			</select>
		</label>
	</div>

	{#if error}
		<p class="mb-4 text-sm text-red-600" role="alert">{error}</p>
	{/if}

	{#if loading && list.length === 0}
		<p class="text-sm text-slate-500">{t('common.loading')}</p>
	{:else if shown.length === 0}
		<p class="text-sm text-slate-500">{t('nodes.empty')}</p>
	{:else}
		<div class="overflow-x-auto">
			<table class="w-full text-left text-sm">
				<thead class="border-b border-slate-200 text-slate-500">
					<tr>
						<th class="th"><button onclick={() => sortBy('name')}>{t('nodes.name')}{arrow('name')}</button></th>
						<th class="th"><button onclick={() => sortBy('user')}>{t('nodes.user')}{arrow('user')}</button></th>
						<th class="th">{t('nodes.ip')}</th>
						<th class="th">{t('nodes.status')}</th>
						<th class="th">
							<button onclick={() => sortBy('last_seen')}>{t('nodes.lastSeen')}{arrow('last_seen')}</button>
						</th>
						<th class="th">{t('nodes.location')}</th>
						<th class="th">{t('nodes.os')}</th>
						<th class="th">{t('nodes.tags')}</th>
					</tr>
				</thead>
				<tbody>
					{#each pageOf(shown, page) as n (n.id)}
						<tr class="border-b border-slate-100 hover:bg-slate-50">
							<td class="td font-medium"><a class="hover:underline" href="/nodes/{n.id}">{n.name}</a></td>
							<td class="td">{n.user.name || '—'}</td>
							<td class="td font-mono text-xs">{n.ips.find((ip) => !ip.includes(':')) ?? n.ips[0] ?? ''}</td>
							<td class="td">
								<span class="flex gap-1">
									{#if n.online}<Badge tone="green">{t('nodes.online')}</Badge>{:else}<Badge>{t('nodes.offline')}</Badge>{/if}
									{#if n.expired}<Badge tone="red">{t('nodes.expired')}</Badge>{/if}
								</span>
							</td>
							<td class="td whitespace-nowrap">{#if n.online}—{:else}<Time value={n.last_seen} />{/if}</td>
							<td class="td"><PlaceBadge place={n.location} online={n.online} /></td>
							<td class="td text-xs text-slate-600">
								{n.extra?.os ?? ''}
								{#if n.extra?.client_version}<span class={n.version_status === 'outdated' ? 'text-amber-700' : 'text-slate-400'}
										>· {n.extra.client_version.split('-')[0]}</span
									>{/if}
							</td>
							<td class="td">
								<span class="flex flex-wrap gap-1">
									{#each n.tags as tag (tag)}<Badge tone="blue">{tag}</Badge>{/each}
								</span>
							</td>
						</tr>
					{/each}
				</tbody>
			</table>
		</div>
		<Pager total={shown.length} bind:page />
	{/if}
</section>

<Modal bind:open={regOpen} title={t('nodes.register')}>
	<form id="register-form" class="space-y-3" onsubmit={register}>
		<p class="text-sm text-slate-600">{t('nodes.registerHelp')}</p>
		<label class="block text-sm">
			{t('nodes.user')}
			<select class="input mt-1" bind:value={regUser} required>
				{#each userList as u (u.id)}<option value={u.name}>{u.name}</option>{/each}
			</select>
		</label>
		<label class="block text-sm">
			{t('nodes.registerId')}
			<input class="input mt-1 font-mono" bind:value={regId} required autocomplete="off" />
		</label>
		{#if regError}<p class="text-sm text-red-600" role="alert">{regError}</p>{/if}
	</form>
	{#snippet footer()}
		<button class="btn" onclick={() => (regOpen = false)}>{t('common.cancel')}</button>
		<button class="btn-primary" type="submit" form="register-form" disabled={regBusy}>{t('nodes.register')}</button>
	{/snippet}
</Modal>
