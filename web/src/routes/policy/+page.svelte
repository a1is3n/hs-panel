<script lang="ts">
	import {
		ApiError,
		nodes as nodesApi,
		policy as policyApi,
		users as usersApi,
		type Node,
		type Policy,
		type PolicyVersion,
		type User
	} from '#lib/api.ts';
	import { errorText } from '#lib/errors.ts';
	import { clone, readPolicy, writePolicy, type PolicyDoc } from '#lib/policy.ts';
	import { t, tf } from '#lib/i18n/index.svelte.ts';
	import type { MessageKey } from '#lib/i18n/messages.ts';
	import { isAdmin } from '#lib/session.svelte.ts';
	import Badge from '#lib/components/Badge.svelte';
	import CodeEditor from '#lib/components/CodeEditor.svelte';
	import DiffView from '#lib/components/DiffView.svelte';
	import Modal from '#lib/components/Modal.svelte';
	import Time from '#lib/components/Time.svelte';
	import AccessTest from '#lib/components/policy/AccessTest.svelte';
	import ApproversSection from '#lib/components/policy/ApproversSection.svelte';
	import NamedSection from '#lib/components/policy/NamedSection.svelte';
	import RulesSection from '#lib/components/policy/RulesSection.svelte';
	import SshSection from '#lib/components/policy/SshSection.svelte';
	import type { Suggestions } from '#lib/components/policy/types.ts';

	type Tab = 'rules' | 'names' | 'test' | 'editor' | 'history';
	let tab = $state<Tab>('rules');

	let current = $state<Policy | null>(null); // what Headscale has
	let text = $state(''); // editor content
	let error = $state('');
	let notice = $state('');
	let conflict = $state(false);
	let busy = $state(false);

	const canEdit = $derived(isAdmin() && !!current?.editable);
	const dirty = $derived(!!current && text !== current.policy);

	async function load() {
		error = '';
		conflict = false;
		try {
			current = await policyApi.get();
			text = current.policy;
			checkResult = null;
		} catch (e) {
			error = errorText(e);
		}
	}
	$effect(() => {
		load();
	});

	// Leaving with unsaved edits asks first.
	$effect(() => {
		const warn = (e: BeforeUnloadEvent) => {
			if (dirty) e.preventDefault();
		};
		addEventListener('beforeunload', warn);
		return () => removeEventListener('beforeunload', warn);
	});

	// ---- check ----
	let checkResult = $state<{ ok: boolean; message: string; text: string } | null>(null);
	async function check() {
		busy = true;
		notice = '';
		const checked = text;
		try {
			await policyApi.check(checked);
			checkResult = { ok: true, message: '', text: checked };
		} catch (e) {
			if (e instanceof ApiError && e.code === 'invalid_policy') {
				checkResult = { ok: false, message: e.detail ?? '', text: checked };
			} else error = errorText(e);
		} finally {
			busy = false;
		}
	}
	const checkFresh = $derived(checkResult?.text === text);

	// ---- save ----
	let reviewOpen = $state(false);
	let note = $state('');
	let saveError = $state('');
	function review() {
		saveError = '';
		reviewOpen = true;
	}
	async function save() {
		if (!current) return;
		busy = true;
		saveError = '';
		try {
			const r = await policyApi.save(text, current.sha256, note);
			reviewOpen = false;
			note = '';
			notice = r.unchanged ? t('policy.unchangedSaved') : t('policy.saved');
			if (r.policy) {
				current = r.policy;
				text = r.policy.policy;
			}
			versions = null;
		} catch (e) {
			handleWriteError(e, (msg) => (saveError = msg));
		} finally {
			busy = false;
		}
	}
	function handleWriteError(e: unknown, show: (m: string) => void) {
		if (e instanceof ApiError && e.code === 'policy_changed') {
			conflict = true;
			reviewOpen = false;
			restoreOpen = false;
		} else if (e instanceof ApiError && e.code === 'invalid_policy') {
			show(`${t('policy.invalid')} ${e.detail ?? ''}`);
		} else show(errorText(e));
	}

	// ---- visual editor ----
	// The draft text stays the single source of truth: the visual sections
	// parse it, change a copy and write the whole policy back.
	const parsed = $derived(readPolicy(text));
	const doc = $derived<PolicyDoc>(parsed.ok ? parsed.doc : {});
	function edit(change: (d: PolicyDoc) => void) {
		if (!parsed.ok) return;
		const d = clone(parsed.doc);
		change(d);
		text = writePolicy(d);
		notice = '';
	}

	let nodeList = $state<Node[]>([]);
	let userList = $state<User[]>([]);
	$effect(() => {
		nodesApi.list().then((n) => (nodeList = n), () => {});
		usersApi.list().then((u) => (userList = u), () => {});
	});
	const sug = $derived.by((): Suggestions => {
		const users = userList.map((u) => `${u.name}@`).sort();
		const groups = Object.keys(doc.groups ?? {});
		const declared = Object.keys(doc.tagOwners ?? {});
		const tagNodes: Record<string, number> = {};
		for (const n of nodeList) for (const tg of n.tags) tagNodes[tg] = (tagNodes[tg] ?? 0) + 1;
		const tags = [...new Set([...declared, ...Object.keys(tagNodes)])].sort();
		const hosts = Object.keys(doc.hosts ?? {});
		const src = ['*', ...groups, ...tags, ...users, ...hosts, 'autogroup:member', 'autogroup:tagged'];
		return {
			src,
			dst: [...src, 'autogroup:self', 'autogroup:internet'],
			owners: [...groups, ...declared, ...users],
			users,
			tags: Object.keys(tagNodes).filter((tg) => !declared.includes(tg)).sort(),
			tagNodes
		};
	});

	// ---- history ----
	let versions = $state<PolicyVersion[] | null>(null);
	let selected = $state<PolicyVersion | null>(null);
	async function loadVersions() {
		try {
			versions = await policyApi.versions();
		} catch (e) {
			error = errorText(e);
		}
	}
	$effect(() => {
		if (tab === 'history' && versions === null) loadVersions();
	});
	async function select(v: PolicyVersion) {
		try {
			selected = await policyApi.version(v.id);
		} catch (e) {
			error = errorText(e);
		}
	}
	let restoreOpen = $state(false);
	let restoreError = $state('');
	async function restore() {
		if (!selected || !current) return;
		busy = true;
		restoreError = '';
		try {
			const r = await policyApi.restore(selected.id, current.sha256);
			restoreOpen = false;
			notice = r.unchanged ? t('policy.unchangedSaved') : t('policy.restored');
			if (r.policy) {
				current = r.policy;
				text = r.policy.policy;
			}
			await loadVersions();
		} catch (e) {
			handleWriteError(e, (m) => (restoreError = m));
		} finally {
			busy = false;
		}
	}

	const tabs: [Tab, MessageKey][] = [
		['rules', 'pol.tab.rules'],
		['names', 'pol.tab.names'],
		['test', 'pol.tab.test'],
		['editor', 'pol.tab.text'],
		['history', 'policy.history']
	];
	const kb = (n: number) => (n < 1024 ? `${n} B` : `${(n / 1024).toFixed(1)} KB`);
</script>

<section class="card">
	<div class="mb-4 flex flex-wrap items-center gap-3">
		<h1 class="text-lg font-semibold">{t('policy.title')}</h1>
		{#if current?.updated_at}
			<span class="text-sm text-slate-500">{t('policy.updated')}: <Time value={current.updated_at} /></span>
		{/if}
		{#if dirty}<Badge tone="amber">{t('policy.unsaved')}</Badge>{/if}
	</div>

	<div class="mb-4 flex gap-1 border-b border-slate-200" role="tablist">
		{#each tabs as [id, label] (id)}
			<button
				role="tab"
				aria-selected={tab === id}
				class={['-mb-px border-b-2 px-3 py-1.5 text-sm', tab === id ? 'border-slate-800 font-medium' : 'border-transparent text-slate-500 hover:text-slate-800']}
				onclick={() => (tab = id)}>{t(label)}</button
			>
		{/each}
	</div>

	{#if error}<p class="mb-3 text-sm text-red-600" role="alert">{error}</p>{/if}
	{#if conflict}
		<div class="mb-3 flex items-center gap-3 rounded border border-amber-300 bg-amber-50 p-3 text-sm text-amber-900" role="alert">
			<span class="flex-1">{t('policy.changedElsewhere')}</span>
			<button class="btn" onclick={load}>{t('policy.reload')}</button>
		</div>
	{/if}
	{#if notice}<p class="mb-3 text-sm text-emerald-700" role="status">{notice}</p>{/if}

	{#if current && tab !== 'history'}
		{#if !current.editable}
			<p class="mb-3 text-sm text-slate-600">{t('policy.readonlyFile')}</p>
		{:else if !isAdmin()}
			<p class="mb-3 text-sm text-slate-600">{t('policy.viewerReadonly')}</p>
		{/if}
		{#if canEdit}
			<div
				class={[
					'sticky top-0 z-10 mb-4 flex flex-wrap items-center gap-2 rounded border px-3 py-2 text-sm',
					dirty ? 'border-amber-300 bg-amber-50' : 'border-slate-200 bg-white'
				]}
				data-testid="save-bar"
			>
				<span class={dirty ? 'text-amber-900' : 'text-slate-500'}>{dirty ? t('pol.dirty') : t('pol.clean')}</span>
				<span class="ml-auto flex flex-wrap gap-2">
					<button class="btn" onclick={check} disabled={busy}>{busy ? t('policy.checking') : t('policy.check')}</button>
					<button class="btn" onclick={() => (text = current?.policy ?? '')} disabled={!dirty}>{t('policy.discard')}</button>
					<button class="btn-primary" onclick={review} disabled={busy || !dirty || conflict}>{t('policy.review')}</button>
				</span>
			</div>
		{/if}
		{#if checkResult && checkFresh}
			<p class={['mb-3 text-sm whitespace-pre-wrap', checkResult.ok ? 'text-emerald-700' : 'text-red-700']} role="status" data-testid="check-result">
				{checkResult.ok ? t('policy.valid') : `${t('policy.invalid')} ${checkResult.message}`}
			</p>
		{/if}
		{#if tab !== 'editor' && !parsed.ok}
			<p class="mb-3 text-sm text-red-700" role="alert">
				{tf('pol.parseError', { msg: parsed.message })}
				<button class="underline" onclick={() => (tab = 'editor')}>{t('pol.tab.text')}</button>
			</p>
		{:else if (tab === 'rules' || tab === 'names') && parsed.ok && parsed.hasComments && canEdit}
			<p class="mb-3 text-sm text-amber-800">{t('pol.commentsNote')}</p>
		{/if}
	{/if}

	{#if current && parsed.ok && tab === 'rules'}
		<RulesSection {doc} {canEdit} {edit} {sug} />
		<SshSection {doc} {canEdit} {edit} {sug} />
		<ApproversSection {doc} {canEdit} {edit} {sug} />
	{/if}

	{#if current && parsed.ok && tab === 'names'}
		<NamedSection kind="groups" {doc} {canEdit} {edit} {sug} />
		<NamedSection kind="tagOwners" {doc} {canEdit} {edit} {sug} />
		<NamedSection kind="hosts" {doc} {canEdit} {edit} {sug} />
	{/if}

	{#if current && parsed.ok && tab === 'test'}
		<AccessTest {doc} nodes={nodeList} canVerify={isAdmin()} />
	{/if}

	{#if current && tab === 'editor'}
		<CodeEditor bind:value={text} readonly={!canEdit} label={t('policy.text')} />
	{/if}

	{#if current && tab === 'history'}
		<p class="mb-3 text-sm text-slate-500">{t('policy.historyNote')}</p>
		{#if versions && versions.length === 0}
			<p class="text-sm text-slate-500">{t('policy.noHistory')}</p>
		{:else if versions}
			<table class="w-full text-left text-sm">
				<thead class="border-b border-slate-200 text-slate-500">
					<tr>
						<th class="th">#</th>
						<th class="th">{t('policy.when')}</th>
						<th class="th">{t('policy.by')}</th>
						<th class="th">{t('policy.kind')}</th>
						<th class="th">{t('policy.note')}</th>
						<th class="th">{t('policy.size')}</th>
					</tr>
				</thead>
				<tbody>
					{#each versions as v (v.id)}
						<tr
							class={['cursor-pointer border-b border-slate-100 hover:bg-slate-50', selected?.id === v.id && 'bg-sky-50']}
							onclick={() => select(v)}
							data-testid="version-{v.id}"
						>
							<td class="td tabular-nums"><button class="hover:underline">{v.id}</button></td>
							<td class="td"><Time value={v.at} /></td>
							<td class="td">{v.actor || '—'}</td>
							<td class="td">
								<span class="flex gap-1">
									<Badge tone={v.source === 'external' ? 'amber' : 'grey'}>{t(`policy.src.${v.source}` as MessageKey)}</Badge>
									{#if v.sha256 === current.sha256}<Badge tone="green">{t('policy.current')}</Badge>{/if}
								</span>
							</td>
							<td class="td text-xs">{v.note}</td>
							<td class="td text-xs tabular-nums">{kb(v.size)}</td>
						</tr>
					{/each}
				</tbody>
			</table>
			{#if selected?.policy !== undefined}
				<div class="mt-4">
					<div class="mb-2 flex items-center gap-2">
						<h2 class="text-sm font-medium">#{selected.id} — {t('policy.compare')}</h2>
						{#if canEdit && selected.sha256 !== current.sha256}
							<button
								class="btn ml-auto"
								onclick={() => {
									restoreError = '';
									restoreOpen = true;
								}}>{t('policy.restore')}</button
							>
						{/if}
					</div>
					<DiffView before={current.policy} after={selected.policy} />
				</div>
			{/if}
		{/if}
	{/if}
</section>

<Modal bind:open={reviewOpen} title={t('policy.review')} wide>
	{#if current}<DiffView before={current.policy} after={text} />{/if}
	<label class="mt-4 block text-sm">
		{t('policy.note')}
		<input class="input mt-1" bind:value={note} maxlength="200" placeholder={t('policy.notePlaceholder')} />
	</label>
	{#if saveError}<p class="mt-3 text-sm whitespace-pre-wrap text-red-700" role="alert">{saveError}</p>{/if}
	{#snippet footer()}
		<button class="btn" onclick={() => (reviewOpen = false)}>{t('common.cancel')}</button>
		<button class="btn-primary" onclick={save} disabled={busy}>{t('policy.save')}</button>
	{/snippet}
</Modal>

<Modal bind:open={restoreOpen} title={t('policy.restore')} wide>
	<p class="mb-3 text-sm">{t('policy.restoreConfirm')}</p>
	{#if current && selected?.policy !== undefined}<DiffView before={current.policy} after={selected.policy} />{/if}
	{#if restoreError}<p class="mt-3 text-sm whitespace-pre-wrap text-red-700" role="alert">{restoreError}</p>{/if}
	{#snippet footer()}
		<button class="btn" onclick={() => (restoreOpen = false)}>{t('common.cancel')}</button>
		<button class="btn-primary" onclick={restore} disabled={busy}>{t('policy.restore')}</button>
	{/snippet}
</Modal>
