<script lang="ts">
	import type { Snippet } from 'svelte';
	import { page } from '$app/state';
	import { t } from '#lib/i18n/index.svelte.ts';
	import type { MessageKey } from '#lib/i18n/messages.ts';

	let { children }: { children: Snippet } = $props();
	const tabs: [string, MessageKey][] = [
		['/reports/locations', 'reports.locations'],
		['/reports/cleanup', 'reports.cleanup'],
		['/reports/versions', 'reports.versions']
	];
</script>

<nav class="mb-4 flex gap-1" aria-label={t('nav.reports')}>
	{#each tabs as [href, label] (href)}
		<a
			{href}
			class="btn {page.url.pathname.startsWith(href) ? 'btn-primary' : ''}"
			aria-current={page.url.pathname.startsWith(href) ? 'page' : undefined}>{t(label)}</a
		>
	{/each}
</nav>
{@render children()}
