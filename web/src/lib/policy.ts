// Policy model for the visual editor and the access test: reads the HuJSON
// policy into an object, writes it back, resolves aliases to nodes and works
// out who can reach what. Pure functions, no Svelte, unit tested.
//
// The access computation mirrors Headscale's ACL semantics closely enough to
// explain a policy, but Headscale is the authority: the access test can ask it
// to confirm the result (see testsBlock).

import { parse, tokenize } from './hujson.ts';

export interface AclRule {
	action: string;
	src: string[];
	dst: string[];
	proto?: string;
	[k: string]: unknown;
}

export interface SshRule {
	action: string; // accept | check
	src: string[];
	dst: string[];
	users: string[];
	checkPeriod?: string;
	[k: string]: unknown;
}

export interface AutoApprovers {
	routes?: Record<string, string[]>;
	exitNode?: string[];
	[k: string]: unknown;
}

export interface PolicyDoc {
	groups?: Record<string, string[]>;
	tagOwners?: Record<string, string[]>;
	hosts?: Record<string, string>;
	acls?: AclRule[];
	ssh?: SshRule[];
	autoApprovers?: AutoApprovers;
	[k: string]: unknown;
}

export type ReadResult =
	{ ok: true; doc: PolicyDoc; hasComments: boolean } | { ok: false; message: string };

/** Parses the policy text. An empty text is an empty policy. */
export function readPolicy(text: string): ReadResult {
	try {
		const v = text.trim() === '' ? {} : parse(text);
		if (!v || typeof v !== 'object' || Array.isArray(v)) {
			return { ok: false, message: 'the policy must be a JSON object' };
		}
		return { ok: true, doc: v as PolicyDoc, hasComments: hasComments(text) };
	} catch (e) {
		return { ok: false, message: e instanceof Error ? e.message : String(e) };
	}
}

export function hasComments(text: string): boolean {
	return tokenize(text).some((t) => t.kind === 'comment');
}

const isEmpty = (v: unknown) =>
	v === undefined ||
	(Array.isArray(v) && v.length === 0) ||
	(v !== null && typeof v === 'object' && !Array.isArray(v) && Object.keys(v).length === 0);

/**
 * Writes the policy as indented JSON (valid HuJSON). Sections the editor
 * empties are dropped; unknown sections and fields are kept as they are, and
 * the order of existing sections does not change.
 */
export function writePolicy(doc: PolicyDoc): string {
	const out: Record<string, unknown> = {};
	for (const [k, v] of Object.entries(doc)) {
		if (k === 'autoApprovers' && v && typeof v === 'object') {
			const a: Record<string, unknown> = {};
			for (const [ak, av] of Object.entries(v)) if (!isEmpty(av)) a[ak] = av;
			if (!isEmpty(a)) out[k] = a;
			continue;
		}
		if (!isEmpty(v)) out[k] = v;
	}
	return format(out, '') + '\n';
}

/** A deep copy, so edits never touch the parsed original. */
export const clone = <T>(v: T): T => JSON.parse(JSON.stringify(v)) as T;

// ---- aliases ----

export type AliasKind = 'any' | 'user' | 'group' | 'tag' | 'autogroup' | 'host' | 'ip' | 'other';

export function aliasKind(a: string, doc?: PolicyDoc): AliasKind {
	if (a === '*') return 'any';
	if (a.startsWith('group:')) return 'group';
	if (a.startsWith('tag:')) return 'tag';
	if (a.startsWith('autogroup:')) return 'autogroup';
	if (parseCidr(a)) return 'ip';
	if (a.includes('@')) return 'user';
	if (doc?.hosts && a in doc.hosts) return 'host';
	return 'other';
}

/** Splits an ACL destination "alias:ports" (the ports follow the last colon). */
export function splitDst(d: string): { alias: string; ports: string } {
	const i = d.lastIndexOf(':');
	if (i <= 0) return { alias: d, ports: '*' };
	return { alias: d.slice(0, i), ports: d.slice(i + 1) || '*' };
}

export function joinDst(alias: string, ports: string): string {
	return `${alias}:${ports.trim() || '*'}`;
}

/** "*", or a comma list of ports and ranges ("22", "80,443", "8000-8100"). */
export function validPorts(p: string): boolean {
	const s = p.trim();
	if (s === '*') return true;
	if (s === '') return false;
	return s.split(',').every((part) => {
		const m = /^(\d{1,5})(?:-(\d{1,5}))?$/.exec(part.trim());
		if (!m) return false;
		const a = Number(m[1]);
		const b = m[2] === undefined ? a : Number(m[2]);
		return a <= 65535 && b <= 65535 && a <= b;
	});
}

// ---- IP / CIDR ----

interface Cidr {
	v6: boolean;
	base: bigint;
	bits: number;
}

function parseIp(s: string): { v6: boolean; n: bigint } | null {
	if (/^\d{1,3}(\.\d{1,3}){3}$/.test(s)) {
		const p = s.split('.').map(Number);
		if (p.some((x) => x > 255)) return null;
		return { v6: false, n: BigInt(((p[0] << 24) >>> 0) + (p[1] << 16) + (p[2] << 8) + p[3]) };
	}
	if (s.includes(':') && /^[0-9a-fA-F:.]+$/.test(s)) {
		const halves = s.split('::');
		if (halves.length > 2) return null;
		const head = halves[0] ? halves[0].split(':') : [];
		const tail = halves.length === 2 && halves[1] ? halves[1].split(':') : [];
		const missing = 8 - head.length - tail.length;
		if (halves.length === 1 ? head.length !== 8 : missing < 1) return null;
		const groups = [...head, ...Array(halves.length === 2 ? missing : 0).fill('0'), ...tail];
		let n = 0n;
		for (const g of groups) {
			if (!/^[0-9a-fA-F]{1,4}$/.test(g)) return null;
			n = (n << 16n) | BigInt(parseInt(g, 16));
		}
		return { v6: true, n };
	}
	return null;
}

export function parseCidr(s: string): Cidr | null {
	const [ip, len] = s.split('/');
	const a = parseIp(ip);
	if (!a) return null;
	const max = a.v6 ? 128 : 32;
	const bits = len === undefined ? max : Number(len);
	if (
		!Number.isInteger(bits) ||
		bits < 0 ||
		bits > max ||
		(len !== undefined && !/^\d+$/.test(len))
	)
		return null;
	const shift = BigInt(max - bits);
	return { v6: a.v6, base: (a.n >> shift) << shift, bits };
}

function cidrContains(c: Cidr, ip: string): boolean {
	const a = parseIp(ip);
	if (!a || a.v6 !== c.v6) return false;
	const shift = BigInt((c.v6 ? 128 : 32) - c.bits);
	return (a.n >> shift) << shift === c.base;
}

// ---- resolving aliases to nodes ----

/** The node fields the access computation needs. */
export interface NetNode {
	id: number;
	name: string;
	user: string; // owner's user name; ignored for tagged nodes
	ips: string[];
	tags: string[];
}

const tagged = (n: NetNode) => n.tags.length > 0;

/** "alice@" or "alice@example.com" names the user "alice" (or that full name). */
function userMatches(alias: string, user: string): boolean {
	if (!user) return false;
	const at = alias.indexOf('@');
	if (at < 0) return alias === user;
	return alias === user || alias.slice(0, at) === user || alias === `${user}@`;
}

export interface Resolved {
	nodes: NetNode[];
	/** Address ranges that are not (only) tailnet nodes, e.g. subnets. */
	networks: string[];
}

/**
 * The nodes an alias stands for. `self` is the source node's user, used for
 * autogroup:self in destinations. Tagged nodes do not belong to a user.
 */
export function resolveAlias(
	alias: string,
	doc: PolicyDoc,
	nodes: NetNode[],
	self?: string
): Resolved {
	const pick = (f: (n: NetNode) => boolean): Resolved => ({ nodes: nodes.filter(f), networks: [] });
	const kind = aliasKind(alias, doc);
	switch (kind) {
		case 'any':
			return { nodes, networks: ['*'] };
		case 'user':
			return pick((n) => !tagged(n) && userMatches(alias, n.user));
		case 'group': {
			const members = doc.groups?.[alias] ?? [];
			return pick((n) => !tagged(n) && members.some((m) => userMatches(m, n.user)));
		}
		case 'tag':
			return pick((n) => n.tags.includes(alias));
		case 'autogroup':
			if (alias === 'autogroup:member') return pick((n) => !tagged(n));
			if (alias === 'autogroup:tagged') return pick(tagged);
			if (alias === 'autogroup:self') return pick((n) => !tagged(n) && !!self && n.user === self);
			if (alias === 'autogroup:internet') return { nodes: [], networks: ['internet'] };
			return { nodes: [], networks: [] };
		case 'host':
		case 'ip': {
			const target = kind === 'host' ? (doc.hosts?.[alias] ?? '') : alias;
			const c = parseCidr(target);
			if (!c) return { nodes: [], networks: [] };
			const inside = nodes.filter((n) => n.ips.some((ip) => cidrContains(c, ip)));
			const single = c.bits === (c.v6 ? 128 : 32);
			return { nodes: inside, networks: single && inside.length ? [] : [target] };
		}
		default:
			return { nodes: [], networks: [] };
	}
}

// ---- access ----

export interface Access {
	/** The other end: a node, or a network (CIDR, "*", "internet"). */
	node?: NetNode;
	network?: string;
	ports: string;
	proto?: string;
	/** Index of the granting rule in doc.acls. */
	rule: number;
}

const accepts = (r: AclRule) => (r.action ?? 'accept') === 'accept';

/** What `src` may reach, one entry per rule and destination. */
export function reachableFrom(doc: PolicyDoc, nodes: NetNode[], src: NetNode): Access[] {
	const out: Access[] = [];
	(doc.acls ?? []).forEach((r, i) => {
		if (!accepts(r)) return;
		if (!(r.src ?? []).some((a) => resolveAlias(a, doc, nodes).nodes.some((n) => n.id === src.id)))
			return;
		for (const d of r.dst ?? []) {
			const { alias, ports } = splitDst(d);
			const res = resolveAlias(alias, doc, nodes, tagged(src) ? undefined : src.user);
			for (const n of res.nodes)
				if (n.id !== src.id) out.push({ node: n, ports, proto: r.proto, rule: i });
			for (const net of res.networks) out.push({ network: net, ports, proto: r.proto, rule: i });
		}
	});
	return out;
}

/** Who may reach `dst`, one entry per rule and source node. */
export function reachableTo(doc: PolicyDoc, nodes: NetNode[], dst: NetNode): Access[] {
	const out: Access[] = [];
	(doc.acls ?? []).forEach((r, i) => {
		if (!accepts(r)) return;
		const sources = new Map<number, NetNode>();
		for (const a of r.src ?? [])
			for (const n of resolveAlias(a, doc, nodes).nodes) sources.set(n.id, n);
		for (const s of sources.values()) {
			if (s.id === dst.id) continue;
			const ports = (r.dst ?? [])
				.map(splitDst)
				.filter(({ alias }) =>
					resolveAlias(alias, doc, nodes, tagged(s) ? undefined : s.user).nodes.some(
						(n) => n.id === dst.id
					)
				)
				.map((d) => d.ports);
			if (ports.length) out.push({ node: s, ports: ports.join(','), proto: r.proto, rule: i });
		}
	});
	return out;
}

/** Merges entries per node/network: ports joined, rules listed. */
export function summarize(
	list: Access[]
): { key: string; node?: NetNode; network?: string; ports: string[]; rules: number[] }[] {
	const m = new Map<
		string,
		{ key: string; node?: NetNode; network?: string; ports: string[]; rules: number[] }
	>();
	for (const a of list) {
		const key = a.node ? `n${a.node.id}` : `w${a.network}`;
		const e = m.get(key) ?? { key, node: a.node, network: a.network, ports: [], rules: [] };
		const p = a.proto ? `${a.ports}/${a.proto}` : a.ports;
		for (const x of p.split(',')) if (!e.ports.includes(x)) e.ports.push(x);
		if (!e.rules.includes(a.rule)) e.rules.push(a.rule);
		m.set(key, e);
	}
	const list2 = [...m.values()];
	for (const e of list2) if (e.ports.includes('*')) e.ports = ['*'];
	return list2.sort((a, b) =>
		(a.node?.name ?? a.network ?? '').localeCompare(b.node?.name ?? b.network ?? '')
	);
}

/** A port that the "ports" spec allows, for a Headscale policy test. */
function samplePort(ports: string): string {
	const first = ports.split(',')[0].trim();
	return first === '*' ? '1' : first.split('-')[0];
}

/** The node's IPv4 address, else its first address. */
export const mainIp = (n: NetNode) => n.ips.find((ip) => !ip.includes(':')) ?? n.ips[0] ?? '';

/**
 * A Headscale `tests` entry asserting what the access test computed for
 * `src`: every listed node must be reachable on (one of) its ports. Headscale
 * runs it on CheckPolicy, so a mismatch shows up as a rejected check.
 */
export function testsBlock(src: NetNode, outbound: Access[]): { src: string; accept: string[] }[] {
	const accept = new Set<string>();
	for (const a of outbound) {
		if (!a.node || a.proto || !mainIp(a.node)) continue;
		accept.add(`${mainIp(a.node)}:${samplePort(a.ports)}`);
	}
	if (!mainIp(src) || accept.size === 0) return [];
	return [{ src: mainIp(src), accept: [...accept].sort() }];
}

/** The policy text with an extra `tests` block (the saved policy is not touched). */
export function withTests(doc: PolicyDoc, tests: { src: string; accept: string[] }[]): string {
	const copy = clone(doc);
	copy.tests = [...((copy.tests as unknown[]) ?? []), ...tests];
	return writePolicy(copy);
}

// ---- references ----

/** Calls f for every alias list in the policy (rules, SSH, owners, approvers). */
function eachAliasList(doc: PolicyDoc, f: (list: string[], dst: boolean) => string[]): void {
	for (const r of doc.acls ?? []) {
		r.src = f(r.src ?? [], false);
		r.dst = f(r.dst ?? [], true);
	}
	for (const r of doc.ssh ?? []) {
		r.src = f(r.src ?? [], false);
		r.dst = f(r.dst ?? [], false);
	}
	for (const k of Object.keys(doc.tagOwners ?? {})) doc.tagOwners![k] = f(doc.tagOwners![k], false);
	const aa = doc.autoApprovers;
	if (aa?.routes) for (const k of Object.keys(aa.routes)) aa.routes[k] = f(aa.routes[k], false);
	if (aa?.exitNode) aa.exitNode = f(aa.exitNode, false);
}

const refAlias = (entry: string, dst: boolean) => (dst ? splitDst(entry).alias : entry);

/** How many alias lists mention `alias` (a group, tag or host name). */
export function countRefs(doc: PolicyDoc, alias: string): number {
	let n = 0;
	eachAliasList(clone(doc), (list, dst) => {
		if (list.some((e) => refAlias(e, dst) === alias)) n++;
		return list;
	});
	return n;
}

/** Renames a group, tag or host everywhere it is used (in place). */
export function renameRefs(doc: PolicyDoc, from: string, to: string): void {
	if (from === to) return;
	eachAliasList(doc, (list, dst) =>
		list.map((e) => {
			if (refAlias(e, dst) !== from) return e;
			return dst ? joinDst(to, splitDst(e).ports) : to;
		})
	);
}

/** Renames a key of a record keeping the key order. */
export function renameKey<V>(
	rec: Record<string, V>,
	from: string,
	to: string,
	value: V
): Record<string, V> {
	const out: Record<string, V> = {};
	let done = false;
	for (const [k, v] of Object.entries(rec)) {
		if (k === from) {
			out[to] = value;
			done = true;
		} else if (k !== to) out[k] = v;
	}
	if (!done) out[to] = value;
	return out;
}

const WIDTH = 100;

/** Inline JSON with spaces after separators: { "a": ["b", "c"] }. */
function inline(v: unknown): string {
	if (Array.isArray(v)) return `[${v.map(inline).join(', ')}]`;
	if (v && typeof v === 'object')
		return `{ ${Object.entries(v)
			.map(([k, x]) => `${JSON.stringify(k)}: ${inline(x)}`)
			.join(', ')} }`;
	return JSON.stringify(v);
}

/**
 * Indented JSON that keeps short values on one line, the way policies are
 * usually written by hand: one rule or group per line.
 */
function format(v: unknown, indent: string): string {
	const one = inline(v);
	// Top-level sections stay open; their entries go on one line when short.
	if (indent.length > 2 && indent.length + one.length <= WIDTH) return one;
	const inner = indent + '  ';
	if (Array.isArray(v)) {
		if (!v.length) return '[]';
		return `[\n${v.map((x) => inner + format(x, inner)).join(',\n')}\n${indent}]`;
	}
	if (v && typeof v === 'object') {
		const e = Object.entries(v);
		if (!e.length) return '{}';
		return `{\n${e.map(([k, x]) => `${inner}${JSON.stringify(k)}: ${format(x, inner)}`).join(',\n')}\n${indent}}`;
	}
	return one;
}
