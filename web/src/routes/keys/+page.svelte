<script lang="ts">
	import {
		apiKeys,
		preAuthKeys,
		users as usersApi,
		type ApiKey,
		type CreatedPreAuthKey,
		type PreAuthKey,
		type User
	} from '#lib/api.ts';
	import { errorText } from '#lib/errors.ts';
	import { t } from '#lib/i18n/index.svelte.ts';
	import { isAdmin } from '#lib/session.svelte.ts';
	import Badge from '#lib/components/Badge.svelte';
	import Pager from '#lib/components/Pager.svelte';
	import { pageOf } from '#lib/pager.svelte.ts';
	import CopyButton from '#lib/components/CopyButton.svelte';
	import Modal from '#lib/components/Modal.svelte';
	import Time from '#lib/components/Time.svelte';

	let keys = $state<PreAuthKey[]>([]);
	let apis = $state<ApiKey[]>([]);
	let userList = $state<User[]>([]);
	let error = $state('');
	let busy = $state(false);

	async function load() {
		error = '';
		try {
			const [k, u] = await Promise.all([preAuthKeys.list(), usersApi.list()]);
			keys = k;
			userList = u;
			if (isAdmin()) apis = await apiKeys.list();
		} catch (e) {
			error = errorText(e);
		}
	}
	$effect(() => {
		load();
	});

	async function act(op: () => Promise<void>) {
		busy = true;
		error = '';
		try {
			await op();
			await load();
		} catch (e) {
			error = errorText(e);
		} finally {
			busy = false;
		}
	}

	// ---- create ----
	const durations: [string, Parameters<typeof t>[0]][] = [
		['1h', 'keys.h1'],
		['24h', 'keys.d1'],
		['168h', 'keys.d7'],
		['720h', 'keys.d30'],
		['2160h', 'keys.d90']
	];
	let createOpen = $state(false);
	let form = $state({ user_id: 0, reusable: false, ephemeral: false, expires_in: '24h', tags: '' });
	let createError = $state('');
	let created = $state<CreatedPreAuthKey | null>(null);

	async function openCreate() {
		createError = '';
		created = null;
		if (userList.length === 0) {
			try {
				userList = await usersApi.list();
			} catch (e) {
				error = errorText(e);
				return;
			}
		}
		form = {
			user_id: userList[0]?.id ?? 0,
			reusable: false,
			ephemeral: false,
			expires_in: '24h',
			tags: ''
		};
		createOpen = true;
	}
	async function create(e: SubmitEvent) {
		e.preventDefault();
		busy = true;
		createError = '';
		try {
			created = await preAuthKeys.create({
				user_id: Number(form.user_id),
				reusable: form.reusable,
				ephemeral: form.ephemeral,
				expires_in: form.expires_in,
				tags: form.tags.split(/[\s,]+/).filter(Boolean)
			});
			await load();
		} catch (err) {
			createError = errorText(err);
		} finally {
			busy = false;
		}
	}
	// Forget the secret as soon as the dialog closes.
	$effect(() => {
		if (!createOpen) created = null;
	});

	// ---- confirm ----
	let confirm = $state<{ text: string; run: () => Promise<void> } | null>(null);
	let confirmOpen = $state(false);
	function ask(text: string, run: () => Promise<void>) {
		confirm = { text, run };
		confirmOpen = true;
	}
	const ownKnown = $derived(apis.some((k) => k.current));
	let keysPage = $state(0);
	let apisPage = $state(0);
</script>

{#if error}<p class="mb-4 rounded border border-red-200 bg-red-50 p-3 text-sm text-red-700" role="alert">{error}</p>{/if}

<section class="card mb-4">
	<div class="mb-1 flex items-center gap-3">
		<h1 class="text-lg font-semibold">{t('keys.preauth')}</h1>
		<div class="ml-auto flex gap-2">
			{#if isAdmin()}<button class="btn-primary" onclick={openCreate}>{t('keys.create')}</button>{/if}
			<button class="btn" onclick={load} disabled={busy}>{t('common.refresh')}</button>
		</div>
	</div>
	<p class="mb-4 text-sm text-slate-500">{t('keys.preauthHelp')}</p>
	{#if keys.length === 0}
		<p class="text-sm text-slate-500">{t('keys.empty')}</p>
	{:else}
		<table class="w-full text-left text-sm">
			<thead class="border-b border-slate-200 text-slate-500">
				<tr>
					<th class="th">ID</th>
					<th class="th">{t('keys.user')}</th>
					<th class="th">{t('keys.status')}</th>
					<th class="th">{t('keys.expires')}</th>
					<th class="th">{t('keys.tags')}</th>
					{#if isAdmin()}<th class="th"><span class="sr-only">{t('common.actions')}</span></th>{/if}
				</tr>
			</thead>
			<tbody>
				{#each pageOf(keys, keysPage) as k (k.id)}
					<tr class="border-b border-slate-100" data-testid="preauthkey-{k.id}">
						<td class="td tabular-nums">{k.id}</td>
						<td class="td">{k.user?.name ?? '—'}</td>
						<td class="td">
							<span class="flex flex-wrap gap-1">
								{#if k.expired}<Badge tone="red">{t('keys.expired')}</Badge>{:else}<Badge tone="green">{t('keys.active')}</Badge>{/if}
								{#if k.reusable}<Badge>{t('keys.reusable')}</Badge>{/if}
								{#if k.ephemeral}<Badge>{t('keys.ephemeral')}</Badge>{/if}
								{#if k.used}<Badge tone="blue">{t('keys.used')}</Badge>{/if}
							</span>
						</td>
						<td class="td"><Time value={k.expiration} /></td>
						<td class="td"><span class="flex flex-wrap gap-1">{#each k.tags as tag (tag)}<Badge tone="blue">{tag}</Badge>{/each}</span></td>
						{#if isAdmin()}
							<td class="td">
								<span class="flex justify-end gap-1">
									<button class="btn-sm" disabled={busy || k.expired} onclick={() => ask(t('keys.expireConfirm'), () => preAuthKeys.expire(k.id))}
										>{t('keys.expire')}</button
									>
									<button class="btn-sm" disabled={busy} onclick={() => ask(t('keys.deleteConfirm'), () => preAuthKeys.remove(k.id))}
										>{t('keys.delete')}</button
									>
								</span>
							</td>
						{/if}
					</tr>
				{/each}
			</tbody>
		</table>
		<Pager total={keys.length} bind:page={keysPage} />
	{/if}
</section>

{#if isAdmin()}
	<section class="card">
		<h2 class="mb-1 text-lg font-semibold">{t('keys.api')}</h2>
		<p class="mb-4 text-sm text-slate-500">{t('keys.apiHelp')}</p>
		{#if apis.length > 0 && !ownKnown}<p class="mb-3 text-sm text-amber-700">{t('keys.ownUnknown')}</p>{/if}
		<table class="w-full text-left text-sm">
			<thead class="border-b border-slate-200 text-slate-500">
				<tr>
					<th class="th">{t('keys.prefix')}</th>
					<th class="th">{t('keys.expires')}</th>
					<th class="th">{t('keys.lastSeen')}</th>
					<th class="th"><span class="sr-only">{t('common.actions')}</span></th>
				</tr>
			</thead>
			<tbody>
				{#each pageOf(apis, apisPage) as k (k.id)}
					<tr class="border-b border-slate-100">
						<td class="td font-mono text-xs">
							{k.prefix}
							{#if k.current}<Badge tone="blue">{t('keys.current')}</Badge>{/if}
							{#if k.expired}<Badge tone="red">{t('keys.expired')}</Badge>{/if}
						</td>
						<td class="td"><Time value={k.expiration} /></td>
						<td class="td"><Time value={k.last_seen} /></td>
						<td class="td">
							<span class="flex justify-end gap-1">
								<button
									class="btn-sm"
									disabled={busy || k.current || k.expired || !ownKnown}
									onclick={() => ask(t('keys.expireConfirm'), () => apiKeys.expire(k.prefix))}>{t('keys.expire')}</button
								>
								<button
									class="btn-sm"
									disabled={busy || k.current || !ownKnown}
									onclick={() => ask(t('keys.deleteConfirm'), () => apiKeys.remove(k.prefix))}>{t('keys.delete')}</button
								>
							</span>
						</td>
					</tr>
				{/each}
			</tbody>
		</table>
		<Pager total={apis.length} bind:page={apisPage} />
	</section>
{/if}

<Modal bind:open={createOpen} title={created ? t('keys.created') : t('keys.create')}>
	{#if created}
		<p class="mb-2 text-sm font-medium text-amber-800">{t('keys.onceWarning')}</p>
		<div class="mb-4 flex items-center gap-2">
			<code class="flex-1 rounded bg-slate-100 px-2 py-1 text-xs break-all" data-testid="new-key">{created.secret}</code>
			<CopyButton text={created.secret} />
		</div>
		{#if created.commands}
			<h3 class="mb-1 text-sm font-medium">{t('keys.commands')}</h3>
			{#each Object.entries(created.commands) as [os, cmd] (os)}
				<div class="mb-2">
					<div class="flex items-center justify-between text-xs text-slate-500">{os} <CopyButton text={cmd} /></div>
					<code class="block rounded bg-slate-100 px-2 py-1 text-xs break-all">{cmd}</code>
				</div>
			{/each}
		{/if}
	{:else}
		<form id="key-form" class="space-y-3" onsubmit={create}>
			<label class="block text-sm">
				{t('keys.user')}
				<select class="input mt-1" bind:value={form.user_id}>
					{#each userList as u (u.id)}<option value={u.id}>{u.name}</option>{/each}
					<option value={0}>{t('keys.noUser')}</option>
				</select>
			</label>
			<label class="block text-sm">
				{t('keys.validFor')}
				<select class="input mt-1" bind:value={form.expires_in}>
					{#each durations as [d, label] (d)}<option value={d}>{t(label)}</option>{/each}
				</select>
			</label>
			<label class="flex items-start gap-2 text-sm">
				<input type="checkbox" class="mt-1" bind:checked={form.reusable} />
				<span>{t('keys.reusable')}<span class="block text-xs text-slate-500">{t('keys.reusableHelp')}</span></span>
			</label>
			<label class="flex items-start gap-2 text-sm">
				<input type="checkbox" class="mt-1" bind:checked={form.ephemeral} />
				<span>{t('keys.ephemeral')}<span class="block text-xs text-slate-500">{t('keys.ephemeralHelp')}</span></span>
			</label>
			<label class="block text-sm">
				{t('keys.tags')}
				<input class="input mt-1 font-mono" bind:value={form.tags} placeholder={t('nodes.tagsHint')} />
			</label>
			{#if createError}<p class="text-sm text-red-600" role="alert">{createError}</p>{/if}
		</form>
	{/if}
	{#snippet footer()}
		{#if created}
			<button class="btn-primary" onclick={() => (createOpen = false)}>{t('common.close')}</button>
		{:else}
			<button class="btn" onclick={() => (createOpen = false)}>{t('common.cancel')}</button>
			<button class="btn-primary" type="submit" form="key-form" disabled={busy}>{t('keys.create')}</button>
		{/if}
	{/snippet}
</Modal>

<Modal bind:open={confirmOpen} title={t('common.actions')}>
	<p class="text-sm">{confirm?.text}</p>
	{#snippet footer()}
		<button class="btn" onclick={() => (confirmOpen = false)}>{t('common.cancel')}</button>
		<button
			class="btn-danger"
			disabled={busy}
			onclick={() => {
				confirmOpen = false;
				if (confirm) act(confirm.run);
			}}>{t('common.yes')}</button
		>
	{/snippet}
</Modal>
