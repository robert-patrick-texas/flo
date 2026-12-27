import { expect, test, vi } from 'vitest';
vi.mock('$app/state', () => ({ page: { url: new URL('http://flo.example.com/'), state: {} } }));
vi.mock('$app/navigation', () => ({ goto: vi.fn() }));

import type { Schema } from '#lib/api/client.ts';
import type { Seen } from '#lib/charts/known.ts';
import type { Choice } from '#lib/state/terms.ts';

const {
	inOrder,
	isAbout,
	isLargest,
	isLit,
	isOther,
	isOwn,
	KINDS,
	larger,
	ofPairs,
	pairsOf,
	shareOf,
	square,
	stepsOf,
	withPair
} = await import('./matrix.ts');

const [SITES, REGIONS, GROUPS] = [KINDS[0]!, KINDS[1]!, KINDS[2]!];
const site = (id: string): Schema['Key'] => ({ id, name: id === '1' ? 'Outside' : `S${id}` });
const REST: Schema['Key'] = { id: '', name: 'Other', rest: true };
type Way = readonly [from: Schema['Key'], to: Schema['Key'], value: number | null];

/** Traffic from one to another. Seen from the field site it is in or out, and a cell takes both. */
function answer(ways: readonly Way[], silent: readonly string[] | null = null, total = 100): Seen {
	const at = (id: string) => ({ kind: 'site', id, name: `S${id}` });
	return {
		measure: 'bytes',
		columns: ['src.site', 'dst.site'],
		total: { key: [], in: total, out: 0 },
		rows: ways.map(([a, b, v]) => ({ key: [a, b], in: v === null ? null : 0, out: v })),
		rest: { count: 0, row: { key: [], in: 0, out: 0 } },
		info: {
			from: '2026-12-26T14:00:00Z',
			to: '2026-12-26T15:00:00Z',
			seconds_in: 3600,
			seconds_out: 3600,
			coverage: {
				status: silent ? 'incomplete' : 'complete',
				share: 0.9,
				lost: 0,
				notes: [],
				silent: (silent ?? []).map((id) => ({ router: at('30' + id), site: at(id), from: '' }))
			}
		}
	} as unknown as Seen;
}
const [A, B, C, OUT] = [site('101'), site('102'), site('103'), site('1')];
const ids = (keys: readonly Schema['Key'][]): string[] => keys.map((k) => k.name);

test('both sides have one order, and one that only receives has a row too', () => {
	const g = square(
		answer([
			[A, B, 50],
			[B, A, 5],
			[C, A, 7]
		]),
		'volume'
	);
	expect(ids(g.rows)).toEqual(['S101', 'S102', 'S103']);
	expect(ids(g.cols)).toEqual(['S101', 'S102', 'S103']);
	expect(g.value).toEqual([
		[0, 50, 0],
		[5, 0, 0],
		[7, 0, 0]
	]);
	const names = square(
		answer([
			[site('20'), site('3'), 9],
			[site('100'), site('3'), 1]
		]),
		'name'
	);
	expect(ids(names.rows)).toEqual(['S3', 'S20', 'S100']);
});

test('where a router was silent, its row has no zero, and nobody knows what a site without a router sent', () => {
	const g = square(
		answer(
			[
				[A, B, 50],
				[B, A, 5],
				[B, C, 1]
			],
			['101']
		),
		'name'
	);
	expect(ids(g.rows)).toEqual(['S101', 'S102', 'S103']);
	expect(g.value).toEqual([
		[null, 50, null],
		[5, 0, 1],
		[null, null, null]
	]);
});

test('one that a limit cut off is not said to have received nothing', () => {
	const g = square(
		answer([
			[A, B, 50],
			[C, B, 9],
			[A, REST, 4]
		]),
		'volume'
	);
	expect(ids(g.cols)).toEqual(['S102', 'Other']);
	expect(ids(g.rows)).toEqual(['S102', 'S101', 'S103']);
});

test('a pair holds both ways, and a way that is not known stays so', () => {
	const a = answer([
		[A, B, 10],
		[B, A, 30],
		[A, OUT, 90],
		[A, A, 70],
		[C, A, 1],
		[A, C, null],
		[REST, A, 500]
	]);
	const g = square(a, 'volume');
	const pairs = pairsOf(SITES, g);
	expect(pairs.map((p) => [p.name, p.in, p.out])).toEqual([
		['S101 – S102', 30, 10],
		['S101 – S103', 1, null]
	]);
	expect(shareOf(pairs[0]!, a)).toBe(0.4);
	expect(shareOf(pairs[1]!, a)).toBeNull();
	expect(shareOf(pairs[0]!, answer([], null, 0))).toBeNull();
	expect(ofPairs(pairs, 'bytes').rows[1]?.cells).toEqual(['S101', 'S103', 1, null]);
});

test('all that is in no region is not one of the two', () => {
	const none: Schema['Key'] = { id: '0', name: 'No region' };
	const g = square(
		answer([
			[A, none, 90],
			[none, A, 80],
			[A, B, 10]
		]),
		'volume'
	);
	expect(pairsOf(REGIONS, g).map((p) => p.name)).toEqual(['S101 – S102']);
	expect(pairsOf(SITES, square(answer([[A, OUT, 90]]), 'volume'))).toEqual([]);
});

test('a larger pair that is left out is named', () => {
	const say = (...ways: Way[]): string => {
		const a = answer(ways, null, 200);
		return larger(SITES, a, square(a, 'volume'));
	};
	expect(say([A, B, 10], [A, OUT, 60], [OUT, A, 30])).toBe(
		'Larger, but not between two sites: S101 and Outside, with 45%.'
	);
	expect(say([A, B, 10], [A, OUT, 5], [A, A, 90], [A, REST, 90])).toBe('');
	expect(say([A, B, 10], [A, OUT, 60], [OUT, A, null])).toContain('with 60 bytes out only.');
	expect(say()).toBe('');
});

test('a pair is the largest only when none that the limit cut can be larger', () => {
	const largest = (...ways: Way[]): boolean => {
		const g = square(answer(ways), 'volume');
		return isLargest(g, pairsOf(SITES, g));
	};
	const pair: Way[] = [
		[A, B, 60],
		[B, A, 40]
	];
	expect(largest(...pair, [A, C, 5])).toBe(true);
	expect(largest(...pair, [REST, REST, 50])).toBe(true);
	// Two that were cut can have all of this with each other, and one of them with S101.
	expect(largest(...pair, [REST, REST, 238])).toBe(false);
	expect(largest(...pair, [A, REST, 60], [REST, A, 60])).toBe(false);
	// S103 is in the rows alone: what it got is in the rest.
	expect(largest(...pair, [C, A, 30], [A, REST, 30])).toBe(true);
	expect(largest(...pair, [C, A, 90], [A, REST, 30])).toBe(false);
	expect(isLargest(square(answer([]), 'volume'), [])).toBe(true);
});

test('the near end of a pair is the one that the rest of the selection makes near', () => {
	const row = (from: Schema['Key'], to: Schema['Key'], got: number, out: number) => ({
		key: [from, to],
		in: got,
		out
	});
	const a = { ...answer([]), asked: { view: 'counted' as const } } as Seen;
	// S102 is near: what it sent is out, and what S101 sent is in.
	a.rows = [row(A, B, 30, 0), row(B, A, 0, 10), row(C, C, 0, 99)];
	expect(inOrder(a, true, '101', '102')).toEqual(['102', '101']);
	expect(inOrder(a, true, '102', '101')).toEqual(['102', '101']);
	expect(inOrder(a, false, '101', '102')).toEqual(['101', '102']);
	expect(inOrder(a, true, '103', '103')).toEqual(['103', '103']);
	// In and out of a router do not say which end is near.
	expect(inOrder({ ...a, asked: { view: 'interface' } }, true, '101', '102')).toEqual([
		'101',
		'102'
	]);
	expect(isOther(100, 100.5)).toBe(false);
	expect(isOther(0, 5)).toBe(true);
	expect(isOther(null, 5)).toBe(false);
});

test('a click chooses both ends, and the same again takes them away', () => {
	const other: Choice = { term: { field: 'app', op: 'is', values: ['106'] } };
	const one = withPair(
		[other, { term: { field: 'far.site', values: ['7'] } }],
		SITES,
		'101',
		'201'
	);
	expect(one.map((c) => [c.term.field, ...c.term.values])).toEqual([
		['app', '106'],
		['site', '101'],
		['far.site', '201']
	]);
	expect(withPair(one, SITES, '101', '201')).toEqual([other]);
	expect(withPair(one, SITES, '201', '101')).toHaveLength(3);
	const inside = withPair([other], SITES, '101', '101');
	expect(inside.map((c) => c.term.field)).toEqual(['app', 'near.site', 'far.site']);
	expect(withPair(inside, SITES, '101', '101')).toEqual([other]);
	// A group without an end is about the far one.
	expect(withPair([], GROUPS, '100', '103').map((c) => c.term.field)).toEqual([
		'near.group',
		'group'
	]);
	expect(isOwn(SITES, { field: 'site', op: 'not', values: ['101'] })).toBe(false);
	expect(isOwn(SITES, { field: 'src.site', values: ['101'] })).toBe(true);
});

test('a chosen pair lights both of its cells, and one end its row and its column', () => {
	const pair = isLit(['101'], ['201']);
	expect([pair('101', '201'), pair('201', '101'), pair('101', '101'), pair('101', '102')]).toEqual([
		true,
		true,
		false,
		false
	]);
	const one = isLit(['101'], []);
	expect([one('101', '7'), one('7', '101'), one('7', '8')]).toEqual([true, true, false]);
	expect(isLit([], [])('7', '8')).toBe(true);
});

test('colors go over the whole table, or over each row', () => {
	const g = square(
		answer([
			[A, B, 1000],
			[A, C, 10],
			[B, A, 4],
			[B, C, 1]
		]),
		'name'
	);
	const steps = (byRow: boolean) => [stepsOf(g, byRow).step(0, 1), stepsOf(g, byRow).step(1, 0)];
	expect(steps(false)).toEqual([9, 3]);
	expect(steps(true)).toEqual([9, 9]);
});

test('a hundred sites with everyone are worked out in time', () => {
	const all = Array.from({ length: 100 }, (_, i) => site(String(i + 101)));
	const begin = performance.now();
	const g = square(
		answer(all.flatMap((a) => all.map((b): Way => [a, b, 1 + Number(a.id) * Number(b.id)]))),
		'volume'
	);
	expect(g.value.flat()).toHaveLength(10_000);
	expect(pairsOf(SITES, g)).toHaveLength(4950);
	expect(performance.now() - begin).toBeLessThan(1000);
});

test('with one site chosen, the pairs are those of it', () => {
	const a = answer([
		[A, B, 50],
		[C, B, 20],
		[A, OUT, 90],
		[C, OUT, 60]
	]);
	const g = square(a, 'volume');
	const of = (...terms: { field: string; values: string[] }[]) =>
		pairsOf(SITES, g)
			.filter(isAbout(SITES, terms))
			.map((p) => p.name);
	const [near, far] = [
		{ field: 'site', values: ['103'] },
		{ field: 'far.site', values: ['102'] }
	];
	expect(of()).toHaveLength(2);
	expect(of(near)).toEqual([expect.stringMatching(/S103/)]);
	expect(of(far)).toHaveLength(2);
	expect(of(near, far)).toHaveLength(2);
	expect(larger(SITES, a, g)).toContain('S101');
	expect(larger(SITES, a, g, isAbout(SITES, [near]))).toContain('S103');
});

test('with little missing, a pair that nobody saw is none seen, and that of a silent site is not known', () => {
	const seen = answer(
		[
			[A, B, 50],
			[B, A, 5],
			[A, C, 7]
		],
		['102']
	);
	seen.info.coverage.share = 0.999;
	expect(square(seen, 'name').value).toEqual([
		[0, 50, 7],
		[5, null, null],
		// Nothing says that a router counts what the third one sends.
		[undefined, undefined, undefined]
	]);
	// With more missing, a hatch says so.
	seen.info.coverage.share = 0.9;
	expect(square(seen, 'name').value.flat()).not.toContain(undefined);
});
