/**
 * Where the hosts of the graph stand. A host that is there already never moves: after a click everything else is where it was,
 * and only the new neighbors look for a place, on the side of their host that is free.
 */
import type { Schema } from '../../api/client.ts';

type Graph = Pick<Schema['Graph'], 'nodes' | 'links'>;
export interface Spot {
	x: number;
	y: number;
}
/** From an opened host to the first ring of its neighbors, and from ring to ring. */
const RING = 100;
const NEXT = 55;
/** The least distance of two hosts. */
export const LEAST = 30;
const ROUNDS = 120;

const far = (a: Spot, b: Spot): number => Math.hypot(a.x - b.x, a.y - b.y);

/** Places around a host: all around the first one, and a fan away from its opener for the others. */
function around(hub: Spot, from: Spot | undefined, n: number): Spot[] {
	const wide = from ? (Math.PI * 5) / 4 : Math.PI * 2;
	const middle = from ? Math.atan2(hub.y - from.y, hub.x - from.x) : -Math.PI / 2;
	const out: Spot[] = [];
	for (let ring = 0; out.length < n; ring++) {
		const r = RING + ring * NEXT;
		const here = Math.min(n - out.length, Math.max(1, Math.floor((wide * r) / LEAST)));
		for (let i = 0; i < here; i++) {
			const part = from ? (here === 1 ? 0 : i / (here - 1) - 0.5) : i / here;
			// Every second ring stands in the gaps of the one before.
			const a = middle + wide * (part + (from || ring % 2 === 0 ? 0 : 0.5 / here));
			out.push({ x: hub.x + r * Math.cos(a), y: hub.y + r * Math.sin(a) });
		}
	}
	return out;
}

/** Pushes the new ones apart, and away from what stands. */
function settle(fresh: readonly Spot[], all: readonly Spot[]): void {
	for (let round = 0; round < ROUNDS; round++) {
		let moved = false;
		fresh.forEach((a, i) => {
			for (const b of all) {
				if (a === b) continue;
				const d = far(a, b);
				if (d >= LEAST) continue;
				// Two at the same place part in a direction that depends on their number alone.
				const [ux, uy] = d > 0.01 ? [(a.x - b.x) / d, (a.y - b.y) / d] : [Math.cos(i), Math.sin(i)];
				a.x += ux * (LEAST - d + 0.5);
				a.y += uy * (LEAST - d + 0.5);
				moved = true;
			}
		});
		if (!moved) return;
	}
}

export function place(graph: Graph, before: ReadonlyMap<string, Spot>): Map<string, Spot> {
	const spots = new Map<string, Spot>();
	for (const n of graph.nodes) {
		const was = before.get(n.id);
		if (was) spots.set(n.id, was);
	}
	const beside = (id: string): string[] =>
		graph.links.flatMap((l) => (l.from === id ? [l.to] : l.to === id ? [l.from] : []));
	const open = graph.nodes.filter((n) => n.open).map((n) => n.id);
	for (const id of open) {
		if (!spots.has(id)) {
			const right = Math.max(...[...spots.values()].map((s) => s.x));
			spots.set(id, spots.size === 0 ? { x: 0, y: 0 } : { x: right + 2 * RING, y: 0 });
		}
		const hub = spots.get(id) as Spot;
		const fresh = [...new Set(beside(id))].filter((n) => !spots.has(n));
		const opener = beside(id).find((n) => open.includes(n) && n !== id && spots.has(n));
		const found = around(hub, opener ? spots.get(opener) : undefined, fresh.length);
		fresh.forEach((n, i) => spots.set(n, found[i] as Spot));
		settle(found, [...spots.values()]);
	}
	return spots;
}
