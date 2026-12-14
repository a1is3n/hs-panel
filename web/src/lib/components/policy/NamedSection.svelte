<script lang="ts">
	import { t, tf } from '#lib/i18n/index.svelte.ts';
	import type { MessageKey } from '#lib/i18n/messages.ts';
	import { countRefs, parseCidr, renameKey, renameRefs } from '#lib/policy.ts';
	import Modal from '#lib/components/Modal.svelte';
	import AliasChip from './AliasChip.svelte';
	import AliasPicker from './AliasPicker.svelte';
	import RowActions from './RowActions.svelte';
	import type { SectionProps } from './types.ts';

	type Kind = 'groups' | 'tagOwners' | 'hosts';
	let { doc, canEdit, edit, sug, kind }: SectionProps & { kind: Kind } = $props();

	const prefix = $derived(kind === 'groups' ? 'group:' : kind === 'tagOwners' ? 'tag:' : '');
	const k = (s: string) => `pol.${kind}.${s}` as MessageKey;
	const entries = $derived(Object.entries((doc[kind] ?? {}) as Record<string, string[] | string>));

	let open = $state(false);
	let orig = $state('');
	let name = $state('');
	let values = $state<string[]>([]);
	let address = $state('');
	let err = $state('');

	function openRow(key = '', v: string[] | string = []) {
		orig = key;
		name = key.slice(prefix.length);
		values = Array.isArray(v) ? [...v] : [];
		address = typeof v === 'string' ? v : '';
		err = '';
		open = true;
	}
	function apply() {
		const n = name.trim().replace(/^(group|tag):/, '');
		if (!/^[A-Za-z0-9][A-Za-z0-9._-]*$/.test(n)) {
			err = t('pol.badName');
			return;
		}
		const key = prefix + n;
		if (key !== orig && entries.some(([e]) => e === key)) {
			err = t('pol.nameTaken');
			return;
		}
		if (kind === 'hosts' && !parseCidr(address.trim())) {
			err = t('pol.badAddress');
			return;
		}
		const value = kind === 'hosts' ? address.trim() : [...values];
		edit((d) => {
			const rec = (d[kind] ?? {}) as Record<string, unknown>;
			d[kind] = renameKey(rec, orig || key, key, value) as never;
			if (orig && orig !== key) renameRefs(d, orig, key);
		});
		open = false;
	}

	let delKey = $state('');
	let delOpen = $state(false);
	const delRefs = $derived(delKey ? countRefs(doc, delKey) : 0);
	function askDelete(key: string) {
		delKey = key;
		delOpen = true;
	}
	function remove() {
		edit((d) => {
			delete (d[kind] as Record<string, unknown>)[delKey];
		});
		delOpen = false;
	}
	function declare(tag: string) {
		openRow();
		name = tag.slice(prefix.length);
	}
</script>

<section class="mb-8" data-testid={kind}>
	<div class="mb-2 flex items-end gap-3">
		<div class="flex-1">
			<h2 class="font-semibold">{t(k('title'))}</h2>
			<p class="text-sm text-slate-500">{t(k('help'))}</p>
		</div>
		{#if canEdit}<button class="btn" onclick={() => openRow()}>+ {t(k('add'))}</button>{/if}
	</div>
	{#if entries.length === 0}
		<p class="rounded border border-dashed border-slate-300 p-4 text-sm text-slate-500">{t('pol.noneDefined')}</p>
	{:else}
		<ul class="divide-y divide-slate-100 rounded border border-slate-200">
			{#each entries as [key, v] (key)}
				<li class="flex items-center gap-3 px-3 py-2">
					<span class="w-48 shrink-0"><AliasChip value={key} {doc} /></span>
					<div class="flex flex-1 flex-wrap items-center gap-1.5">
						{#if typeof v === 'string'}
							<span class="font-mono text-xs">{v}</span>
						{:else if v.length === 0}
							<span class="text-xs text-slate-400">{t('pol.noneYet')}</span>
						{:else}
							{#each v as m (m)}<AliasChip value={m} {doc} />{/each}
						{/if}
					</div>
					<span class="shrink-0 text-xs text-slate-500">
						{#if kind === 'tagOwners'}{tf('pol.nodesWithTag', { n: sug.tagNodes[key] ?? 0 })} ·{/if}
						{tf('pol.usedIn', { n: countRefs(doc, key) })}
					</span>
					{#if canEdit}<RowActions onedit={() => openRow(key, v)} ondelete={() => askDelete(key)} />{/if}
				</li>
			{/each}
		</ul>
	{/if}
	{#if kind === 'tagOwners' && sug.tags.length > 0}
		<p class="mt-2 flex flex-wrap items-center gap-1.5 text-sm text-amber-800">
			{t('pol.undeclaredTags')}
			{#each sug.tags as tag (tag)}
				{#if canEdit}<button class="btn-sm font-mono" onclick={() => declare(tag)}>{tag} +</button>{:else}<AliasChip
						value={tag}
					/>{/if}
			{/each}
		</p>
	{/if}
</section>

<Modal bind:open title={orig ? t(k('edit')) : t(k('add'))}>
	<div class="space-y-4">
		<label class="block text-sm">
			<span class="font-medium">{t('pol.name')}</span>
			<span class="mt-1 flex items-center gap-1">
				{#if prefix}<span class="font-mono text-sm text-slate-500">{prefix}</span>{/if}
				<input class="input font-mono" bind:value={name} aria-label={t('pol.name')} />
			</span>
			{#if orig && countRefs(doc, orig) > 0}<span class="mt-1 block text-xs text-slate-500">{t('pol.renameNote')}</span>{/if}
		</label>
		{#if kind === 'hosts'}
			<label class="block text-sm">
				<span class="font-medium">{t('pol.address')}</span>
				<input class="input mt-1 font-mono" bind:value={address} placeholder="10.20.0.0/16, 100.64.0.7" />
			</label>
		{:else}
			<AliasPicker
				bind:values
				suggestions={kind === 'groups' ? sug.users : sug.owners}
				{doc}
				label={t(k('values'))}
			/>
		{/if}
		{#if err}<p class="text-sm text-red-700" role="alert">{err}</p>{/if}
	</div>
	{#snippet footer()}
		<button class="btn" onclick={() => (open = false)}>{t('common.cancel')}</button>
		<button class="btn-primary" onclick={apply}>{t('pol.apply')}</button>
	{/snippet}
</Modal>

<Modal bind:open={delOpen} title={t('common.delete')}>
	<p class="text-sm">
		<span class="font-mono">{delKey}</span>
		{delRefs > 0 ? tf('pol.deleteUsed', { n: delRefs }) : t('pol.deleteUnused')}
	</p>
	{#snippet footer()}
		<button class="btn" onclick={() => (delOpen = false)}>{t('common.cancel')}</button>
		<button class="btn-danger" onclick={remove}>{t('common.delete')}</button>
	{/snippet}
</Modal>
