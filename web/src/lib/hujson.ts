// Minimal HuJSON (JSON with comments and trailing commas) support:
// a tokenizer for syntax highlighting and a parser for the structure view.

export type TokenKind =
	'string' | 'key' | 'number' | 'literal' | 'comment' | 'punct' | 'space' | 'other';
export interface Token {
	kind: TokenKind;
	text: string;
}

/** Splits text into tokens; never fails, unknown input becomes 'other'. */
export function tokenize(src: string): Token[] {
	const out: Token[] = [];
	let i = 0;
	const push = (kind: TokenKind, end: number) => {
		out.push({ kind, text: src.slice(i, end) });
		i = end;
	};
	while (i < src.length) {
		const c = src[i];
		if (c === '/' && src[i + 1] === '/') {
			const nl = src.indexOf('\n', i);
			push('comment', nl === -1 ? src.length : nl);
		} else if (c === '/' && src[i + 1] === '*') {
			const end = src.indexOf('*/', i + 2);
			push('comment', end === -1 ? src.length : end + 2);
		} else if (c === '"') {
			let j = i + 1;
			while (j < src.length && src[j] !== '"' && src[j] !== '\n') j += src[j] === '\\' ? 2 : 1;
			const end = Math.min(j + 1, src.length);
			// A string followed by ':' is an object key.
			let k = end;
			while (k < src.length && (src[k] === ' ' || src[k] === '\t')) k++;
			push(src[k] === ':' ? 'key' : 'string', end);
		} else if (/\s/.test(c)) {
			let j = i;
			while (j < src.length && /\s/.test(src[j])) j++;
			push('space', j);
		} else if ('{}[],:'.includes(c)) {
			push('punct', i + 1);
		} else if (/[-0-9]/.test(c)) {
			const m = /^-?[0-9][0-9.eE+-]*/.exec(src.slice(i));
			push('number', i + (m ? m[0].length : 1));
		} else if (/[a-z]/.test(c)) {
			const m = /^[a-z]+/.exec(src.slice(i))!;
			push(['true', 'false', 'null'].includes(m[0]) ? 'literal' : 'other', i + m[0].length);
		} else {
			push('other', i + 1);
		}
	}
	return out;
}

/** Converts HuJSON to plain JSON: drops comments and trailing commas. */
export function standardize(src: string): string {
	const toks = tokenize(src).filter((t) => t.kind !== 'comment');
	const out: string[] = [];
	for (let i = 0; i < toks.length; i++) {
		const t = toks[i];
		if (t.kind === 'punct' && t.text === ',') {
			let j = i + 1;
			while (j < toks.length && toks[j].kind === 'space') j++;
			if (j < toks.length && (toks[j].text === '}' || toks[j].text === ']')) continue;
		}
		out.push(t.text);
	}
	return out.join('');
}

/** Parses HuJSON; throws SyntaxError on invalid input. */
export function parse(src: string): unknown {
	return JSON.parse(standardize(src));
}
