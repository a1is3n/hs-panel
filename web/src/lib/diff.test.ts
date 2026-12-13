import assert from 'node:assert/strict';
import { test } from 'node:test';
import { diffLines, hunks } from './diff.ts';

const render = (a: string, b: string) =>
	diffLines(a, b)
		.map((l) => ({ same: ' ', add: '+', del: '-' })[l.kind] + l.text)
		.join('\n');

test('identical texts', () => {
	assert.ok(diffLines('a\nb', 'a\nb').every((l) => l.kind === 'same'));
});

test('insert, delete, change', () => {
	assert.equal(render('a\nb\nc', 'a\nx\nc\nd'), ' a\n-b\n+x\n c\n+d');
	assert.equal(render('a\nb\nc', 'c'), '-a\n-b\n c');
	assert.equal(render('', 'a'), '-\n+a');
});

test('line numbers refer to each side', () => {
	const d = diffLines('a\nb\nc', 'a\nc');
	assert.deepEqual(
		d.map((l) => [l.kind, l.a, l.b]),
		[
			['same', 1, 1],
			['del', 2, undefined],
			['same', 3, 2]
		]
	);
});

test('hunks collapse unchanged runs', () => {
	const a = Array.from({ length: 20 }, (_, i) => `l${i}`).join('\n');
	const b = a.replace('l10', 'L10');
	const h = hunks(diffLines(a, b), 2);
	assert.deepEqual(
		h.map((x) => (x.kind === 'gap' ? `gap${x.count}` : x.kind)),
		['gap8', 'same', 'same', 'del', 'add', 'same', 'same', 'gap7']
	);
});
