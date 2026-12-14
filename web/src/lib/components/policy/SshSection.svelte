<script lang="ts">
	import { t } from '#lib/i18n/index.svelte.ts';
	import { clone, type SshRule } from '#lib/policy.ts';
	import Modal from '#lib/components/Modal.svelte';
	import AliasChip from './AliasChip.svelte';
	import AliasPicker from './AliasPicker.svelte';
	import RowActions from './RowActions.svelte';
	import type { SectionProps } from './types.ts';

	let { doc, canEdit, edit, sug }: SectionProps = $props();
	const rules = $derived(doc.ssh ?? []);
	const empty = (): SshRule => ({ action: 'accept', src: [], dst: [], users: ['autogroup:nonroot'] });

	let open = $state(false);
	let index = $state(-1);
	let draft = $state<SshRule>(empty());
	let err = $state('');

	function openRule(i: number) {
		index = i;
		draft = i < 0 ? empty() : clone(rules[i]);
		err = '';
		open = true;
	}
	function apply() {
		if (!draft.src.length || !draft.dst.length || !draft.users.length) {
			err = t('pol.needSshFields');
			return;
		}
		const r = clone(draft);
		if (r.action !== 'check' || !r.checkPeriod) delete r.checkPeriod;
		edit((d) => {
			d.ssh ??= [];
			if (index < 0) d.ssh.push(r);
			else d.ssh[index] = r;
		});
		open = false;
	}
	function move(i: number, by: number) {
		edit((d) => {
			const a = d.ssh!;
			[a[i], a[i + by]] = [a[i + by], a[i]];
		});
	}
</script>

<section class="mb-8" data-testid="ssh">
	<div class="mb-2 flex items-end gap-3">
		<div class="flex-1">
			<h2 class="font-semibold">{t('pol.ssh')}</h2>
			<p class="text-sm text-slate-500">{t('pol.sshHelp')}</p>
		</div>
		{#if canEdit}<button class="btn" onclick={() => openRule(-1)}>+ {t('pol.addSsh')}</button>{/if}
	</div>
	{#if rules.length === 0}
		<p class="rounded border border-dashed border-slate-300 p-4 text-sm text-slate-500">{t('pol.noSsh')}</p>
	{:else}
		<ol class="divide-y divide-slate-100 rounded border border-slate-200">
			{#each rules as r, i (i)}
				<li class="flex items-center gap-3 px-3 py-2">
					<span class="w-6 text-right text-xs text-slate-400 tabular-nums">{i + 1}</span>
					<div class="flex flex-1 flex-wrap items-center gap-1.5">
						<span class={['mr-1 text-xs font-semibold', r.action === 'check' ? 'text-amber-700' : 'text-emerald-700']}
							>{r.action === 'check' ? t('pol.sshCheck') : t('pol.allow')}</span
						>
						{#each r.src ?? [] as s (s)}<AliasChip value={s} {doc} />{/each}
						<span class="px-1 text-slate-400">→</span>
						{#each r.dst ?? [] as s (s)}<AliasChip value={s} {doc} />{/each}
						<span class="px-1 text-xs text-slate-500">{t('pol.as')}</span>
						{#each r.users ?? [] as u (u)}<span class="rounded bg-slate-100 px-1.5 py-0.5 font-mono text-xs">{u}</span>{/each}
						{#if r.checkPeriod}<span class="text-xs text-slate-500">({r.checkPeriod})</span>{/if}
					</div>
					{#if canEdit}
						<RowActions
							first={i === 0}
							last={i === rules.length - 1}
							onup={() => move(i, -1)}
							ondown={() => move(i, 1)}
							onedit={() => openRule(i)}
							ondelete={() => edit((d) => d.ssh!.splice(i, 1))}
						/>
					{/if}
				</li>
			{/each}
		</ol>
	{/if}
</section>

<Modal bind:open title={index < 0 ? t('pol.addSsh') : `${t('pol.editSsh')} #${index + 1}`} wide>
	<div class="space-y-4">
		<label class="block text-sm">
			<span class="font-medium">{t('pol.sshAction')}</span>
			<select class="input mt-1 max-w-xs" bind:value={draft.action}>
				<option value="accept">{t('pol.allow')}</option>
				<option value="check">{t('pol.sshCheck')}</option>
			</select>
		</label>
		{#if draft.action === 'check'}
			<label class="block text-sm">
				<span class="font-medium">{t('pol.checkPeriod')}</span>
				<input class="input mt-1 max-w-xs font-mono" bind:value={draft.checkPeriod} placeholder="12h" />
			</label>
		{/if}
		<AliasPicker bind:values={draft.src} suggestions={sug.src} {doc} label={t('pol.from')} />
		<AliasPicker
			bind:values={draft.dst}
			suggestions={[...sug.dst.filter((s) => s !== '*' && s !== 'autogroup:internet')]}
			{doc}
			label={t('pol.sshTo')}
		/>
		<AliasPicker
			bind:values={draft.users}
			suggestions={['autogroup:nonroot', 'root']}
			label={t('pol.sshUsers')}
			free
		/>
		{#if err}<p class="text-sm text-red-700" role="alert">{err}</p>{/if}
	</div>
	{#snippet footer()}
		<button class="btn" onclick={() => (open = false)}>{t('common.cancel')}</button>
		<button class="btn-primary" onclick={apply}>{t('pol.apply')}</button>
	{/snippet}
</Modal>
