import { expect, test } from 'vitest';
import {
	facts,
	growthWords,
	headline,
	ORDERS,
	overWords,
	pairs,
	seriesFrom,
	worst,
	shareOf,
	type Forecast,
	type Use,
	type Way
} from './use.ts';
import { nearly, outcome, picture } from './trend.ts';
import { hourWords, outside, verdict, type Usual } from './usual.ts';

const way = (p95: number | null, more: Partial<Way> = {}): Way => ({
	rate: 1e9,
	p95,
	peak: p95,
	business_p95: p95,
	average: p95,
	minutes_over_80: p95 === null ? null : 0,
	...more
});
const use = (name: string, up: Way, down: Way, more: object = {}): Use =>
	({
		circuit: { id: 1, name, backup: name.includes('backup'), internet: false },
		site: { kind: 'site', id: name.slice(1, 3), name: name.slice(0, 3) },
		in: up,
		out: down,
		grows: null,
		full_on: null,
		assumptions: [],
		from_counters: true,
		coverage: { status: 'complete', share: 1, lost: 0, silent: [], notes: [] },
		...more
	}) as unknown as Use;

test('the fuller way counts, and a way without a rate or a measure has no share', () => {
	const u = use('S01 main', way(2e8, { rate: 0 }), way(3e8));
	expect(worst(u, (w) => shareOf(w.p95, w))).toEqual({ share: 0.3, dir: 'out' });
	expect(worst(use('S01 main', way(null), way(null)), (w) => shareOf(w.p95, w))).toBeNull();
});

test('the headline never calls a circuit calm that nobody measured', () => {
	const [calm, blind] = [
		use('S01 main', way(1e8), way(1e8)),
		use('S02 main', way(null), way(null))
	];
	expect(headline([], true)).toBe('no circuit');
	expect(headline([calm], true)).toBe('no circuit is nearly full');
	expect(headline([calm], false)).toBe('no circuit is seen nearly full');
	expect(headline([calm, blind], true)).toBe('no circuit is seen nearly full');
	expect(headline([blind], false)).toBe('nobody knows how full the circuits are');
	// The page shows 80% for it, so it is one of them.
	expect(headline([use('S03 main', way(7.96e8), way(0))], true)).toBe('S03 main is 80% full');
	const hot = ['S04', 'S05', 'S06'].map((n) => use(`${n} main`, way(9e8), way(0)));
	expect(headline([...hot, calm], true)).toBe('3 of 4 circuits are nearly full');
});

test('words for growth and for the time over 80%', () => {
	expect(growthWords({ grows: null })).toBe('not known');
	expect(growthWords({ grows: 0.02, steady: true })).toBe('about the same');
	expect(growthWords({ grows: -0.08 })).toBe('−8.0%');
	const part = { coverage: { status: 'incomplete' } };
	expect(overWords(use('S01 main', way(1), way(1)))).toBe('none');
	expect(overWords(use('S01 main', way(1), way(1), part))).toBe('none seen');
	expect(overWords(use('S01 main', way(null), way(null)))).toBe('not known');
	expect(overWords(use('S01 main', way(1), way(1, { minutes_over_80: 42 })))).toBe(
		'42 minutes out'
	);
	const [day, moment] = [way(1, { minutes_over_80: 1440 }), way(1, { minutes_over_80: 5 })];
	expect(overWords(use('S01 main', day, moment))).toBe('24 hours in, 5 minutes out');
});

test('the figures say "not known" where nothing is', () => {
	const to = Date.parse('2026-12-26T15:00:00Z');
	const blind = facts([use('S01 main', way(null), way(null))], to);
	expect(blind.map((f) => f.value)).toEqual([
		'not known',
		'not known',
		'not known',
		'not known',
		'1'
	]);
	const soon = (on: string) =>
		use('S01 main', way(1), way(1), { fills: 'in', grows: 0.1, full_on: on });
	expect(facts([soon('2027-03-25')], to)[1]?.value).toBe('1');
	expect(facts([soon('2027-03-28')], to)[1]?.value).toBe('0');
});

test('minutes that nobody knows are never said to be none', () => {
	const to = Date.parse('2026-12-26T15:00:00Z');
	const long = (...all: Use[]) => facts(all, to)[2]?.value;
	const lost = way(9.7e8, { peak: null, minutes_over_80: null });
	const calm = use('S02 main', way(1), way(1));
	expect(long(use('S01 main', lost, lost))).toBe('not known');
	expect(long(use('S01 main', lost, way(1)))).toBe('not known');
	expect(overWords(use('S01 main', lost, way(1)))).toBe('not known');
	expect(long(calm, use('S01 main', lost, lost))).toBe('none seen');
	expect(long(calm, calm)).toBe('none');
	expect(long(calm, use('S01 main', way(1), way(1), { coverage: { status: 'incomplete' } }))).toBe(
		'none seen'
	);
	expect(long(calm, use('S01 main', lost, way(1, { minutes_over_80: 60 })))).toBe('1 hour');
});

test('noise does not stand above a circuit that grows, and an idle one has its days', () => {
	const noise = use('S01 main', way(1), way(1), { fills: 'in', grows: 1.33, steady: true });
	const more = use('S02 main', way(1), way(1), { fills: 'in', grows: 0.2, steady: false });
	expect(ORDERS.grows?.(noise)).toBe(0);
	expect(ORDERS.grows?.(more)).toBe(0.2);
	expect(ORDERS.grows?.(use('S03 main', way(1), way(1)))).toBeNull();
	const idle = use('S01 backup', way(0), way(0), { fills: 'in', grows: 0, steady: true });
	expect(growthWords(idle)).toBe('about the same');
	expect(facts([idle], 0)[1]?.value).toBe('0');
});

test('main and backup are held side by side, and an unknown part gives no share', () => {
	const main = use('S01 main', way(3e8), way(1e8));
	const backup = use('S01 backup', way(1e8), way(0));
	expect(pairs([main, backup]).map((p) => p.share)).toEqual([0.2]);
	expect(pairs([main, use('S01 backup', way(null), way(0))])[0]?.share).toBeNull();
	expect(pairs([main, use('S02 backup', way(1), way(1))])).toEqual([]);
	const line = use('S01 backup', way(1e8), way(0));
	line.circuit.internet = true;
	expect(pairs([main, line])).toEqual([]);
});

const forecast = (days: Partial<Forecast['in_days']>, rate = 1e9): Forecast =>
	({
		use: use('S01 main', way(5e8, { rate }), way(1e8)),
		info: { from: '2026-12-25T15:00:00Z', to: '2026-12-25T15:45:00Z' },
		start: '2026-12-25T15:00:00Z',
		step: 900,
		in: [1, null, 0],
		out: [2, null, null],
		days: ['2026-12-01', '2026-12-11', '2026-12-21'],
		in_days: {
			busy: [5e8, null, 7e8],
			first: 5e8,
			last: 7e8,
			clear: true,
			over_80_on: null,
			full_on: null,
			...days
		}
	}) as unknown as Forecast;

test('a gap in the points is no zero', () => {
	const s = seriesFrom(forecast({}));
	expect(s.covered).toEqual([1, null, 1]);
	expect(s.time(1) - s.time(0)).toBe(900_000);
});

test('the picture ends after the day on which it is full, and leaves out what is not known', () => {
	const p = picture(forecast({ full_on: '2027-01-20' }), 'in');
	expect(p?.dots).toHaveLength(2);
	expect(new Date(p?.to ?? 0).toISOString().slice(0, 10)).toBe('2027-01-27');
	expect(p?.line?.end).toBeCloseTo(7e8 + 37 * 1e7, -3);
	const far = picture(forecast({ full_on: '2028-06-01' }), 'in');
	expect(far?.full).toBeNull();
	expect(picture(forecast({ first: null, last: null }), 'in')?.line).toBeNull();
});

test('the outcome says a date, or why there is none', () => {
	expect(outcome(forecast({ full_on: '2027-01-20' }), 'in')).toBe('Full on Jan 20, 2027, inbound');
	expect(outcome(forecast({ full_on: '2026-12-21' }), 'in')).toBe('Full already, inbound');
	expect(outcome(forecast({ clear: false }), 'in')).toBe('No clear change, inbound');
	expect(outcome(forecast({ last: 4e8 }), 'in')).toBe('It gets less, inbound');
	expect(outcome(forecast({}), 'in')).toBe('Not full within 2 years, inbound');
	expect(outcome(forecast({ last: null }), 'in')).toBe('No forecast for inbound yet');
	expect(outcome(forecast({}, 0), 'in')).toBe('No date inbound: the rate is not known');
	expect(nearly(forecast({ over_80_on: '2027-01-02' }), 'in')).toBe(
		'A busy hour comes to 80% on Jan 2, 2027.'
	);
});

const usual = (
	value: (number | null)[],
	low: (number | null)[],
	high: (number | null)[],
	sound = value.map(() => true)
): Usual =>
	({
		start: '2026-12-25T15:00:00Z',
		step: 3600,
		value,
		usual: low,
		low,
		high,
		sound,
		weeks: 4
	}) as unknown as Usual;

test('only an hour that can be compared is above or below', () => {
	const u = usual([10, null, 1, 5, 9], [3, 3, 3, 3, null], [7, 7, 7, 7, null]);
	expect(outside(u)).toEqual({ above: 1, below: 1, compared: 3, poor: 0 });
	expect(verdict(u)).toBe(
		'Against the range of the last 4 weeks: above it for 1 hour, and below it for 1 hour, of 3'
	);
	expect(verdict(usual([5], [3], [7]))).toBe('Within the range of the last 4 weeks');
	expect(verdict(usual([5], [null], [null]))).toBe('Nothing to compare with yet');
	expect(hourWords(u, 1, 'bits_per_second')).toMatch(/^no data\. Usual/);
	expect(hourWords(u, 4, 'bits_per_second')).toContain('What is usual is not known');
});

test('less traffic while routers were silent is not below the usual', () => {
	const u = usual([5, 1, 1], [3, 3, 3], [7, 7, 7], [true, false, false]);
	expect(outside(u)).toEqual({ above: 0, below: 0, compared: 1, poor: 2 });
	expect(verdict(u)).toBe(
		'Within the range of the last 4 weeks. 2 hours not compared: routers were silent'
	);
	expect(verdict(usual([1], [3], [7], [false]))).toBe('Not known: routers were silent');
	expect(hourWords(u, 1, 'bits_per_second')).toContain('at least, because routers were silent');
});
