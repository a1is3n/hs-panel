// Line diff by longest common subsequence. Policies are small (hundreds of
// lines); beyond maxCells the diff falls back to "everything changed".

export interface DiffLine {
	kind: 'same' | 'add' | 'del';
	text: string;
	/** Line numbers in the old / new text (1-based), when present there. */
	a?: number;
	b?: number;
}

const maxCells = 4_000_000;

export function diffLines(oldText: string, newText: string): DiffLine[] {
	const a = oldText.split('\n');
	const b = newText.split('\n');
	// Trim the common head and tail first; edits are usually local.
	let head = 0;
	while (head < a.length && head < b.length && a[head] === b[head]) head++;
	let tail = 0;
	while (
		tail < a.length - head &&
		tail < b.length - head &&
		a[a.length - 1 - tail] === b[b.length - 1 - tail]
	)
		tail++;
	const am = a.slice(head, a.length - tail);
	const bm = b.slice(head, b.length - tail);

	const out: DiffLine[] = [];
	for (let i = 0; i < head; i++) out.push({ kind: 'same', text: a[i], a: i + 1, b: i + 1 });

	if (am.length * bm.length > maxCells) {
		am.forEach((t, i) => out.push({ kind: 'del', text: t, a: head + i + 1 }));
		bm.forEach((t, i) => out.push({ kind: 'add', text: t, b: head + i + 1 }));
	} else {
		// lcs[i][j] = LCS length of am[i:] and bm[j:]
		const n = am.length;
		const m = bm.length;
		const lcs: Uint32Array[] = Array.from({ length: n + 1 }, () => new Uint32Array(m + 1));
		for (let i = n - 1; i >= 0; i--)
			for (let j = m - 1; j >= 0; j--)
				lcs[i][j] =
					am[i] === bm[j] ? lcs[i + 1][j + 1] + 1 : Math.max(lcs[i + 1][j], lcs[i][j + 1]);
		let i = 0;
		let j = 0;
		while (i < n || j < m) {
			if (i < n && j < m && am[i] === bm[j]) {
				out.push({ kind: 'same', text: am[i], a: head + i + 1, b: head + j + 1 });
				i++;
				j++;
			} else if (i < n && (j === m || lcs[i + 1][j] >= lcs[i][j + 1])) {
				// Removed lines come before added ones, as in a unified diff.
				out.push({ kind: 'del', text: am[i], a: head + i + 1 });
				i++;
			} else {
				out.push({ kind: 'add', text: bm[j], b: head + j + 1 });
				j++;
			}
		}
	}
	for (let k = tail; k > 0; k--) {
		const ai = a.length - k;
		const bi = b.length - k;
		out.push({ kind: 'same', text: a[ai], a: ai + 1, b: bi + 1 });
	}
	return out;
}

/** Keeps changed lines plus `context` unchanged lines around them. */
export function hunks(
	lines: DiffLine[],
	context = 3
): (DiffLine | { kind: 'gap'; count: number })[] {
	const keep = new Array(lines.length).fill(false);
	lines.forEach((l, i) => {
		if (l.kind !== 'same')
			for (let k = Math.max(0, i - context); k <= Math.min(lines.length - 1, i + context); k++)
				keep[k] = true;
	});
	const out: (DiffLine | { kind: 'gap'; count: number })[] = [];
	let gap = 0;
	lines.forEach((l, i) => {
		if (keep[i]) {
			if (gap) out.push({ kind: 'gap', count: gap });
			gap = 0;
			out.push(l);
		} else gap++;
	});
	if (gap) out.push({ kind: 'gap', count: gap });
	return out;
}
