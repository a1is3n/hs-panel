<script lang="ts">
	import { ApiError, policy as policyApi, type Node } from '#lib/api.ts';
	import { errorText } from '#lib/errors.ts';
	import { t, tf } from '#lib/i18n/index.svelte.ts';
	import {
		mainIp,
		reachableFrom,
		reachableTo,
		summarize,
		testsBlock,
		withTests,
		type NetNode,
		type PolicyDoc
	} from '#lib/policy.ts';
	import AliasChip from './AliasChip.svelte';

	let { doc, nodes, canVerify }: { doc: PolicyDoc; nodes: Node[]; canVerify: boolean } = $props();

	const net = $derived<NetNode[]>(
		nodes.map((n) => ({ id: n.id, name: n.name, user: n.user?.name ?? '', ips: n.ips, tags: n.tags }))
	);
	let query = $state('');
	const chosen = $derived(net.find((n) => n.name === query.trim()));

	const outbound = $derived(chosen ? reachableFrom(doc, net, chosen) : []);
	const outRows = $derived(summarize(outbound));
	const inRows = $derived(chosen ? summarize(reachableTo(doc, net, chosen)) : []);
	const grants = $derived(Array.isArray(doc.grants) && doc.grants.length > 0);

	// Confirmation by Headscale: the result is sent as a policy `tests` block.
	let verifying = $state(false);
	let verdict = $state<{ ok: boolean; text: string; for: number } | null>(null);
	async function verify() {
		if (!chosen) return;
		const tests = testsBlock(chosen, outbound);
		verifying = true;
		verdict = null;
		try {
			await policyApi.check(withTests(doc, tests));
			verdict = {
				ok: true,
				text: tests.length ? t('pol.test.confirmed') : t('pol.test.nothingToConfirm'),
				for: chosen.id
			};
		} catch (e) {
			const msg = e instanceof ApiError && e.code === 'invalid_policy' ? (e.detail ?? '') : errorText(e);
			verdict = { ok: false, text: `${t('pol.test.disagrees')} ${msg}`, for: chosen.id };
		} finally {
			verifying = false;
		}
	}
	const user = (n?: NetNode) => (n ? (n.tags.length ? n.tags.join(' ') : n.user) : '');
	const ruleNos = (r: number[]) => r.map((i) => `#${i + 1}`).join(' ');
</script>

<div data-testid="access-test">
	<p class="mb-3 text-sm text-slate-500">{t('pol.test.help')}</p>
	{#if grants}<p class="mb-3 text-sm text-amber-800">{t('pol.test.grantsIgnored')}</p>{/if}
	<div class="mb-4 flex flex-wrap items-center gap-2">
		<input
			class="input max-w-sm"
			list="access-test-nodes"
			bind:value={query}
			placeholder={t('pol.test.pick')}
			aria-label={t('pol.test.pick')}
		/>
		<datalist id="access-test-nodes">
			{#each net as n (n.id)}<option value={n.name}>{user(n)} · {mainIp(n)}</option>{/each}
		</datalist>
		{#if chosen}
			<span class="text-sm text-slate-500">{user(chosen)} · <span class="font-mono">{mainIp(chosen)}</span></span>
			{#if canVerify}<button class="btn ml-auto" onclick={verify} disabled={verifying}
				>{verifying ? t('policy.checking') : t('pol.test.verify')}</button
			>{/if}
		{/if}
	</div>
	{#if verdict && chosen && verdict.for === chosen.id}
		<p class={['mb-4 text-sm whitespace-pre-wrap', verdict.ok ? 'text-emerald-700' : 'text-red-700']} role="status" data-testid="verdict">
			{verdict.text}
		</p>
	{/if}

	{#if chosen}
		<div class="grid gap-6 lg:grid-cols-2">
			{#each [['pol.test.out', outRows], ['pol.test.in', inRows]] as const as [title, rows] (title)}
				<div>
					<h3 class="mb-1 font-medium">{tf(title, { name: chosen.name })} <span class="text-slate-400">({rows.length})</span></h3>
					{#if rows.length === 0}
						<p class="text-sm text-slate-500">{t('pol.test.none')}</p>
					{:else}
						<table class="w-full text-left text-sm">
							<thead class="border-b border-slate-200 text-slate-500">
								<tr>
									<th class="th">{t('nodes.name')}</th>
									<th class="th">{t('pol.ports')}</th>
									<th class="th">{t('pol.test.byRule')}</th>
								</tr>
							</thead>
							<tbody>
								{#each rows as r (r.key)}
									<tr class="border-b border-slate-100">
										<td class="td">
											{#if r.node}
												<a class="hover:underline" href="/nodes/{r.node.id}">{r.node.name}</a>
												<span class="text-xs text-slate-500">{user(r.node)}</span>
											{:else}
												{#if r.network === '*'}<span class="text-sm">{t('pol.test.anywhere')}</span>{:else}<AliasChip
													value={r.network === 'internet' ? 'autogroup:internet' : (r.network ?? '')}
													{doc}
												/>{/if}
											{/if}
										</td>
										<td class="td font-mono text-xs">{r.ports.join(', ')}</td>
										<td class="td text-xs text-slate-500">{ruleNos(r.rules)}</td>
									</tr>
								{/each}
							</tbody>
						</table>
					{/if}
				</div>
			{/each}
		</div>
	{/if}
</div>
