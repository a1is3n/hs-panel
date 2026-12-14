<script lang="ts">
	import { aliasKind, splitDst, type PolicyDoc } from '#lib/policy.ts';

	let { value, doc, dst = false }: { value: string; doc?: PolicyDoc; dst?: boolean } = $props();

	const parts = $derived(dst ? splitDst(value) : { alias: value, ports: '' });
	const tone = $derived.by(() => {
		switch (aliasKind(parts.alias, doc)) {
			case 'group':
				return 'bg-violet-50 text-violet-700 ring-violet-200';
			case 'tag':
				return 'bg-emerald-50 text-emerald-700 ring-emerald-200';
			case 'user':
				return 'bg-sky-50 text-sky-700 ring-sky-200';
			case 'host':
			case 'ip':
				return 'bg-amber-50 text-amber-800 ring-amber-200';
			default:
				return 'bg-slate-50 text-slate-700 ring-slate-200';
		}
	});
</script>

<span class={['inline-flex items-center rounded px-1.5 py-0.5 font-mono text-xs whitespace-nowrap ring-1 ring-inset', tone]}
	>{parts.alias}{#if dst}<span class="opacity-60">:{parts.ports}</span>{/if}</span
>
