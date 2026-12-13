<script lang="ts">
	import { diffLines, hunks } from '#lib/diff.ts';
	import { t, tf } from '#lib/i18n/index.svelte.ts';

	let { before, after }: { before: string; after: string } = $props();

	const lines = $derived(diffLines(before, after));
	const view = $derived(hunks(lines));
	const added = $derived(lines.filter((l) => l.kind === 'add').length);
	const removed = $derived(lines.filter((l) => l.kind === 'del').length);
	const cls = { same: '', add: 'bg-emerald-50 text-emerald-900', del: 'bg-red-50 text-red-900' };
	const sign = { same: ' ', add: '+', del: '-' };
</script>

<p class="mb-2 text-xs text-slate-500" data-testid="diff-summary">
	{#if added + removed === 0}{t('policy.noChanges')}{:else}{tf('policy.diffSummary', { add: added, del: removed })}{/if}
</p>
{#if added + removed > 0}
	<div class="max-h-[50vh] overflow-auto rounded border border-slate-200 font-mono text-xs leading-5">
		{#each view as l, i (i)}
			{#if l.kind === 'gap'}
				<div class="bg-slate-50 px-2 text-slate-400">⋯ {tf('policy.unchangedLines', { n: l.count })}</div>
			{:else}
				<div class={['flex whitespace-pre', cls[l.kind]]}>
					<span class="w-10 shrink-0 pr-2 text-right text-slate-400 select-none">{l.a ?? ''}</span>
					<span class="w-10 shrink-0 pr-2 text-right text-slate-400 select-none">{l.b ?? ''}</span>
					<span class="w-4 shrink-0 select-none">{sign[l.kind]}</span><span>{l.text}</span>
				</div>
			{/if}
		{/each}
	</div>
{/if}
