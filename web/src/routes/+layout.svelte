<script lang="ts">
	import '../app.css';
	import favicon from '#lib/assets/favicon.svg';
	import { i18n, setLocale, t, availableLocales } from '#lib/i18n/index.svelte.ts';
	import type { LayoutProps } from './$types';

	let { children }: LayoutProps = $props();
</script>

<svelte:head>
	<link rel="icon" href={favicon} />
	<title>{t('app.title')}</title>
</svelte:head>

<div class="min-h-screen bg-slate-50 text-slate-900">
	<header class="flex items-center justify-between border-b border-slate-200 bg-white px-6 py-3">
		<span class="font-semibold">{t('app.title')}</span>
		<label class="flex items-center gap-2 text-sm">
			<span class="text-slate-500">{t('nav.language')}</span>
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
	</header>
	<main class="mx-auto max-w-3xl p-6">
		{@render children()}
	</main>
</div>
