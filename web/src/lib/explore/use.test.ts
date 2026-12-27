import { expect, test } from 'vitest';
import type { Answer } from '../ask/ask.ts';
import { seriesOf } from '../charts/series.ts';
import { overWords, rateOf, useOf, wayOf } from './use.ts';

/** One direction of a line, by points of a step from 14:00 on. The period can cut the first and the last one. */
const line = (points: (number | null)[], minutes: number, from = 0, to = points.length * minutes) =>
	seriesOf({
		measure: 'bits_per_second',
		columns: [],
		rows: [],
		rest: { count: 0, row: { key: [], in: 0, out: 0 } },
		total: { key: [], in: 0, out: 0, points_in: points, points_out: points },
		points: points.length,
		start: '2026-12-26T14:00:00Z',
		info: {
			from: new Date(Date.parse('2026-12-26T14:00:00Z') + from * 60_000).toISOString(),
			to: new Date(Date.parse('2026-12-26T14:00:00Z') + to * 60_000).toISOString(),
			step: minutes * 60
		}
	} as unknown as Answer);

test('the time over 80% is that inside the period, and a gap is not an empty line', () => {
	const points = [...new Array<number>(18).fill(100), 900, 100, null];
	expect(useOf(line(points, 15), 'in', 1000)).toEqual({
		p95: 100,
		peak: 900,
		over: 900,
		gaps: true
	});
	expect(useOf(line([null, null], 15), 'in', 1000)).toMatchObject({ p95: null, over: null });
	expect(useOf(line(points, 15), 'in', null).over).toBeNull();
	// Three minutes over an edge of the steps are three minutes, and not twice fifteen.
	expect(useOf(line([900, 900], 15, 13, 16), 'in', 1000).over).toBe(180);
	// Thirty minutes of an hour, by the minute. The percentile is of the means of 15 minutes.
	const hour = Array.from({ length: 60 }, (_, i) => (i >= 10 && i < 40 ? 900 : 0));
	expect(useOf(line(hour, 1), 'in', 1000)).toEqual({
		p95: 900,
		peak: 900,
		over: 1800,
		gaps: false
	});
	expect(useOf(line(hour.slice(0, 20), 1), 'in', 1000).p95).toBe(900);
	expect(useOf(line(hour.slice(0, 15), 1), 'in', 1000).p95).toBe(300);
	// A mean of two minutes does not weigh as much as one of fifteen.
	expect(useOf(line([100, 100, 900], 15, 0, 31), 'in', 1000).p95).toBe(100);
});

test('how long a line was nearly full, in words', () => {
	const points = [...new Array<number>(18).fill(100), 900, 100, null];
	const [up, down] = [useOf(line(points, 15), 'in', 1000), useOf(line([1], 15), 'in', 1000)];
	expect(overWords(up, down)).toBe('80% or more for 15 minutes inbound, in what is known');
	expect(overWords(down, down)).toBe('Never 80% or more');
	// Three of four points are not known, so nobody can say "never".
	const most = useOf(line([null, null, null, 10], 15), 'in', 100);
	expect(overWords(most, down)).toBe('Under 80%, in what is known');
	// The page writes 79.7% as 80%, with the mark of a line that is nearly full.
	expect(useOf(line([79.7], 15), 'in', 100).over).toBe(900);
	const bare = useOf(line([1], 15), 'in', null);
	expect(overWords(bare, bare)).toBe('');
});

test('a circuit has the figures of the page Capacity', () => {
	const u = {
		in: { rate: 1000, p95: 790, peak: 900, minutes_over_80: 42 },
		out: { rate: 0, p95: 5, peak: null, minutes_over_80: null },
		coverage: { status: 'incomplete' }
	} as unknown as Parameters<typeof wayOf>[0];
	expect(wayOf(u, 'in')).toEqual({ p95: 790, peak: 900, over: 2520, gaps: true });
	expect(wayOf(u, 'out')).toMatchObject({ p95: 5, over: null });
	expect(rateOf(u)).toBeNull();
	expect(rateOf({ ...u, out: { ...u.out, rate: 500 } })).toEqual({ in: 1000, out: 500 });
});
