<script lang="ts">
	import { t } from '#lib/i18n/index.svelte.ts';
	import { parseCidr } from '#lib/policy.ts';
	import Modal from '#lib/components/Modal.svelte';
	import AliasChip from './AliasChip.svelte';
	import AliasPicker from './AliasPicker.svelte';
	import RowActions from './RowActions.svelte';
	import type { SectionProps } from './types.ts';

	let { doc, canEdit, edit, sug }: SectionProps = $props();
	const EXIT = '__exit__';
	const rows = $derived([
		...Object.entries(doc.autoApprovers?.routes ?? {}),
		...(doc.autoApprovers?.exitNode?.length ? [[EXIT, doc.autoApprovers.exitNode] as [string, string[]]] : [])
	]);

	let open = $state(false);
	let orig = $state(''); // '' new, EXIT, or the route
	let kind = $state<'route' | 'exit'>('route');
	let route = $state('');
	let approvers = $state<string[]>([]);
	let err = $state('');

	function openRow(key: string, list: string[] = []) {
		orig = key;
		kind = key === EXIT ? 'exit' : 'route';
		route = key === EXIT ? '' : key;
		approvers = [...list];
		err = '';
		open = true;
	}
	function apply() {
		const r = route.trim();
		if (kind === 'route' && !(r.includes('/') && parseCidr(r))) {
			err = t('pol.badCidr');
			return;
		}
		if (!approvers.length) {
			err = t('pol.needApprovers');
			return;
		}
		edit((d) => {
			d.autoApprovers ??= {};
			const a = d.autoApprovers;
			if (orig === EXIT) delete a.exitNode;
			else if (orig) delete a.routes?.[orig];
			if (kind === 'exit') a.exitNode = [...approvers];
			else (a.routes ??= {})[r] = [...approvers];
		});
		open = false;
	}
	function remove(key: string) {
		edit((d) => {
			if (key === EXIT) delete d.autoApprovers!.exitNode;
			else delete d.autoApprovers!.routes![key];
		});
	}
</script>

<section class="mb-8" data-testid="approvers">
	<div class="mb-2 flex items-end gap-3">
		<div class="flex-1">
			<h2 class="font-semibold">{t('pol.approvers')}</h2>
			<p class="text-sm text-slate-500">{t('pol.approversHelp')}</p>
		</div>
		{#if canEdit}<button class="btn" onclick={() => openRow('')}>+ {t('pol.addApprover')}</button>{/if}
	</div>
	{#if rows.length === 0}
		<p class="rounded border border-dashed border-slate-300 p-4 text-sm text-slate-500">{t('pol.noApprovers')}</p>
	{:else}
		<ul class="divide-y divide-slate-100 rounded border border-slate-200">
			{#each rows as [key, list] (key)}
				<li class="flex items-center gap-3 px-3 py-2">
					<div class="flex flex-1 flex-wrap items-center gap-1.5">
						{#if key === EXIT}<span class="text-xs font-semibold">{t('pol.exitNode')}</span>{:else}<span
								class="font-mono text-xs font-semibold">{key}</span
							>{/if}
						<span class="px-1 text-xs text-slate-500">{t('pol.approvedFor')}</span>
						{#each list as s (s)}<AliasChip value={s} {doc} />{/each}
					</div>
					{#if canEdit}<RowActions onedit={() => openRow(key, list)} ondelete={() => remove(key)} />{/if}
				</li>
			{/each}
		</ul>
	{/if}
</section>

<Modal bind:open title={orig ? t('pol.editApprover') : t('pol.addApprover')}>
	<div class="space-y-4">
		<label class="block text-sm">
			<span class="font-medium">{t('pol.approverKind')}</span>
			<select class="input mt-1" bind:value={kind}>
				<option value="route">{t('pol.subnetRoute')}</option>
				<option value="exit">{t('pol.exitNode')}</option>
			</select>
		</label>
		{#if kind === 'route'}
			<label class="block text-sm">
				<span class="font-medium">{t('pol.route')}</span>
				<input class="input mt-1 font-mono" bind:value={route} placeholder="10.20.0.0/16" />
			</label>
		{/if}
		<AliasPicker bind:values={approvers} suggestions={sug.owners} {doc} label={t('pol.approvedBy')} />
		{#if err}<p class="text-sm text-red-700" role="alert">{err}</p>{/if}
	</div>
	{#snippet footer()}
		<button class="btn" onclick={() => (open = false)}>{t('common.cancel')}</button>
		<button class="btn-primary" onclick={apply}>{t('pol.apply')}</button>
	{/snippet}
</Modal>
