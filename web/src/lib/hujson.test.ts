import assert from 'node:assert/strict';
import { test } from 'node:test';
import { parse, standardize, tokenize } from './hujson.ts';

test('parses comments and trailing commas', () => {
	const src = `// top
{
  "groups": { "group:a": ["x@", "y@",], }, /* block */
  "acls": [ {"action": "accept", "src": ["*"], "dst": ["*:*"]}, ],
}`;
	assert.deepEqual(parse(src), {
		groups: { 'group:a': ['x@', 'y@'] },
		acls: [{ action: 'accept', src: ['*'], dst: ['*:*'] }]
	});
});

test('keeps comment-like text inside strings', () => {
	assert.deepEqual(parse('{"u": "http://x/*y*/", "e": "a\\"//b",}'), {
		u: 'http://x/*y*/',
		e: 'a"//b'
	});
	assert.equal(standardize('{"a": ",]"}'), '{"a": ",]"}');
});

test('invalid input throws', () => {
	assert.throws(() => parse('{"acls": ['));
});

test('tokenizer round-trips and marks keys', () => {
	const src = '{\n  "k": "v", // c\n  "n": 1, "t": true\n}\n';
	const toks = tokenize(src);
	assert.equal(toks.map((t) => t.text).join(''), src);
	assert.deepEqual(
		toks.filter((t) => t.kind === 'key').map((t) => t.text),
		['"k"', '"n"', '"t"']
	);
	assert.ok(toks.some((t) => t.kind === 'comment' && t.text === '// c'));
	// Unterminated input never hangs or throws.
	assert.equal(
		tokenize('"abc')
			.map((t) => t.text)
			.join(''),
		'"abc'
	);
	assert.equal(
		tokenize('/* x')
			.map((t) => t.text)
			.join(''),
		'/* x'
	);
});
