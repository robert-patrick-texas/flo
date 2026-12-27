import { afterAll, beforeAll, expect, test, vi } from 'vitest';
import type { Schema } from '../api/client.ts';
import type { Answer } from '../ask/ask.ts';
import { fullOf, wayOf, ofCircuits, detailOf } from './circuits.ts';
import { numberOf } from './number.ts';

beforeAll(
	() => void vi.useFakeTimers({ now: Date.parse('2026-12-26T15:00:00Z'), toFake: ['Date'] })
);
afterAll(() => void vi.useRealTimers());

const info = (status = 'complete', share = 1) => ({
	from: '2026-12-26T14:00:00Z',
	to: '2026-12-26T14:03:00Z',
	step: 60,
	coverage: { status, share, silent: [], notes: [], lost: 0 }
});
const answer = (total: object, more: object = {}): Answer =>
	({
		measure: 'bits_per_second',
		columns: [],
		total: { key: [], in: 3e9, out: 1e9, ...total },
		rows: [],
		rest: { count: 0, row: { key: [], in: 0, out: 0 } },
		points: 3,
		info: info(),
		...more
	}) as unknown as Answer;

test('now is the newest point, and not the average', () => {
	const n = numberOf('now', answer({ points_in: [1e9, 2e9, 5e9], points_out: [1e9, 1e9, 1e9] }));
	expect(n.text).toBe('6.00 Gbps');
	expect(n.below).toEqual(['5.00 Gbps in, 1.00 Gbps out', '14:02 to 14:03, on average 4.00 Gbps']);
	expect(n.line).toEqual([2e9, 3e9, 6e9]);
});

test('a number of another day has its day, and an old period is not now', () => {
	const points = { points_in: [1e9, 2e9, 5e9], points_out: [1e9, 1e9, 1e9] };
	const asked = (time: object, day: string): string[] =>
		numberOf('now', {
			...answer(points, { info: { ...info(), from: `${day}T14:00:00Z`, to: `${day}T14:03:00Z` } }),
			asked: { view: 'counted', kind: 'series', time }
		}).below;
	expect(asked({ from: '2026-12-20T14:00:00Z', to: '2026-12-20T14:03:00Z' }, '2026-12-20')).toEqual(
		['Not now: Dec 20, 14:02 to 14:03', 'on average 4.00 Gbps']
	);
	expect(asked({ preset: 'yesterday' }, '2026-12-25')[0]).toBe('Not now: Dec 25, 14:02 to 14:03');
	expect(asked({ last: '1h' }, '2026-12-26')[1]).toBe('14:02 to 14:03, on average 4.00 Gbps');
});

test('the newest point ends with the data, and not after it', () => {
	const points = { points_in: [1e9, 2e9, 5e9], points_out: [1e9, 1e9, 1e9] };
	const cut = { ...info(), to: '2026-12-26T14:12:00Z', step: 300 };
	expect(numberOf('now', answer(points, { info: cut })).below[1]).toMatch(/^14:10 to 14:12,/);
});

test('without a newest point nobody knows how much it is now', () => {
	const n = numberOf('now', answer({ points_in: [1e9, 2e9, null], points_out: [1e9, 1e9, null] }));
	expect(n).toMatchObject({ text: 'no data', known: false });
	expect(n.line?.at(-1)).toBeNull();
});

test('one direction without data is named, and never counted as zero', () => {
	const n = numberOf('now', answer({ points_in: [1, 1, 5e9], points_out: [1, 1, null] }));
	expect(n.text).toBe('5.00 Gbps in only');
});

test('a change is only sure when both periods are complete', () => {
	const total = { before_in: 1.5e9, before_out: 0.5e9 };
	expect(numberOf('whole', answer(total, { before: info() })).change).toEqual({
		text: '↑ 100% from 2.00 Gbps'
	});
	expect(
		numberOf('whole', answer(total, { before: info('incomplete', 0.9) })).change?.unsure
	).toContain('90.0%');
	const gone = answer({ before_in: null, before_out: 1 }, { before: info() });
	expect(numberOf('whole', gone).change?.text).toBe('The change is not known');
	const fresh = answer({ before_in: 0, before_out: 0 }, { before: info() });
	expect(numberOf('whole', fresh).change?.text).toBe('New: nothing before');
	expect(numberOf('whole', answer({})).change).toBeUndefined();
});

test('a count adds what the limit cut off, and says when hosts can be missing', () => {
	const hosts = {
		rows: [{ key: [{ id: 'a', name: 'a' }], in: 1, out: 1 }],
		rest: { count: 2411, row: { key: [], in: 1, out: 1 } }
	};
	expect(numberOf('count', answer({}, hosts))).toMatchObject({
		text: '2,412',
		below: ['in the whole period']
	});
	const part = answer({}, { ...hosts, info: info('incomplete', 0.9) });
	expect(numberOf('count', part).below[0]).toContain('at least');
	expect(numberOf('count', answer({}, { info: info('none', 0) })).text).toBe('no data');
});

test('only a selection that names an end leaves out the hosts at the other one', () => {
	const below = (asked: object): string[] => numberOf('count', answer({}, { asked })).below;
	const by = (field: string, op = 'is'): string[] =>
		below({ selection: [{ field, op, values: ['1'] }] });
	const left = ['in the whole period', 'Not counted: those only at the other end'];
	for (const field of ['far.scope', 'near.group', 'site', 'organization'])
		expect(by(field), field).toEqual(left);
	expect(below({})).toEqual(['in the whole period']);
	for (const field of ['app', 'router', 'group']) expect(by(field), field).toHaveLength(1);
	expect(by('site', 'not')).toHaveLength(1);
	expect(below({ search: 'S01' })[1]).toBe('Those only at the other end can be missing');
});

const way = (more: object = {}) => ({
	rate: 1e9,
	p95: 6e8,
	peak: 9e8,
	business_p95: null,
	average: null,
	minutes_over_80: 0,
	...more
});
const use = (more: object = {}) =>
	({
		circuit: { name: 'S01 main', carrier: 'Example Carrier' },
		site: { name: 'S01' },
		in: way(),
		out: way(),
		from_counters: true,
		coverage: { status: 'complete' },
		...more
	}) as unknown as Schema['CircuitUse'];

test('a circuit is only said to be never full when all of the period was seen', () => {
	expect(fullOf(use())).toBe('Never over 80%');
	expect(fullOf(use({ coverage: { status: 'incomplete' } }))).toBe(
		'Not seen over 80%. Data is missing'
	);
	expect(fullOf(use({ out: way({ p95: null }) }))).toBe('');
	expect(fullOf(use({ out: way({ minutes_over_80: 42 }) }))).toBe('Over 80%: 42 minutes out');
});

test('two ways with different rates are each held against their own', () => {
	const u = use({ out: way({ rate: 5e8, p95: 2.5e8, peak: null }) });
	expect(wayOf(u.in)).toBe('60% of 1.00 Gbps, peak 90%');
	expect(wayOf(u.out)).toBe('50% of 500 Mbps');
	expect(wayOf(way({ rate: 0 }))).toBe('no data');
	expect(detailOf(u)).toBe('Example Carrier, 1.00 Gbps in, 500 Mbps out');
	expect(ofCircuits([use({ in: way({ rate: 0 }) })]).rows[0]!.cells[2]).toBeNull();
});
