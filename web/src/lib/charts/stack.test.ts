import { expect, test } from 'vitest';
import type { Band, Values } from './series.ts';
import { area, edges, lines, meet, modeOf, place, runs, sides, yOf } from './stack.ts';

const band = (key: string, up: Values, down: Values): Band => ({
	key,
	name: key,
	short: key,
	slot: 1,
	in: up,
	out: down,
	mean: { in: 0, out: 0 }
});
const two = [band('a', [1, 2, 3], [1, 1, 1]), band('b', [4, 4, 4], [2, 2, 2])];

test('bands stand on each other', () => {
	expect(edges([two[0]!.in, two[1]!.in], 3)).toEqual([
		{ lo: [0, 0, 0], hi: [1, 2, 3] },
		{ lo: [1, 2, 3], hi: [5, 6, 7] }
	]);
});

test('a gap has no band, and is never drawn as zero', () => {
	const gap: Values = [5, null, null, 5, 5];
	expect(runs([gap, [1, 1, 1, 1, 1]], 5)).toEqual([
		[0, 0],
		[3, 4]
	]);
	const [up, down] = sides([band('a', gap, [1, 1, 1, 1, 1])], 5, 'both', false, 0, 100, 5);
	expect(up!.gaps).toEqual([[1, 2]]);
	expect(down!.gaps).toEqual([]);
	const path = area(
		up!.edges[0]!,
		up!.runs,
		(i) => i * 10,
		(v) => yOf(up!, v)
	);
	expect(path.match(/M/g)).toHaveLength(2);
	expect(path).not.toContain('10.0,');
	expect(path).not.toContain('20.0,');
});

test('a period with one point alone is drawn over its whole width', () => {
	const [up] = sides([band('a', [5], [1])], 1, 'both', false, 0, 100, 5);
	const path = area(
		up!.edges[0]!,
		up!.runs,
		(i) => i * 900,
		(v) => yOf(up!, v)
	);
	expect(path).toMatch(/^M0\.0,[\d.]+L900\.0,/);
});

test('mirrored: one scale, in above the line and out below it', () => {
	const [up, down] = sides(two, 3, 'both', false, 0, 100, 5);
	expect(up!.per).toBe(down!.per);
	expect(up!.zero).toBe(down!.zero);
	expect(yOf(up!, 7)).toBeLessThan(up!.zero);
	expect(yOf(down!, 3)).toBeGreaterThan(down!.zero);
	expect(yOf(up!, 7)).toBeGreaterThanOrEqual(0);
	expect(yOf(down!, 3)).toBeLessThanOrEqual(100);
});

test('two charts: each has its own scale, and both stand', () => {
	const [up, down] = sides(two, 3, 'both', true, 0, 130, 6);
	expect(up!.per).not.toBe(down!.per);
	expect(up!.bottom).toBeLessThan(down!.top);
	expect(up!.up && down!.up).toBe(true);
	expect(yOf(down!, 3)).toBeGreaterThanOrEqual(down!.top);
});

test('total adds both directions', () => {
	const [s] = sides(two, 3, 'total', false, 0, 100, 5);
	expect(s!.max).toBe(10);
	expect(sides(two, 3, 'out', false, 0, 100, 5)[0]!.up).toBe(false);
});

test('nothing at all still has a scale', () => {
	const [up] = sides([band('a', [0, 0], [0, 0])], 2, 'both', false, 0, 100, 5);
	expect(Number.isFinite(up!.per)).toBe(true);
	expect(lines(up!).length).toBeLessThan(10);
	expect(sides([], 0, 'both', false, 0, 100, 5)).toHaveLength(2);
});

test('the lines of the grid stay inside', () => {
	const [up] = sides(two, 3, 'both', false, 0, 100, 5);
	for (const v of lines(up!)) expect(yOf(up!, v)).toBeGreaterThanOrEqual(0);
});

test('a name stands where its band has the most room, and never in a gap', () => {
	const e = edges([[1, 1, 1, 9, 9, 9, 1, 1, 1]], 9)[0]!;
	const y = (v: number): number => 100 - v * 10;
	expect(place(e, 1, y, [[0, 8]])).toMatchObject({ i: 4, room: 90 });
	expect(place(e, 1, y, [[0, 2]]).room).toBe(10);
	expect(place(e, 4, y, [[0, 2]]).i).toBe(-1);
});

test('a name does not stand across a band that is thin at one point', () => {
	const thin = Array.from({ length: 101 }, (_, i) => (i % 10 === 7 ? 1 : 100));
	const y = (v: number): number => 100 - v;
	expect(place(edges([thin], 101)[0]!, 20, y, [[0, 100]]).room).toBe(1);
});

test('boxes that touch', () => {
	const box = { x0: 0, x1: 10, y0: 0, y1: 10 };
	expect(meet(box, { x0: 9, x1: 20, y0: 9, y1: 20 })).toBe(true);
	expect(meet(box, { x0: 10, x1: 20, y0: 0, y1: 10 })).toBe(false);
});

test('both halves of a mirrored chart have one unit, and two charts have their own', () => {
	const large = [band('a', [1.6e9, 1.6e9], [6e8, 6e8])];
	expect(sides(large, 2, 'both', false, 0, 100, 5).map((s) => s.most)).toEqual([1.6e9, 1.6e9]);
	expect(sides(large, 2, 'both', true, 0, 100, 5).map((s) => s.most)).toEqual([1.6e9, 6e8]);
});

test('a chart draws only what its answer holds, and never adds up different hosts', () => {
	const both = { dirs: ['in', 'out'], measure: 'bytes' } as const;
	expect(modeOf(both, 'both')).toBe('both');
	expect(modeOf(both, 'total')).toBe('total');
	expect(modeOf({ ...both, dirs: ['in'] }, 'both')).toBe('in');
	expect(modeOf({ ...both, measure: 'hosts' }, 'total')).toBe('both');
});
