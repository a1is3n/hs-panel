<script lang="ts">
	import { tokenize, type TokenKind } from '#lib/hujson.ts';

	let {
		value = $bindable(''),
		readonly = false,
		label
	}: { value?: string; readonly?: boolean; label: string } = $props();

	const colors: Record<TokenKind, string> = {
		key: 'text-sky-800',
		string: 'text-emerald-700',
		number: 'text-amber-700',
		literal: 'text-violet-700',
		comment: 'text-slate-400 italic',
		punct: 'text-slate-500',
		space: '',
		other: 'text-red-600'
	};
	// A trailing newline needs a visible line in <pre> to keep both layers aligned.
	const tokens = $derived(tokenize(value + (value.endsWith('\n') ? ' ' : '')));
	const lineCount = $derived(value.split('\n').length);

	let pre: HTMLPreElement | undefined = $state();
	let gutter: HTMLDivElement | undefined = $state();
	function sync(e: Event) {
		const ta = e.currentTarget as HTMLTextAreaElement;
		if (pre) {
			pre.scrollTop = ta.scrollTop;
			pre.scrollLeft = ta.scrollLeft;
		}
		if (gutter) gutter.scrollTop = ta.scrollTop;
	}
	function keydown(e: KeyboardEvent) {
		// Tab inserts two spaces instead of leaving the editor.
		if (e.key !== 'Tab' || readonly || e.shiftKey) return;
		e.preventDefault();
		const ta = e.currentTarget as HTMLTextAreaElement;
		const { selectionStart: s, selectionEnd: end } = ta;
		value = value.slice(0, s) + '  ' + value.slice(end);
		requestAnimationFrame(() => ta.setSelectionRange(s + 2, s + 2));
	}
</script>

<div class="flex h-[60vh] min-h-80 overflow-hidden rounded border border-slate-300 font-mono text-[13px] leading-5">
	<div bind:this={gutter} class="overflow-hidden border-r border-slate-200 bg-slate-50 px-2 py-2 text-right text-slate-400 select-none" aria-hidden="true">
		{#each { length: lineCount } as _, i (i)}<div>{i + 1}</div>{/each}
	</div>
	<div class="relative flex-1">
		<pre bind:this={pre} class="pointer-events-none absolute inset-0 m-0 overflow-hidden p-2 whitespace-pre" aria-hidden="true">{#each tokens as tok, i (i)}<span class={colors[tok.kind]}>{tok.text}</span>{/each}</pre>
		<textarea
			aria-label={label}
			class="absolute inset-0 h-full w-full resize-none overflow-auto bg-transparent p-2 whitespace-pre text-transparent caret-slate-900 outline-none selection:bg-sky-200"
			spellcheck="false"
			autocomplete="off"
			wrap="off"
			{readonly}
			bind:value
			onscroll={sync}
			onkeydown={keydown}
		></textarea>
	</div>
</div>
