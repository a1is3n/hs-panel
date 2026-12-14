<script lang="ts">
	import { t, tf } from '#lib/i18n/index.svelte.ts';
	import { pager, pageSizes, setPageSize } from '#lib/pager.svelte.ts';

	let {
		total,
		page = $bindable(0),
		hasMore = false,
		onMore,
		loading = false
	}: {
		/** Number of items loaded (and filtered). */
		total: number;
		/** Current page, 0-based. */
		page?: number;
		/** The server has more items than `total`. */
		hasMore?: boolean;
		/** Loads the next batch from the server. */
		onMore?: () => Promise<void>;
		loading?: boolean;
	} = $props();

	const size = $derived(pager.size || Math.max(total, 1));
	const pages = $derived(Math.max(1, Math.ceil(total / size)));
	const from = $derived(total === 0 ? 0 : page * size + 1);
	const to = $derived(Math.min(total, (page + 1) * size));
	const atEnd = $derived(page >= pages - 1);

	// Keep the page valid when the list shrinks (filter, deletion, size change).
	$effect(() => {
		if (page > pages - 1) page = pages - 1;
	});

	async function next() {
		if (!atEnd) {
			page++;
			return;
		}
		if (hasMore && onMore) {
			const before = total;
			await onMore();
			if (total > before) page++;
		}
	}
</script>

{#if total > pageSizes[0] || hasMore || pager.size !== pageSizes[0]}
	<div class="mt-4 flex flex-wrap items-center gap-3 text-sm text-slate-600" data-testid="pager">
		<span class="tabular-nums">
			{tf('pager.range', { from, to, total: hasMore ? `${total}+` : total })}
		</span>
		<div class="ml-auto flex items-center gap-2">
			<label class="flex items-center gap-2">
				{t('pager.perPage')}
				<select
					class="rounded border border-slate-300 px-2 py-1"
					value={pager.size}
					onchange={(e) => {
						setPageSize(Number(e.currentTarget.value));
						page = 0;
					}}
				>
					{#each pageSizes as n (n)}
						<option value={n}>{n || t('pager.all')}</option>
					{/each}
				</select>
			</label>
			<button class="btn" disabled={page === 0} onclick={() => (page = 0)} aria-label={t('pager.first')}
				>«</button
			>
			<button class="btn" disabled={page === 0} onclick={() => page--}>‹ {t('pager.prev')}</button>
			<button class="btn" disabled={loading || (atEnd && !hasMore)} onclick={next}
				>{t('pager.next')} ›</button
			>
		</div>
	</div>
{/if}
