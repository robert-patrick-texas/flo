import { describe, expect, it } from 'vitest';
import type { Schema } from '#lib/api/client.ts';
import type { Answer } from '#lib/ask/ask.ts';
import {
	forExits,
	forServers,
	internetLines,
	largest,
	linesOf,
	notesOf,
	partOfAll,
	sharesOf,
	sideRows,
	type Circuit
} from './internet.ts';

type Row = Schema['Row'];
const key = (id: string, name = id): Schema['Key'] => ({ id, name });
const row = (keys: Schema['Key'][], up: number | null, down: number | null, more = {}): Row => ({
	key: keys,
	in: up,
	out: down,
	...more
});
const answer = (columns: string[], rows: Row[], total: Row, more = {}): Answer =>
	({
		measure: 'bits_per_second',
		columns,
		rows,
		total,
		rest: { count: 0, row: row([], 0, 0) },
		info: {
			step: 900,
			from: '2026-12-26T14:00:00Z',
			to: '2026-12-26T14:30:00Z',
			coverage: { status: 'complete' }
		},
		...more
	}) as unknown as Answer;

describe('the headline', () => {
	const net = answer(
		['far.provider'],
		[row([key('0', 'No provider')], 50, 10), row([key('1301', 'Microsoft 365')], 30, 10)],
		row([], 80, 20)
	);
	it('says the part of the Internet, and never more than all', () => {
		const all = answer([], [], row([], 300, 100));
		expect(partOfAll(net, all)).toBe('25%');
		expect(partOfAll(net, answer([], [], row([], 40, 10)))).toBe('100%');
	});
	it('says nothing where a direction is not known', () => {
		expect(partOfAll(net, answer([], [], row([], 300, null)))).toBeNull();
		expect(partOfAll(net, answer([], [], row([], 0, 0)))).toBeNull();
		expect(partOfAll(undefined, net)).toBeNull();
	});
	it('names the largest provider, and not the addresses on no list', () => {
		expect(largest(net)).toEqual({ name: 'Microsoft 365', share: 0.4 });
	});
});

describe('the shares by site', () => {
	const s01 = key('101', 'S01');
	const s02 = key('102', 'S02');
	const a = answer(
		['near.site', 'far.provider'],
		[
			row([s01, key('1301', 'Microsoft 365')], 60, 0),
			row([s01, key('0', 'No provider')], 20, 20),
			row([s02, key('1301', 'Microsoft 365')], 500, 0),
			row([s02, { id: '', name: 'Other', rest: true }], 0, 500),
			row([{ id: '', name: 'Other', rest: true }, key('1301', 'Microsoft 365')], 9999, 0)
		],
		row([], 1, 1)
	);
	it('are parts of what each site has, with the busiest site first', () => {
		const s = sharesOf(a, 10);
		expect(s.rows.map((r) => [r.name, r.all])).toEqual([
			['S02', 1000],
			['S01', 100]
		]);
		expect(s.cols.map((c) => c.name)).toEqual(['Microsoft 365', 'No provider', 'All others']);
		expect(s.value).toEqual([
			[0.5, 0, 0.5],
			[0.6, 0.4, 0]
		]);
	});
	it('are not known where a part of the site is not', () => {
		const gap = {
			...a,
			rows: [row([s01, key('1301', 'Microsoft 365')], 60, null), ...a.rows.slice(1)]
		};
		expect(sharesOf(gap, 10).value[1]).toEqual([null, null, null]);
	});
});

describe('the circuits to the Internet', () => {
	const circuit = (id: number, site: string, more = {}): Circuit =>
		({
			id,
			name: `C${id}`,
			internet: true,
			interface_id: id,
			rate_in: 1000,
			rate_out: 1000,
			site: { kind: 'site', id: site, name: site },
			...more
		}) as unknown as Circuit;
	it('are those that are marked, at the chosen sites', () => {
		const all = [
			circuit(1, '201'),
			circuit(2, '105'),
			circuit(3, '101', { internet: false }),
			circuit(4, '201', { interface_id: null })
		];
		expect(internetLines(all, []).map((c) => c.id)).toEqual([1, 2]);
		expect(internetLines(all, [{ field: 'site', values: ['105'] }]).map((c) => c.id)).toEqual([2]);
		expect(internetLines(all, [{ field: 'far.site', values: ['105'] }])).toHaveLength(2);
	});
	it('stand by how full they are, and one without a rate comes last', () => {
		const points = (v: number) => ({ points_in: [v, v], points_out: [0, 0] });
		const a = answer(
			['circuit'],
			[
				row([key('1')], 1, 0, points(100)),
				row([key('2')], 1, 0, points(900)),
				row([key('3')], 1, 0, points(5000))
			],
			row([], 1, 1),
			{ points: 2 }
		);
		const all = [
			circuit(1, 'x'),
			circuit(2, 'x'),
			circuit(3, 'x', { rate_in: 0 }),
			circuit(4, 'x')
		];
		const lines = linesOf(a, all);
		expect(lines.map((l) => l.circuit.id)).toEqual([2, 1, 3, 4]);
		expect(lines[3]?.in.p95).toBe(0);
		const partly = {
			...a,
			info: { ...a.info, coverage: { ...a.info.coverage, status: 'incomplete' } }
		};
		expect(linesOf(partly as Answer, all)[3]?.in.p95).toBeNull();
	});
	it('give a mean that the period cuts no more weight than its minutes', () => {
		const first = Date.parse('2026-12-26T14:00:00Z');
		const day = 24 * 4 + 1;
		const points = Array.from({ length: day }, (_, i): number =>
			i === 0 || i === day - 1 ? 9000 : 300
		);
		points[5] = 500;
		const a = answer(
			['circuit'],
			[row([key('1')], 1, 0, { points_in: points, points_out: points.map(() => 0) })],
			row([], 1, 1),
			{
				points: day,
				start: '2026-12-26T14:00:00Z',
				info: {
					step: 900,
					from: new Date(first + 14 * 60_000).toISOString(),
					to: new Date(first + 14 * 60_000 + 86_400_000).toISOString(),
					coverage: { status: 'complete' }
				}
			}
		);
		expect(linesOf(a, [circuit(1, 'x')])[0]?.in).toMatchObject({ p95: 300, peak: 9000 });
	});
});

it('the two sides are never one figure', () => {
	const side = (n: number) =>
		answer(['far.provider'], [row([key('1301', 'Microsoft 365')], n, n)], row([], 2 * n, 2 * n));
	const rows = sideRows({ inside: side(10), outside: { ...side(11), rows: [] } });
	expect(rows.map((r) => [r.name, r.inside?.in, r.outside?.in])).toEqual([
		['Microsoft 365', 10, undefined],
		['Total', 20, 22]
	]);
});

it('only a site or an address chooses a published server', () => {
	const site = { field: 'site', values: ['201'] };
	expect(forServers([site, { field: 'app', values: ['101'] }])).toEqual({
		terms: [site],
		left: true
	});
	expect(forServers([site])).toEqual({ terms: [site], left: false });
});

it('only what chooses a site goes to the exits, and never the far end', () => {
	const kept = [
		{ field: 'near.site', values: ['101'] },
		{ field: 'region', values: ['3'] }
	];
	const left = ['far.site', 'far.provider', 'app', 'src.site'].map((field) => ({
		field,
		values: ['1']
	}));
	expect(forExits([...kept, ...left])).toEqual({ terms: kept, left: true });
});

it('the notes of a complete answer are there too, each once', () => {
	const info = (status: string) =>
		({
			from: '2026-12-26T14:00:00Z',
			to: '2026-12-26T15:00:00Z',
			coverage: { status, lost: 0, silent: [], notes: ['The way is not known.'] }
		}) as unknown as Schema['Info'];
	expect(notesOf(info('complete'))).toEqual(['The way is not known.']);
	expect(notesOf(info('incomplete'))).toEqual(['The way is not known.']);
});
