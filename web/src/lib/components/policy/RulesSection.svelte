<script lang="ts">
	import { t } from '#lib/i18n/index.svelte.ts';
	import { clone, type AclRule } from '#lib/policy.ts';
	import Modal from '#lib/components/Modal.svelte';
	import AliasChip from './AliasChip.svelte';
	import AliasPicker from './AliasPicker.svelte';
	import RowActions from './RowActions.svelte';
	import type { SectionProps } from './types.ts';

	let { doc, canEdit, edit, sug }: SectionProps = $props();
	const rules = $derived(doc.acls ?? []);

	let open = $state(false);
	let index = $state(-1); // -1: new rule
	let draft = $state<AclRule>({ action: 'accept', src: [], dst: [] });
	let err = $state('');

	function openRule(i: number) {
		index = i;
		draft = i < 0 ? { action: 'accept', src: [], dst: [] } : clone(rules[i]);
		err = '';
		open = true;
	}
	function apply() {
		if (draft.src.length === 0 || draft.dst.length === 0) {
			err = t('pol.needSrcDst');
			return;
		}
		const r = clone(draft);
		if (!r.proto) delete r.proto;
		edit((d) => {
			d.acls ??= [];
			if (index < 0) d.acls.push(r);
			else d.acls[index] = r;
		});
		open = false;
	}
	function move(i: number, by: number) {
		edit((d) => {
			const a = d.acls!;
			[a[i], a[i + by]] = [a[i + by], a[i]];
		});
	}
	function remove(i: number) {
		edit((d) => d.acls!.splice(i, 1));
	}
</script>

<section class="mb-8" data-testid="rules">
	<div class="mb-2 flex items-end gap-3">
		<div class="flex-1">
			<h2 class="font-semibold">{t('pol.rules')}</h2>
			<p class="text-sm text-slate-500">{t('pol.rulesHelp')}</p>
		</div>
		{#if canEdit}<button class="btn" onclick={() => openRule(-1)}>+ {t('pol.addRule')}</button>{/if}
	</div>
	{#if rules.length === 0}
		<p class="rounded border border-dashed border-slate-300 p-4 text-sm text-slate-500">{t('pol.noRules')}</p>
	{:else}
		<ol class="divide-y divide-slate-100 rounded border border-slate-200">
			{#each rules as r, i (i)}
				<li class="flex items-center gap-3 px-3 py-2">
					<span class="w-6 text-right text-xs text-slate-400 tabular-nums">{i + 1}</span>
					<div class="flex flex-1 flex-wrap items-center gap-1.5">
						<span class="mr-1 text-xs font-semibold text-emerald-700">{t('pol.allow')}</span>
						{#each r.src ?? [] as s (s)}<AliasChip value={s} {doc} />{/each}
						<span class="px-1 text-slate-400">→</span>
						{#each r.dst ?? [] as s (s)}<AliasChip value={s} {doc} dst />{/each}
						{#if r.proto}<span class="text-xs text-slate-500">({r.proto})</span>{/if}
					</div>
					{#if canEdit}
						<RowActions
							first={i === 0}
							last={i === rules.length - 1}
							onup={() => move(i, -1)}
							ondown={() => move(i, 1)}
							onedit={() => openRule(i)}
							ondelete={() => remove(i)}
						/>
					{/if}
				</li>
			{/each}
		</ol>
	{/if}
</section>

<Modal bind:open title={index < 0 ? t('pol.addRule') : `${t('pol.editRule')} #${index + 1}`} wide>
	<div class="space-y-4">
		<AliasPicker bind:values={draft.src} suggestions={sug.src} {doc} label={t('pol.from')} testid="rule-src" />
		<AliasPicker bind:values={draft.dst} suggestions={sug.dst} {doc} label={t('pol.to')} withPorts testid="rule-dst" />
		<label class="block text-sm">
			<span class="font-medium">{t('pol.proto')}</span>
			<select class="input mt-1 max-w-xs" bind:value={draft.proto}>
				<option value={undefined}>{t('pol.protoAny')}</option>
				{#each ['tcp', 'udp', 'icmp'] as p (p)}<option value={p}>{p.toUpperCase()}</option>{/each}
			</select>
		</label>
		{#if err}<p class="text-sm text-red-700" role="alert">{err}</p>{/if}
	</div>
	{#snippet footer()}
		<button class="btn" onclick={() => (open = false)}>{t('common.cancel')}</button>
		<button class="btn-primary" onclick={apply}>{t('pol.apply')}</button>
	{/snippet}
</Modal>
