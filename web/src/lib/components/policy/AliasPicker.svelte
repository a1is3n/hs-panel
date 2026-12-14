<script lang="ts">
	import { t } from '#lib/i18n/index.svelte.ts';
	import { joinDst, validPorts, type PolicyDoc } from '#lib/policy.ts';
	import AliasChip from './AliasChip.svelte';

	let {
		values = $bindable([]),
		suggestions,
		doc,
		label,
		withPorts = false,
		free = false,
		testid
	}: {
		values?: string[];
		/** Offered while typing; any other text is accepted too. */
		suggestions: string[];
		doc?: PolicyDoc;
		label: string;
		/** Destination entries: alias plus a ports field ("alias:ports"). */
		withPorts?: boolean;
		/** Plain values (e.g. SSH users), not aliases. */
		free?: boolean;
		testid?: string;
	} = $props();

	const listId = `alias-${Math.random().toString(36).slice(2)}`;
	let entry = $state('');
	let ports = $state('*');
	let err = $state('');

	function add() {
		const a = entry.trim();
		if (!a) return;
		if (withPorts && !validPorts(ports)) {
			err = t('pol.badPorts');
			return;
		}
		const v = withPorts ? joinDst(a, ports) : a;
		if (!values.includes(v)) values = [...values, v];
		entry = '';
		ports = '*';
		err = '';
	}
	function remove(v: string) {
		values = values.filter((x) => x !== v);
	}
</script>

<div class="text-sm" data-testid={testid}>
	<div class="mb-1 font-medium">{label}</div>
	<div class="mb-2 flex min-h-8 flex-wrap gap-1.5 rounded border border-slate-200 p-1.5">
		{#each values as v (v)}
			<span class="inline-flex items-center gap-0.5">
				{#if free}<span class="rounded bg-slate-100 px-1.5 py-0.5 font-mono text-xs">{v}</span>{:else}<AliasChip
						value={v}
						{doc}
						dst={withPorts}
					/>{/if}
				<button
					class="rounded px-1 text-slate-400 hover:bg-slate-100 hover:text-red-700"
					aria-label="{t('common.delete')} {v}"
					onclick={() => remove(v)}>×</button
				>
			</span>
		{:else}
			<span class="px-1 py-0.5 text-xs text-slate-400">{t('pol.noneYet')}</span>
		{/each}
	</div>
	<div class="flex gap-2">
		<input
			class="input flex-1 font-mono"
			list={listId}
			bind:value={entry}
			placeholder={free ? t('pol.valueHint') : t('pol.aliasHint')}
			aria-label={label}
			onkeydown={(e) => {
				if (e.key === 'Enter') {
					e.preventDefault();
					add();
				}
			}}
		/>
		{#if withPorts}
			<input
				class="input w-36 font-mono"
				bind:value={ports}
				placeholder="*, 22, 80,443"
				aria-label={t('pol.ports')}
				title={t('pol.portsHint')}
				onkeydown={(e) => {
					if (e.key === 'Enter') {
						e.preventDefault();
						add();
					}
				}}
			/>
		{/if}
		<button class="btn" type="button" onclick={add} disabled={!entry.trim()}>{t('pol.add')}</button>
	</div>
	{#if err}<p class="mt-1 text-xs text-red-700" role="alert">{err}</p>{/if}
	<datalist id={listId}>
		{#each suggestions as s (s)}<option value={s}></option>{/each}
	</datalist>
</div>
