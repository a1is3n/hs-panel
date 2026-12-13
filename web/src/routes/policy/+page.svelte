<script lang="ts">
	import { ApiError, policy as policyApi, type Policy, type PolicyVersion } from '#lib/api.ts';
	import { errorText } from '#lib/errors.ts';
	import { parse } from '#lib/hujson.ts';
	import { t, tf } from '#lib/i18n/index.svelte.ts';
	import type { MessageKey } from '#lib/i18n/messages.ts';
	import { isAdmin } from '#lib/session.svelte.ts';
	import Badge from '#lib/components/Badge.svelte';
	import CodeEditor from '#lib/components/CodeEditor.svelte';
	import DiffView from '#lib/components/DiffView.svelte';
	import Modal from '#lib/components/Modal.svelte';
	import Time from '#lib/components/Time.svelte';

	type Tab = 'editor' | 'structure' | 'history';
	let tab = $state<Tab>('editor');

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

	// ---- structure ----
	const parsed = $derived.by(() => {
		try {
			return { ok: true as const, value: parse(text) as Record<string, unknown> };
		} catch (e) {
			return { ok: false as const, message: e instanceof Error ? e.message : String(e) };
		}
	});
	let filter = $state('');
	const str = (v: unknown): string =>
		Array.isArray(v) ? v.map(str).join(', ') : typeof v === 'string' ? v : v == null ? '' : JSON.stringify(v);
	type Section = { title: MessageKey; cols: MessageKey[]; rows: string[][] };
	const sections = $derived.by((): Section[] => {
		if (!parsed.ok || typeof parsed.value !== 'object' || parsed.value === null) return [];
		const p = parsed.value;
		const obj = (v: unknown) => (v && typeof v === 'object' && !Array.isArray(v) ? (v as Record<string, unknown>) : {});
		const arr = (v: unknown) => (Array.isArray(v) ? (v as Record<string, unknown>[]) : []);
		const all: Section[] = [
			{ title: 'policy.groups', cols: ['nodes.name', 'policy.members'], rows: Object.entries(obj(p.groups)).map(([k, v]) => [k, str(v)]) },
			{ title: 'policy.hosts', cols: ['nodes.name', 'policy.address'], rows: Object.entries(obj(p.hosts)).map(([k, v]) => [k, str(v)]) },
			{ title: 'policy.tagOwners', cols: ['nodes.tags', 'policy.owners'], rows: Object.entries(obj(p.tagOwners)).map(([k, v]) => [k, str(v)]) },
			{
				title: 'policy.acls',
				cols: ['policy.action', 'policy.source', 'policy.destination', 'policy.protocol'],
				rows: arr(p.acls).map((r) => [str(r.action), str(r.src), str(r.dst), str(r.proto)])
			},
			{
				title: 'policy.ssh',
				cols: ['policy.action', 'policy.source', 'policy.destination', 'policy.users'],
				rows: arr(p.ssh).map((r) => [str(r.action), str(r.src), str(r.dst), str(r.users)])
			}
		];
		const f = filter.trim().toLowerCase();
		return f ? all.map((s) => ({ ...s, rows: s.rows.filter((r) => r.join(' ').toLowerCase().includes(f)) })) : all;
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
		['editor', 'policy.editor'],
		['structure', 'policy.structure'],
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

	{#if current && tab === 'editor'}
		{#if !current.editable}
			<p class="mb-3 text-sm text-slate-600">{t('policy.readonlyFile')}</p>
		{:else if !isAdmin()}
			<p class="mb-3 text-sm text-slate-600">{t('policy.viewerReadonly')}</p>
		{/if}
		<CodeEditor bind:value={text} readonly={!canEdit} label={t('policy.text')} />
		{#if checkResult && checkFresh}
			<p class={['mt-3 text-sm whitespace-pre-wrap', checkResult.ok ? 'text-emerald-700' : 'text-red-700']} role="status" data-testid="check-result">
				{checkResult.ok ? t('policy.valid') : `${t('policy.invalid')} ${checkResult.message}`}
			</p>
		{/if}
		{#if canEdit}
			<div class="mt-3 flex flex-wrap gap-2">
				<button class="btn" onclick={check} disabled={busy}>{busy ? t('policy.checking') : t('policy.check')}</button>
				<button class="btn-primary" onclick={review} disabled={busy || !dirty || conflict}>{t('policy.review')}</button>
				<button class="btn ml-auto" onclick={() => (text = current?.policy ?? '')} disabled={!dirty}>{t('policy.discard')}</button>
			</div>
		{/if}
	{/if}

	{#if current && tab === 'structure'}
		<p class="mb-3 text-sm text-slate-500">{t('policy.structureNote')}</p>
		{#if !parsed.ok}
			<p class="text-sm text-red-700" role="alert">{tf('policy.parseError', { msg: parsed.message })}</p>
		{:else}
			<input class="input mb-4 max-w-xs" type="search" placeholder={t('policy.filter')} aria-label={t('policy.filter')} bind:value={filter} />
			{#each sections as sec (sec.title)}
				<h2 class="mt-4 mb-1 text-sm font-medium">{t(sec.title)} <span class="text-slate-400">({sec.rows.length})</span></h2>
				{#if sec.rows.length === 0}
					<p class="text-sm text-slate-400">{t('policy.empty')}</p>
				{:else}
					<table class="w-full text-left text-sm">
						<thead class="border-b border-slate-200 text-slate-500">
							<tr>{#each sec.cols as c (c)}<th class="th">{t(c)}</th>{/each}</tr>
						</thead>
						<tbody>
							{#each sec.rows as row, i (i)}
								<tr class="border-b border-slate-100">
									{#each row as cell, j (j)}<td class={['td', j === 0 ? 'font-mono text-xs' : 'text-xs']}>{cell}</td>{/each}
								</tr>
							{/each}
						</tbody>
					</table>
				{/if}
			{/each}
		{/if}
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
