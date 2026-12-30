import { expect, test } from 'vitest';
import { setZone } from '../time.ts';
import { chosen, gapSpot, headSpot, namesOf, peakSpot, saying } from './labels.ts';
import { seriesOf, type Band, type Series } from './series.ts';
import { meet, sides, type Box } from './stack.ts';

const n = 200;
const flat = (v: number) => new Array<number>(n).fill(v);
const band = (key: string, name: string, v: number): Band => ({
	key,
	name,
	short: name.slice(0, 4),
	slot: 1,
	in: flat(v),
	out: flat(1),
	mean: { in: v, out: 1 }
});
const bands = [band('a', 'Backup', 50e6), band('b', 'Tiny', 0.2e6)];
const frame = { x: (i: number) => 40 + i * 4, x0: 40, x1: 40 + 199 * 4, size: 1, n, most: 22 };
const all = sides(bands, n, 'both', false, 24, 350, 8);
const series = (at: number): Series => ({
	time: (i) => i * 60_000,
	step: 60_000,
	inside: () => 60_000,
	n,
	measure: 'bits_per_second',
	bands,
	dirs: ['in', 'out'],
	total: band('total', 'Total', 50.2e6),
	covered: flat(1),
	peak: { at: at * 60_000, dir: 'in', value: 50.2e6 }
});

test('a name is as large as its band allows, and a thin band has none', () => {
	const names = namesOf(bands, all[0]!, frame, []);
	expect(names.map((p) => [p.word, p.px])).toEqual([['Backup', 22]]);
});

test('a name of wide letters is smaller, so that it stays in its band', () => {
	const px = (name: string): number =>
		namesOf([{ ...bands[0]!, name, short: name }, bands[1]!], all[0]!, frame, [])[0]?.px ?? 0;
	expect(px('W'.repeat(50))).toBeLessThan(px('l'.repeat(50)));
	expect(50 * 0.93 * px('W'.repeat(50))).toBeLessThan(frame.x1 - frame.x0);
});

test('the words of the peak stay on the chart', () => {
	expect(peakSpot(series(10), all, frame)).toMatchObject({
		left: false,
		text: '50.2 Mbps at 00:10'
	});
	expect(peakSpot(series(195), all, frame)!.left).toBe(true);
	expect(peakSpot({ ...series(10), peak: null }, all, frame)).toBeNull();
	expect(peakSpot(series(900), all, frame)).toBeNull();
});

test('a name gives way to the peak', () => {
	const free = namesOf(bands, all[0]!, frame, [])[0]!;
	const keep = { x0: free.x - 60, x1: free.x + 60, y0: free.y - 200, y1: free.y + 200 };
	expect(namesOf(bands, all[0]!, frame, [keep])).toEqual([]);
});

test('the name of a direction stands at the right when the peak is at its left', () => {
	const [up, down] = all;
	expect(headSpot(up!, '↑ Inbound', frame, null)).toMatchObject({
		anchor: 'start',
		x: frame.x0 + 8
	});
	const peak = headSpot(up!, '↑ Inbound', frame, null).box;
	const moved = headSpot(up!, '↑ Inbound', frame, peak);
	expect(moved).toMatchObject({ anchor: 'end', x: frame.x1 - 8 });
	expect(meet(moved.box, peak)).toBe(false);
	expect(headSpot(down!, '↓ Outbound', frame, peak).anchor).toBe('start');
	// The dot is wider than its point.
	const { x, box } = peakSpot(series(10), all, frame)!;
	expect(box.x0).toBeLessThan(x - 3);
});

test('the words of a gap stand beside it, and not on the peak', () => {
	const gap = { ...all[0]!, gaps: [[100, 110]] as const };
	const left = gapSpot(gap as never, 'no data', frame, [])!;
	expect(left.anchor).toBe('end');
	const keep = { x0: left.x - 40, x1: left.x, y0: 0, y1: 60 };
	expect(meet(keep, { x0: left.x - 50, x1: left.x, y0: 24, y1: 40 })).toBe(true);
	expect(gapSpot(gap as never, 'no data', frame, [keep])!.anchor).toBe('start');
	expect(gapSpot({ ...all[0]!, gaps: [] }, 'no data', frame, [])).toBeNull();
});

test('the words of a gap near an edge stand clear of the name of the direction', () => {
	const words = 'No data from s03-wan-r01';
	const [, down] = all;
	const left = headSpot(down!, '↓ Outbound', frame, null).box;
	const right = headSpot(down!, '↓ Outbound', frame, left).box;
	for (let a = 1; a < 60; a++) {
		// The same distance from the left edge, and from the right one, where the name stands when the peak is at its left.
		const near = { ...down!, gaps: [[a, a + 4]] as const };
		const far = { ...down!, gaps: [[n - 5 - a, n - 1 - a]] as const };
		const after = gapSpot(near as never, words, frame, [], left);
		const before = gapSpot(far as never, words, frame, [], right);
		expect(after, `a gap at ${a}`).not.toBeNull();
		expect(before, `a gap at ${a} from the end`).not.toBeNull();
		expect(after!.box.x0 - left.x1).toBeGreaterThanOrEqual(8);
		expect(right.x0 - before!.box.x1).toBeGreaterThanOrEqual(8);
	}
	// They do not go past the peak: there they would be too far from their gap.
	const near = { ...down!, gaps: [[12, 16]] as const };
	const peak = { x0: left.x1 + 20, x1: left.x1 + 120, y0: left.y0, y1: left.y1 };
	expect(gapSpot(near as never, words, frame, [peak], left)).toBeNull();
});

test('the longest gap with room has the words', () => {
	const of = (gaps: readonly (readonly [number, number])[], keep: readonly Box[] = []) =>
		gapSpot({ ...all[0]!, gaps } as never, 'No data', frame, keep);
	const [short, long, late] = [
		[60, 62],
		[100, 120],
		[150, 155]
	] as const;
	expect(of([short, long, late])).toEqual(of([long]));
	// The peak takes the place on both sides of the longest one, and then on both sides of the next.
	const peak = (a: number, b: number): Box => ({ x0: frame.x(a), x1: frame.x(b), y0: 0, y1: 60 });
	expect(of([long], [peak(90, 130)])).toBeNull();
	expect(of([short, long, late], [peak(90, 130)])).toEqual(of([late]));
	expect(of([short, long, late], [peak(90, 165)])).toEqual(of([short]));
	// Of two that are as long, the first.
	expect(of([[20, 25], late])).toEqual(of([[20, 25]]));
});

test('the words of a gap go where they cover no band', () => {
	const rise = Array.from({ length: n }, (_, i) => (i < 100 ? 50e6 : 5e6));
	const one = {
		...band('a', 'Backup', 50e6),
		in: rise.map((v, i) => (i > 99 && i < 111 ? null : v))
	};
	const [up] = sides([one], n, 'both', true, 24, 350, 8);
	expect(gapSpot(up!, 'no data', frame, [])!.anchor).toBe('start');
	const [down] = sides([{ ...one, in: one.in.toReversed() }], n, 'both', true, 24, 350, 8);
	expect(gapSpot(down!, 'no data', frame, [])!.anchor).toBe('end');
});

test('a point is said in words, and a gap is no number', () => {
	const s = { ...series(10), total: { ...series(10).total, in: [null, ...flat(1)] } };
	expect(saying(s, all, null, null)).toBe('Average of the period');
	expect(saying({ ...s, measure: 'bytes' }, all, null, null)).toBe('The whole period');
	expect(saying(s, all, 0, null)).toBe('Thu, Jan 1, 00:00: no data in, 1 bps out');
	expect(saying(s, all, 30, 10)).toBe('Jan 1, 1970, 00:10 to 00:31 chosen. Enter shows it.');
	// Three points are too few to draw: it says what Enter will show.
	expect(saying(s, all, 12, 10)).toBe('Jan 1, 1970, 00:06 to 00:16 chosen. Enter shows it.');
});

test('the dot of the peak stands on the point that holds it', () => {
	const late = {
		...series(10),
		peak: { at: 10 * 60_000 + 50_000, dir: 'in' as const, value: 50.2e6 }
	};
	expect(peakSpot(late, all, frame)!.x).toBe(frame.x(10));
});

/** A series by the day in New York, whose days begin at these hours of UTC. */
const daily = (days: readonly string[], end: string, peak: string): Series => {
	const points = days.map(() => 5e6);
	return seriesOf({
		measure: 'bits_per_second',
		columns: [],
		rows: [],
		rest: { count: 0, row: {} },
		points: days.length,
		start: days[0],
		starts: days,
		info: { step: 86_400, from: days[0], to: end },
		peak: { at: peak, direction: 'in', value: 5e6 },
		total: { in: 5e6, out: 5e6, points_in: points, points_out: points }
	} as never);
};

test('after a change of the clocks a day is still that day: what is said, chosen and marked', () => {
	setZone('America/New_York');
	const autumn = ['10-31T04', '11-01T04', '11-02T05', '11-03T05'].map((t) => `2026-${t}:00:00Z`);
	const back = daily(autumn, '2026-11-04T05:00:00Z', autumn[2]!);
	expect(saying(back, [], 2, null)).toMatch(/^Mon, Nov 2, 00:00/);
	const day = (i: number) => {
		const part = chosen(back, i, i);
		return [part.from, part.to].map((t) => new Date(t).toISOString().slice(0, 13));
	};
	expect(day(1)).toEqual(['2026-11-01T04', '2026-11-02T05']);
	expect(day(3)).toEqual(['2026-11-03T05', '2026-11-04T05']);
	const spring = ['03-07T05', '03-08T05', '03-09T04', '03-10T04'].map((t) => `2026-${t}:00:00Z`);
	const ahead = daily(spring, '2026-03-11T04:00:00Z', spring[3]!);
	expect(peakSpot(ahead, sides(ahead.bands, 4, 'both', false, 24, 350, 8), frame)).toMatchObject({
		x: frame.x(3),
		text: '5.00 Mbps at Mar 10, 00:00'
	});
	setZone('UTC');
});
