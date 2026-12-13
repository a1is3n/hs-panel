// One shared server-sent event stream per tab: the node list (pushed after
// every poll) and new node events. Pages read `live`; components that need
// every new event register with onEvents.
import type { Node, NodeEvent } from './api.ts';
import { setSession } from './session.svelte.ts';

export const live = $state({
	nodes: null as Node[] | null,
	at: null as string | null,
	connected: false,
	headscaleDown: false
});

type Listener = (evs: NodeEvent[]) => void;
const listeners = new Set<Listener>();
let source: EventSource | null = null;

/** Calls fn with every batch of new events; returns an unsubscribe function. */
export function onEvents(fn: Listener): () => void {
	listeners.add(fn);
	return () => listeners.delete(fn);
}

export function startLive() {
	if (source) return;
	source = new EventSource('/api/v1/events/stream');
	source.onopen = () => (live.connected = true);
	source.onerror = () => (live.connected = false); // the browser reconnects by itself
	source.addEventListener('nodes', (e) => {
		const body = JSON.parse((e as MessageEvent).data) as { nodes: Node[]; at: string };
		live.nodes = body.nodes;
		live.at = body.at;
		live.headscaleDown = false;
		live.connected = true;
	});
	source.addEventListener('events', (e) => {
		const evs = JSON.parse((e as MessageEvent).data) as NodeEvent[];
		for (const fn of listeners) fn(evs);
	});
	source.addEventListener('error', (e) => {
		if ((e as MessageEvent).data) live.headscaleDown = true;
	});
	source.addEventListener('session_ended', () => {
		stopLive();
		setSession(null);
		location.assign('/login?next=' + encodeURIComponent(location.pathname));
	});
}

export function stopLive() {
	source?.close();
	source = null;
	live.connected = false;
	live.nodes = null;
}
