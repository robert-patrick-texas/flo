import { expect, test } from 'vitest';
import type { Schema } from '../../api/client.ts';
import { LEAST, place, type Spot } from './place.ts';

type Graph = Pick<Schema['Graph'], 'nodes' | 'links'>;
/** Each opened host with its neighbors. */
function graph(stars: Record<string, string[]>): Graph {
	const ids = [...new Set([...Object.keys(stars), ...Object.values(stars).flat()])];
	return {
		nodes: ids.map((id) => ({
			id,
			name: id,
			role: 'client',
			open: id in stars,
			more: 0,
			bytes: 1
		})),
		links: Object.entries(stars).flatMap(([from, list]) =>
			list.map((to) => ({ from, to, bytes: 1, sent: 1, received: 0, initiator: 'from' as const }))
		)
	};
}
const some = (name: string, n: number): string[] =>
	Array.from({ length: n }, (_, i) => `${name}${i}`);
function closest(spots: ReadonlyMap<string, Spot>): number {
	const all = [...spots.values()];
	return Math.min(
		...all.flatMap((a, i) => all.slice(i + 1).map((b) => Math.hypot(a.x - b.x, a.y - b.y)))
	);
}

test('the neighbors stand around their host, and none on another', () => {
	for (const n of [1, 2, 12, 51]) {
		const spots = place(graph({ a: some('n', n) }), new Map());
		expect(spots.size).toBe(n + 1);
		expect(spots.get('a')).toEqual({ x: 0, y: 0 });
		expect(closest(spots)).toBeGreaterThan(LEAST * 0.95);
	}
});

test('what is there stays when a neighbor is opened, and when one is closed', () => {
	const first = place(graph({ a: some('n', 12) }), new Map());
	const before = new Map([...first].map(([id, s]) => [id, { ...s }]));
	const second = place(graph({ a: some('n', 12), n3: ['a', ...some('m', 12)] }), first);
	for (const [id, spot] of before) expect(second.get(id)).toEqual(spot);
	expect(second.size).toBe(25);
	expect(closest(second)).toBeGreaterThan(LEAST * 0.9);
	const third = place(graph({ a: some('n', 12) }), second);
	expect([...third.keys()].sort()).toEqual([...before.keys()].sort());
	for (const [id, spot] of before) expect(third.get(id)).toEqual(spot);
});

test('twenty opened hosts with fifty neighbors each find a place in time', () => {
	const stars: Record<string, string[]> = {};
	for (let i = 0; i < 20; i++) stars[`h${i}`] = [...(i > 0 ? ['h0'] : []), ...some(`h${i}n`, 50)];
	const begin = performance.now();
	const spots = place(graph(stars), new Map());
	expect(spots.size).toBe(20 * 51);
	expect([...spots.values()].every((s) => Number.isFinite(s.x) && Number.isFinite(s.y))).toBe(true);
	expect(performance.now() - begin).toBeLessThan(3000);
});
