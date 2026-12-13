<script lang="ts">
	import { goto } from '$app/navigation';
	import { page } from '$app/state';
	import { login } from '#lib/api.ts';
	import { errorText } from '#lib/errors.ts';
	import { t } from '#lib/i18n/index.svelte.ts';
	import { setSession } from '#lib/session.svelte.ts';

	let username = $state('');
	let password = $state('');
	let busy = $state(false);
	let error = $state('');

	/** Only same-site paths are allowed as a post-login target. */
	function nextPath(): string {
		const n = page.url.searchParams.get('next') ?? '/';
		return n.startsWith('/') && !n.startsWith('//') && !n.startsWith('/login') ? n : '/';
	}

	async function submit(e: SubmitEvent) {
		e.preventDefault();
		busy = true;
		error = '';
		try {
			setSession(await login(username.trim(), password));
			password = '';
			await goto(nextPath(), { replaceState: true });
		} catch (err) {
			error = errorText(err);
			password = '';
		} finally {
			busy = false;
		}
	}
</script>

<form
	class="mx-auto mt-16 max-w-sm space-y-4 rounded-lg border border-slate-200 bg-white p-6 shadow-sm"
	onsubmit={submit}
>
	<h1 class="text-lg font-semibold">{t('login.title')}</h1>
	<label class="block text-sm">
		<span class="text-slate-600">{t('login.username')}</span>
		<input
			class="mt-1 w-full rounded border border-slate-300 px-3 py-2"
			name="username"
			autocomplete="username"
			autocapitalize="none"
			spellcheck="false"
			required
			bind:value={username}
		/>
	</label>
	<label class="block text-sm">
		<span class="text-slate-600">{t('login.password')}</span>
		<input
			class="mt-1 w-full rounded border border-slate-300 px-3 py-2"
			name="password"
			type="password"
			autocomplete="current-password"
			required
			bind:value={password}
		/>
	</label>
	{#if error}
		<p class="text-sm text-red-600" role="alert">{error}</p>
	{/if}
	<button
		class="w-full rounded bg-slate-900 px-3 py-2 text-white hover:bg-slate-700 disabled:opacity-50"
		type="submit"
		disabled={busy}
	>
		{busy ? t('login.busy') : t('login.submit')}
	</button>
</form>
