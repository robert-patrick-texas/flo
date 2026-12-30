import { expect, test } from 'vitest';
import type { Answer } from '../ask/ask.ts';
import { setZone } from '../time.ts';
import { cutWords } from './labels.ts';
import { grid, isCut, placeOf, ranked, restOf, restWords, seriesOf, short } from './series.ts';

const info = {
	from: '2026-12-26T14:00:00Z',
	to: '2026-12-26T14:03:00Z',
	step: 60,
	coverage: { status: 'complete' }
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

test('an amount of a step that the period cuts is marked, and a rate is not', () => {
	const cut = {
		start: '2026-12-26T14:00:00Z',
		info: { ...info, from: '2026-12-26T14:02:00Z', to: '2026-12-26T14:12:00Z', step: 300 }
	};
	const bytes = seriesOf(answer({ ...cut, measure: 'bytes' }));
	expect([0, 1, 2].map((i) => isCut(bytes, i))).toEqual([true, false, true]);
	expect([0, 1, 2].map((i) => bytes.inside(i) / 60_000)).toEqual([3, 5, 2]);
	expect(cutWords(bytes)).toBe(
		'First point: 3 minutes of 5 minutes. Last point: 2 minutes of 5 minutes'
	);
	expect(cutWords(bytes, 290)).toBe('First and last point: not full');
	const one = seriesOf(
		answer({ ...cut, info: { ...cut.info, from: cut.start }, measure: 'bytes' })
	);
	expect(cutWords(one, 200)).toBe('Last point: 2 minutes of 5 minutes');
	expect(cutWords(seriesOf(answer(cut)))).toBe('');
	expect(cutWords(seriesOf(answer({ measure: 'bytes' })))).toBe('');
	expect(cutWords(seriesOf(answer({ ...cut, measure: 'bytes', points: 0 })))).toBe('');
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
	expect(short('Unclassified')).toBe('Unclass…');
	expect(short('Backup')).toBe('Backup');
	expect([short('09:00'), short('Wednesday'), short('Holiday')]).toEqual(['09', 'Wed', 'Holiday']);
});

test('a cell that is not known stays not known, and one that is not there is nothing', () => {
	const none = { ...row([key('0', '0'), key('2', 'Tue')], 0), in: null, out: null };
	const g = grid(
		answer({
			columns: ['far.site', 'router'],
			rows: [
				none,
				row([key('0', '0'), key('1', 'Mon')], 30),
				row([key('1', '1'), key('1', 'Mon')], 10)
			]
		})
	);
	expect(g.value).toEqual([
		[45, null],
		[15, 0]
	]);
});

test('an hour is 0 only where the period has it and nothing of the period is missing', () => {
	setZone('America/New_York');
	const cells = (status: string, columns = ['weekday', 'hour']) => {
		const at = (d: string, h: string) => {
			const all = { weekday: key(d, d), hour: key(h, h), app: key(`10${d}`, d) };
			const keys = columns.map((c) => all[c as keyof typeof all]);
			return row(keys, 10);
		};
		// Friday, 22:00, to Saturday, 22:30.
		const [from, to] = ['2026-12-19T03:00:00Z', '2026-12-20T03:30:00Z'];
		const coverage = { status, share: 1, lost: 0, silent: [], notes: [] };
		return grid(
			answer({
				columns,
				info: { ...info, from, to, coverage } as unknown as Answer['info'],
				rows: [at('5', '22'), at('5', '23'), at('6', '1')]
			})
		).value;
	};
	expect(cells('complete')).toEqual([
		[null, 15, 15],
		[15, 0, null]
	]);
	expect(cells('incomplete')).toEqual([
		[null, 15, 15],
		[15, null, null]
	]);
	expect(cells('complete', ['app', 'hour'])).toEqual([
		[0, 15, 15],
		[15, 0, 0]
	]);
	setZone('UTC');
});

test('the points of a series begin where the API says, also when they are not all of one length', () => {
	const at = ['2026-10-31T04:00:00Z', '2026-11-01T04:00:00Z', '2026-11-02T05:00:00Z'];
	const more = { start: at[0]!, starts: at, info: { ...info, step: 86_400 } };
	const s = seriesOf(answer({ ...more, info: { ...more.info, to: '2026-11-02T20:00:00Z' } }));
	const times = [...at, '2026-11-02T20:00:00Z'].map((t) => Date.parse(t));
	expect([0, 1, 2, 3].map(s.time)).toEqual(times);
	expect(times.map((t) => placeOf(s, t))).toEqual([0, 1, 2, 3]);
	expect(placeOf(s, Date.parse('2026-11-01T16:30:00Z'))).toBe(1.5);
	const even = seriesOf(answer({}));
	expect(even.time(3) - even.time(0)).toBe(180_000);
	expect(placeOf(even, even.time(0) + 90_000)).toBe(1.5);
	expect(placeOf(even, even.time(0) - 60_000)).toBe(-1);
});

test('hours and weekdays stand in their own order, whatever their traffic', () => {
	const rows = [14, 2, 9, 10].flatMap((h) =>
		[7, 1].map((d) => row([key(String(d), `day ${d}`), key(String(h), String(h))], h * d))
	);
	const g = grid(answer({ columns: ['weekday', 'hour'], rows }));
	expect(g.cols.map((c) => c.id)).toEqual(['2', '9', '10', '14']);
	expect(g.rows.map((r) => r.id)).toEqual(['1', '7']);
});

test('a direction without data has no average', () => {
	const s = seriesOf(
		answer({
			rows: [{ ...row([key('109', 'One')], 5), out: null }, row([key('110', 'Two')], 5)],
			total: { ...row([], 10), out: null }
		})
	);
	expect(s.bands[0]!.mean).toEqual({ in: 10, out: null });
	expect(s.total.mean).toEqual({ in: 10, out: null });
});

test('different hosts are never added up', () => {
	const hosts = { measure: 'hosts' } as const;
	const s = seriesOf(
		answer({
			...hosts,
			rows: [row([key('106', 'Backup', 6)], 24)],
			total: row([], 24),
			rest: { count: 3, row: row([], 24) }
		})
	);
	expect(s.bands.map((b) => [b.name, b.mean.in])).toEqual([['Different hosts', 24]]);
	const both = answer({
		...hosts,
		columns: ['near.site', 'app'],
		rows: [row([key('101', 'S01'), key('106', 'Backup', 6)], 24)],
		rest: { count: 3, row: row([], 24) }
	});
	expect(grid(both).value).toEqual([[null]]);
	expect(restWords(both)).toBe('3 more, 24 in, 12 out');
	const one = { ...both, rest: { count: 3, row: { ...row([], 24), out: undefined } } };
	expect(restWords(one as never)).toBe('3 more, 24');
});

test('what a ranking cut off keeps its period before, and is not 0 when nobody knows it', () => {
	const rest = { count: 82, row: { ...row([], 100), before_in: 90, before_out: 40 } };
	expect(restOf(answer({ rest, before: info }))).toEqual({
		id: '',
		name: '82 more',
		in: 100,
		out: 50,
		before: { in: 90, out: 40 }
	});
	expect(restWords(answer({ rest }))).toBe('82 more, 150 bps');
	const none = { count: 87, row: { ...row([], 0), in: null, out: null } };
	expect(restWords(answer({ rest: none }))).toBe('87 more, no data');
	expect(restOf(answer({}))).toBeNull();
	expect(restWords(answer({}))).toBeUndefined();
});

test('traffic without a host is said, also when the limit cut off no row', () => {
	const part = {
		columns: ['near.host'],
		rows: [row([key('192.0.2.77', '192.0.2.77')], 50)],
		rest: { count: 0, row: { ...row([], 0), out: 50, points_out: [50, 50, 50] } }
	};
	expect(restOf(answer(part))).toEqual({ id: '', name: 'Other', in: 0, out: 50 });
	expect(restWords(answer(part))).toBe('Other, 50 bps');
	expect(seriesOf(answer(part)).bands.at(-1)).toMatchObject({ key: 'other', out: [50, 50, 50] });
});

test('only applications wear the colors of applications', () => {
	const rows = Array.from({ length: 12 }, (_, i) => row([key(String(101 + i), `S${i}`)], 10));
	const s = seriesOf(answer({ columns: ['near.site'], rows }));
	expect(s.bands.slice(0, -1).every((b) => b.slot < 0)).toBe(true);
	expect(s.bands[0]!.slot).not.toBe(s.bands[1]!.slot);
	expect(s.bands).toHaveLength(10);
	expect(s.bands.at(-1)).toMatchObject({ key: 'other', slot: 9, mean: { in: 30, out: 15 } });
});

test('an answer about one direction says which one it is', () => {
	expect(seriesOf(answer({})).dirs).toEqual(['in', 'out']);
	const one = { ...row([], 5), out: undefined, points_out: undefined };
	expect(seriesOf(answer({ total: one as never })).dirs).toEqual(['in']);
	const none = { ...row([], 5), in: null };
	expect(seriesOf(answer({ total: none })).dirs).toEqual(['in', 'out']);
});
