<script lang="ts">
	import type { Snippet } from 'svelte';

	let {
		open = $bindable(false),
		title,
		children,
		footer,
		wide = false
	}: { open?: boolean; title: string; children: Snippet; footer?: Snippet; wide?: boolean } = $props();

	let dialog: HTMLDialogElement | undefined = $state();

	$effect(() => {
		if (!dialog) return;
		if (open && !dialog.open) dialog.showModal();
		if (!open && dialog.open) dialog.close();
	});
</script>

<dialog
	bind:this={dialog}
	onclose={() => (open = false)}
	aria-label={title}
	class={[
		'm-auto w-full rounded-lg border border-slate-200 p-0 shadow-xl backdrop:bg-slate-900/40',
		wide ? 'max-w-4xl' : 'max-w-lg'
	]}
>
	{#if open}
		<div class="p-6">
			<h2 class="mb-4 text-base font-semibold">{title}</h2>
			{@render children()}
		</div>
		{#if footer}
			<div class="flex justify-end gap-2 border-t border-slate-100 bg-slate-50 px-6 py-3">
				{@render footer()}
			</div>
		{/if}
	{/if}
</dialog>
