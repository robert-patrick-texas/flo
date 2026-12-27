import { expect, test } from 'vitest';
import { edgesOf, gapsOf } from './coverage.ts';

const HOUR = 3_600_000;
const start = '2026-12-25T15:00:00Z';
const first = Date.parse(start);

test('a gap never reaches over the ends of the period', () => {
	const site = { kind: 'site', id: '14', name: 'S14' };
	const cells = [0, ...Array<number>(22).fill(1), 0, 0];
	const grid = { start, step: 3600, sites: [{ site, in: Array<number>(25).fill(1), out: cells }] };
	const period = { from: '2026-12-25T15:20:00Z', to: '2026-12-26T15:02:00Z' };
	const times = gapsOf(grid, period).rows.map((r) => r.cells.slice(2, 4));
	expect(times).toEqual([
		[first + HOUR / 3, first + HOUR],
		[first + 23 * HOUR, first + 24 * HOUR + HOUR / 30]
	]);
	expect(edgesOf(grid, undefined)(25)).toBe(first + 25 * HOUR);
	// The headline of another period, while the new one is on its way.
	const other = edgesOf(grid, { from: '2026-12-20T15:20:00Z', to: '2026-12-20T16:20:00Z' });
	expect([other(0), other(25)]).toEqual([first, first + 25 * HOUR]);
});
