import assert from 'node:assert/strict';
import { test } from 'node:test';
import {
	aliasKind,
	parseCidr,
	reachableFrom,
	reachableTo,
	readPolicy,
	resolveAlias,
	splitDst,
	summarize,
	testsBlock,
	validPorts,
	withTests,
	writePolicy,
	type NetNode,
	type PolicyDoc
} from './policy.ts';

const nodes: NetNode[] = [
	{
		id: 1,
		name: 'alice-laptop',
		user: 'alice',
		ips: ['100.64.0.1', 'fd7a:115c:a1e0::1'],
		tags: []
	},
	{ id: 2, name: 'bob-pc', user: 'bob', ips: ['100.64.0.2'], tags: [] },
	{ id: 3, name: 'web', user: 'svc', ips: ['100.64.0.3'], tags: ['tag:server'] },
	{ id: 4, name: 'db', user: 'svc', ips: ['100.64.0.4'], tags: ['tag:server', 'tag:db'] },
	{ id: 5, name: 'alice-phone', user: 'alice', ips: ['100.64.0.5'], tags: [] }
];

const doc: PolicyDoc = {
	groups: { 'group:admins': ['alice@'] },
	hosts: { office: '10.1.0.0/16', dbhost: '100.64.0.4' },
	tagOwners: { 'tag:server': ['group:admins'], 'tag:db': ['group:admins'] },
	acls: [
		{ action: 'accept', src: ['group:admins'], dst: ['*:*'] },
		{ action: 'accept', src: ['bob@'], dst: ['tag:server:80,443', 'office:3389'] },
		{ action: 'accept', src: ['autogroup:member'], dst: ['autogroup:self:*'] },
		{ action: 'accept', src: ['tag:server'], dst: ['dbhost:5432'], proto: 'tcp' }
	]
};

test('reads HuJSON, notices comments, writes JSON back', () => {
	const r = readPolicy('// c\n{"acls": [{"action":"accept","src":["*"],"dst":["*:*"],},],}');
	assert.ok(r.ok);
	assert.equal(r.ok && r.hasComments, true);
	assert.equal(
		readPolicy('{"a":1}').ok && (readPolicy('{"a":1}') as { hasComments: boolean }).hasComments,
		false
	);
	assert.deepEqual(readPolicy('').ok && (readPolicy('') as { doc: PolicyDoc }).doc, {});
	assert.equal(readPolicy('[1]').ok, false);
	assert.equal(readPolicy('{').ok, false);

	const text = writePolicy({
		groups: {},
		acls: [{ action: 'accept', src: ['*'], dst: ['*:*'] }],
		nodeAttrs: [{ x: 1 }],
		autoApprovers: { routes: {}, exitNode: [] }
	});
	assert.deepEqual(JSON.parse(text), {
		acls: [{ action: 'accept', src: ['*'], dst: ['*:*'] }],
		nodeAttrs: [{ x: 1 }]
	});
});

test('alias kinds, destinations and ports', () => {
	assert.equal(aliasKind('*'), 'any');
	assert.equal(aliasKind('alice@'), 'user');
	assert.equal(aliasKind('group:x'), 'group');
	assert.equal(aliasKind('tag:x'), 'tag');
	assert.equal(aliasKind('autogroup:member'), 'autogroup');
	assert.equal(aliasKind('10.0.0.0/8'), 'ip');
	assert.equal(aliasKind('fd7a::/48'), 'ip');
	assert.equal(aliasKind('office', doc), 'host');
	assert.equal(aliasKind('office'), 'other');

	assert.deepEqual(splitDst('tag:server:80,443'), { alias: 'tag:server', ports: '80,443' });
	assert.deepEqual(splitDst('fd7a::/48:*'), { alias: 'fd7a::/48', ports: '*' });
	assert.deepEqual(splitDst('*:*'), { alias: '*', ports: '*' });

	for (const ok of ['*', '22', '80,443', '8000-8100', '0-65535']) assert.ok(validPorts(ok), ok);
	for (const bad of ['', 'x', '70000', '10-5', '22,']) assert.ok(!validPorts(bad), bad);

	assert.ok(parseCidr('100.64.0.0/10'));
	assert.ok(parseCidr('fd7a:115c:a1e0::/48'));
	assert.equal(parseCidr('300.1.1.1'), null);
	assert.equal(parseCidr('10.0.0.0/33'), null);
});

test('resolves aliases to nodes', () => {
	const names = (a: string, self?: string) =>
		resolveAlias(a, doc, nodes, self).nodes.map((n) => n.name);
	assert.deepEqual(names('alice@'), ['alice-laptop', 'alice-phone']);
	assert.deepEqual(names('group:admins'), ['alice-laptop', 'alice-phone']);
	assert.deepEqual(names('tag:server'), ['web', 'db']);
	assert.deepEqual(names('svc@'), [], 'tagged nodes do not belong to their user');
	assert.deepEqual(names('autogroup:member'), ['alice-laptop', 'bob-pc', 'alice-phone']);
	assert.deepEqual(names('autogroup:tagged'), ['web', 'db']);
	assert.deepEqual(names('autogroup:self', 'alice'), ['alice-laptop', 'alice-phone']);
	assert.deepEqual(names('dbhost'), ['db']);
	assert.deepEqual(names('100.64.0.0/30'), ['alice-laptop', 'bob-pc', 'web']);
	assert.deepEqual(names('fd7a:115c:a1e0::1'), ['alice-laptop']);
	assert.deepEqual(resolveAlias('office', doc, nodes).networks, ['10.1.0.0/16']);
});

test('computes outbound and inbound access', () => {
	const bob = nodes[1];
	const out = summarize(reachableFrom(doc, nodes, bob));
	assert.deepEqual(
		out.map((e) => [e.node?.name ?? e.network, e.ports.join(',')]),
		[
			['10.1.0.0/16', '3389'],
			['db', '80,443'],
			['web', '80,443']
		]
	);

	const web = nodes[2];
	const into = summarize(reachableTo(doc, nodes, web));
	assert.deepEqual(
		into.map((e) => [e.node?.name, e.ports.join(','), e.rules.join(',')]),
		[
			['alice-laptop', '*', '0'],
			['alice-phone', '*', '0'],
			['bob-pc', '80,443', '1']
		]
	);

	// autogroup:self: alice's devices reach each other, bob's do not reach alice's.
	const phone = nodes[4];
	assert.ok(
		reachableTo(doc, nodes, phone).some((a) => a.node?.name === 'alice-laptop' && a.rule === 2)
	);
	assert.ok(!reachableTo(doc, nodes, phone).some((a) => a.node?.name === 'bob-pc'));

	// proto-limited rules are reported with their protocol.
	const db = summarize(reachableFrom(doc, nodes, web)).find((e) => e.node?.name === 'db');
	assert.deepEqual(db?.ports, ['5432/tcp']);
});

test('builds a Headscale tests block from the result', () => {
	const bob = nodes[1];
	const tests = testsBlock(bob, reachableFrom(doc, nodes, bob));
	assert.deepEqual(tests, [{ src: '100.64.0.2', accept: ['100.64.0.3:80', '100.64.0.4:80'] }]);
	const text = withTests(doc, tests);
	assert.deepEqual(JSON.parse(text).tests, tests);
	assert.equal(doc.tests, undefined, 'the original is not changed');
});

test('counts and renames references', async () => {
	const { countRefs, renameRefs, renameKey, clone } = await import('./policy.ts');
	const d = clone(doc);
	assert.equal(countRefs(d, 'tag:server'), 2); // rule 1 dst, rule 3 src
	assert.equal(countRefs(d, 'group:admins'), 3); // rule 0 src, two tagOwners
	assert.equal(countRefs(d, 'nope'), 0);
	renameRefs(d, 'tag:server', 'tag:srv');
	assert.deepEqual(d.acls![1].dst, ['tag:srv:80,443', 'office:3389']);
	assert.deepEqual(d.acls![3].src, ['tag:srv']);
	assert.equal(countRefs(d, 'tag:server'), 0);
	assert.deepEqual(Object.keys(renameKey({ a: 1, b: 2, c: 3 }, 'b', 'x', 9)), ['a', 'x', 'c']);
	assert.deepEqual(renameKey({ a: 1 }, 'new', 'n', 5), { a: 1, n: 5 });
});

test('writes one rule or group per line', async () => {
	const { writePolicy } = await import('./policy.ts');
	const out = writePolicy({
		groups: { 'group:a': ['x@', 'y@'] },
		acls: [{ action: 'accept', src: ['group:a'], dst: ['*:*'] }]
	});
	assert.equal(
		out,
		'{\n  "groups": {\n    "group:a": ["x@", "y@"]\n  },\n  "acls": [\n' +
			'    { "action": "accept", "src": ["group:a"], "dst": ["*:*"] }\n  ]\n}\n'
	);
	const long = writePolicy({ hosts: { ['h'.repeat(120)]: '10.0.0.1' } });
	assert.match(long, /^ {4}"h+": "10\.0\.0\.1"$/m);
});
