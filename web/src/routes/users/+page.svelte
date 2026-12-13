<script lang="ts">
	import { users as usersApi, type User } from '#lib/api.ts';
	import { errorText } from '#lib/errors.ts';
	import { t, tf } from '#lib/i18n/index.svelte.ts';
	import { isAdmin } from '#lib/session.svelte.ts';
	import Modal from '#lib/components/Modal.svelte';
	import Time from '#lib/components/Time.svelte';

	let list = $state<User[]>([]);
	let loading = $state(true);
	let error = $state('');

	async function load() {
		loading = true;
		try {
			list = await usersApi.list();
		} catch (e) {
			error = errorText(e);
		} finally {
			loading = false;
		}
	}
	$effect(() => {
		load();
	});

	// One dialog for create / rename / delete.
	type Mode = 'create' | 'rename' | 'delete';
	let mode = $state<Mode>('create');
	let open = $state(false);
	let target = $state<User | null>(null);
	let form = $state({ name: '', display_name: '', email: '' });
	let formError = $state('');
	let busy = $state(false);

	function show(m: Mode, u: User | null = null) {
		mode = m;
		target = u;
		form = { name: u?.name ?? '', display_name: '', email: '' };
		formError = '';
		open = true;
	}

	async function submit(e?: SubmitEvent) {
		e?.preventDefault();
		busy = true;
		formError = '';
		try {
			if (mode === 'create') await usersApi.create(form.name.trim(), form.display_name.trim(), form.email.trim());
			else if (mode === 'rename' && target) await usersApi.rename(target.id, form.name.trim());
			else if (mode === 'delete' && target) await usersApi.remove(target.id);
			open = false;
			error = '';
			await load();
		} catch (err) {
			formError = errorText(err);
		} finally {
			busy = false;
		}
	}

	const titles: Record<Mode, Parameters<typeof t>[0]> = {
		create: 'users.create',
		rename: 'users.rename',
		delete: 'users.delete'
	};
</script>

<section class="card">
	<div class="mb-4 flex items-center gap-3">
		<h1 class="text-lg font-semibold">{t('users.title')}</h1>
		<div class="ml-auto flex gap-2">
			{#if isAdmin()}<button class="btn-primary" onclick={() => show('create')}>{t('users.create')}</button>{/if}
			<button class="btn" onclick={load} disabled={loading}>{t('common.refresh')}</button>
		</div>
	</div>
	{#if error}<p class="mb-4 text-sm text-red-600" role="alert">{error}</p>{/if}
	{#if !loading && list.length === 0}
		<p class="text-sm text-slate-500">{t('users.empty')}</p>
	{:else}
		<table class="w-full text-left text-sm">
			<thead class="border-b border-slate-200 text-slate-500">
				<tr>
					<th class="th">{t('users.name')}</th>
					<th class="th">{t('users.displayName')}</th>
					<th class="th">{t('users.email')}</th>
					<th class="th">{t('users.nodes')}</th>
					<th class="th">{t('users.created')}</th>
					{#if isAdmin()}<th class="th"><span class="sr-only">{t('common.actions')}</span></th>{/if}
				</tr>
			</thead>
			<tbody>
				{#each list as u (u.id)}
					<tr class="border-b border-slate-100">
						<td class="td font-medium">{u.name}</td>
						<td class="td">{u.display_name}</td>
						<td class="td">{u.email}</td>
						<td class="td tabular-nums">
							{#if u.node_count > 0}<a class="hover:underline" href="/nodes">{u.node_count}</a>{:else}0{/if}
						</td>
						<td class="td"><Time value={u.created_at} /></td>
						{#if isAdmin()}
							<td class="td">
								<span class="flex justify-end gap-1">
									<button class="btn-sm" aria-label="{t('users.rename')} {u.name}" onclick={() => show('rename', u)}
										>{t('users.rename')}</button
									>
									<button
										class="btn-sm"
										aria-label="{t('users.delete')} {u.name}"
										disabled={u.node_count > 0}
										title={u.node_count > 0 ? t('users.hasNodes') : ''}
										onclick={() => show('delete', u)}>{t('users.delete')}</button
									>
								</span>
							</td>
						{/if}
					</tr>
				{/each}
			</tbody>
		</table>
	{/if}
</section>

<Modal bind:open title={t(titles[mode])}>
	{#if mode === 'delete'}
		<p class="text-sm">{tf('users.deleteConfirm', { name: target?.name ?? '' })}</p>
	{:else}
		<form id="user-form" class="space-y-3" onsubmit={submit}>
			<label class="block text-sm">
				{t('users.name')}
				<input class="input mt-1" bind:value={form.name} required maxlength="63" autocomplete="off" />
			</label>
			{#if mode === 'create'}
				<label class="block text-sm">
					{t('users.displayName')}
					<input class="input mt-1" bind:value={form.display_name} autocomplete="off" />
				</label>
				<label class="block text-sm">
					{t('users.email')}
					<input class="input mt-1" type="email" bind:value={form.email} autocomplete="off" />
				</label>
			{/if}
		</form>
	{/if}
	{#if formError}<p class="mt-3 text-sm text-red-600" role="alert">{formError}</p>{/if}
	{#snippet footer()}
		<button class="btn" onclick={() => (open = false)}>{t('common.cancel')}</button>
		{#if mode === 'delete'}
			<button class="btn-danger" disabled={busy} onclick={() => submit()}>{t('common.delete')}</button>
		{:else}
			<button class="btn-primary" type="submit" form="user-form" disabled={busy}>{t('common.save')}</button>
		{/if}
	{/snippet}
</Modal>
