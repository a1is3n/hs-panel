<script lang="ts">
	import '../app.css';
	import favicon from '#lib/assets/favicon.svg';
	import { goto } from '$app/navigation';
	import { page } from '$app/state';
	import { i18n, setLocale, t, availableLocales } from '#lib/i18n/index.svelte.ts';
	import { session, setSession, isAdmin } from '#lib/session.svelte.ts';
	import { theme, themes, setTheme, watchSystemTheme, type Theme } from '#lib/theme.svelte.ts';
	import type { MessageKey } from '#lib/i18n/messages.ts';
	import { me, logout } from '#lib/api.ts';
	import { startLive, stopLive } from '#lib/live.svelte.ts';
	import type { LayoutProps } from './$types';

	let { children }: LayoutProps = $props();

	const onLogin = $derived(page.url.pathname === '/login');

	// Probe the session once; send anonymous visitors to the login page.
	$effect(() => {
		if (session.checked) return;
		me()
			.then(setSession)
			.catch(() => {
				setSession(null);
				if (!onLogin) {
					goto('/login?next=' + encodeURIComponent(page.url.pathname + page.url.search));
				}
			});
	});

	// One event stream per tab while signed in.
	$effect(() => {
		if (session.info) startLive();
		else stopLive();
	});

	async function signOut() {
		try {
			await logout();
		} finally {
			setSession(null);
			await goto('/login');
		}
	}

	$effect(() => watchSystemTheme());

	const nav = $derived([
		{ href: '/nodes', label: t('nav.nodes'), show: true },
		{ href: '/events', label: t('nav.events'), show: true },
		{ href: '/reports/locations', match: '/reports', label: t('nav.reports'), show: true },
		{ href: '/users', label: t('nav.users'), show: true },
		{ href: '/routes', label: t('nav.routes'), show: true },
		{ href: '/keys', label: t('nav.keys'), show: true },
		{ href: '/policy', label: t('nav.policy'), show: true },
		{ href: '/', label: t('nav.health'), show: true },
		{ href: '/audit', label: t('nav.audit'), show: isAdmin() }
	]);
</script>

<svelte:head>
	<link rel="icon" href={favicon} />
	<title>{t('app.title')}</title>
</svelte:head>

<div class="min-h-screen bg-slate-50 text-slate-900">
	<header class="border-b border-slate-200 bg-white">
		<div class="mx-auto flex max-w-6xl items-center gap-6 px-6 py-3 whitespace-nowrap">
		<span class="font-semibold">{t('app.title')}</span>
		{#if session.info}
			<nav class="flex gap-3.5 text-sm">
				{#each nav.filter((n) => n.show) as n (n.href)}
					<a
						href={n.href}
						class={[
							'hover:text-slate-900',
							(n.href === '/' ? page.url.pathname === '/' : page.url.pathname.startsWith(n.match ?? n.href))
								? 'font-medium text-slate-900'
								: 'text-slate-500'
						]}>{n.label}</a
					>
				{/each}
			</nav>
		{/if}
		<div class="ml-auto flex items-center gap-3 text-sm">
			<label class="flex items-center gap-2">
				<span class="sr-only">{t('theme.label')}</span>
				<select
					class="rounded border border-slate-300 px-2 py-1"
					value={theme.value}
					onchange={(e) => setTheme(e.currentTarget.value as Theme)}
					data-testid="theme"
				>
					{#each themes as th (th)}
						<option value={th}>{t(('theme.' + th) as MessageKey)}</option>
					{/each}
				</select>
			</label>
			<label class="flex items-center gap-2">
				<span class="sr-only">{t('nav.language')}</span>
				<select
					class="rounded border border-slate-300 px-2 py-1"
					value={i18n.locale}
					onchange={(e) => setLocale(e.currentTarget.value as (typeof availableLocales)[number])}
				>
					{#each availableLocales as l (l)}
						<option value={l}>{l.toUpperCase()}</option>
					{/each}
				</select>
			</label>
			{#if session.info}
				<span class="text-slate-600" data-testid="current-user">
					{session.info.user.display_name}
					<span class="ml-1 rounded bg-slate-100 px-1.5 py-0.5 text-xs text-slate-500">
						{t(session.info.user.role === 'admin' ? 'role.admin' : 'role.viewer')}
					</span>
				</span>
				<button class="rounded border border-slate-300 px-3 py-1 hover:bg-slate-100" onclick={signOut}>
					{t('nav.logout')}
				</button>
			{/if}
		</div>
		</div>
	</header>
	<main class="mx-auto max-w-6xl p-6">
		{#if onLogin || session.info}
			{@render children()}
		{/if}
	</main>
</div>
