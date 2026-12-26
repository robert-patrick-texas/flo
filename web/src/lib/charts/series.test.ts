import { expect, test } from 'vitest';
import type { Answer } from '../ask/ask.ts';
import { grid, ranked, seriesOf, short } from './series.ts';

const info = {
	from: '2026-12-26T14:00:00Z',
	to: '2026-12-26T14:03:00Z',
	step: 60
} as Answer['info'];
const key = (id: string, name: string, slot = 0) => ({ id, name, slot });
const row = (k: ReturnType<typeof key>[], v: number, gap = false) => ({
	key: k,
	in: v,
	out: v / 2,
	points_in: gap ? [v, null, v] : [v, v, v],
	points_out: [v / 2, v / 2, v / 2]
});
const answer = (more: Partial<Answer>): Answer => ({
	measure: 'bits_per_second',
	columns: ['app'],
	total: row([], 100),
	rows: [],
	rest: { count: 0, row: row([], 0) },
	points: 3,
	info,
	...more
});

test('each application keeps its color and its place, and the rest joins Other', () => {
	const s = seriesOf(
		answer({
			rows: [
				row([key('1', 'Unclassified')], 40),
				row([key('106', 'Backup', 6)], 30),
				row([key('109', 'A small one')], 5),
				row([key('101', 'Microsoft 365', 1)], 20)
			],
			rest: { count: 3, row: row([], 5) }
		})
	);
	expect(s.bands.map((b) => [b.name, b.slot])).toEqual([
		['Microsoft 365', 1],
		['Backup', 6],
		['Unclassified', 0],
		['Other', 9]
	]);
	expect(s.bands[3]!.mean).toEqual({ in: 10, out: 5 });
	expect(s.bands[3]!.in).toEqual([10, 10, 10]);
});

test('a gap in one part is a gap in the sum, and never a zero', () => {
	const s = seriesOf(
		answer({
			rows: [row([key('109', 'One')], 5), row([key('110', 'Two')], 5, true)],
			total: row([], 10, true)
		})
	);
	expect(s.bands[0]!.in).toEqual([10, null, 10]);
	expect(s.bands[0]!.out).toEqual([5, 5, 5]);
	expect(s.total.in).toEqual([10, null, 10]);
});

test('a series without groups is one plain band', () => {
	const s = seriesOf(answer({ columns: [] }));
	expect(s.bands).toHaveLength(1);
	expect(s.bands[0]!.slot).toBe(-1);
	expect(s.peak).toBeNull();
});

test('a ranking keeps what the API says of before', () => {
	const r = ranked(
		answer({
			rows: [{ ...row([key('106', 'Backup', 6)], 30), before_in: null, before_out: 4 }],
			before: info
		})
	);
	expect(r[0]).toMatchObject({ slot: 6, before: { in: null, out: 4 } });
});

test('a cross becomes a table: applications in their order, the cut rows last', () => {
	const g = grid(
		answer({
			columns: ['far.site', 'app'],
			rows: [
				row([key('201', 'DC1'), key('106', 'Backup', 6)], 2),
				row([key('202', 'DC2'), key('101', 'Microsoft 365', 1)], 8),
				{
					...row([key('', 'Other'), key('106', 'Backup', 6)], 50),
					key: [{ id: '', name: 'Other', rest: true }, key('106', 'Backup', 6)]
				}
			]
		})
	);
	expect(g.cols.map((c) => c.name)).toEqual(['Microsoft 365', 'Backup']);
	expect(g.rows.map((r) => r.name)).toEqual(['DC2', 'DC1', 'Other']);
	expect(g.value).toEqual([
		[12, 0],
		[0, 3],
		[0, 75]
	]);
});

test('short names', () => {
	expect(short('Voice and video')).toBe('Voice');
	expect(short('Unclassified')).toBe('Unclass.');
	expect(short('Backup')).toBe('Backup');
});
