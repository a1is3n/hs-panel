<script lang="ts">
	import type { Snippet } from 'svelte';

	type Tone = 'green' | 'grey' | 'red' | 'amber' | 'blue';
	let { tone = 'grey', children }: { tone?: Tone; children: Snippet } = $props();
	const tones: Record<Tone, string> = {
		green: 'bg-emerald-50 text-emerald-700 ring-emerald-200',
		grey: 'bg-slate-50 text-slate-600 ring-slate-200',
		red: 'bg-red-50 text-red-700 ring-red-200',
		amber: 'bg-amber-50 text-amber-800 ring-amber-200',
		blue: 'bg-sky-50 text-sky-700 ring-sky-200'
	};
</script>

<span class={['inline-flex items-center rounded px-1.5 py-0.5 text-xs whitespace-nowrap ring-1 ring-inset', tones[tone]]}
	>{@render children()}</span
>
