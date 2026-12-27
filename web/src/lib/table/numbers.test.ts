import { expect, test } from 'vitest';
import type { Schema } from '../api/client.ts';
import { seriesOf } from '../charts/series.ts';
import { setZone } from '../time.ts';
import { ofGrid, ofRanking, ofSeries, shown, toCells } from './numbers.ts';
import { sorted } from './sort.ts';

const answer = {
	measure: 'bits_per_second',
	columns: ['near.site'],
	rows: [
		{
			key: [{ id: '101', name: 'S01', detail: 'Georgia' }],
			in: 5e6,
			out: null,
			before_in: 4e6,
			before_out: 0
		},
		{ key: [{ id: '102', name: 'S02' }], in: null, out: null },
		{ key: [{ id: '103', name: 'S03' }], in: 1e6, out: 2e6, before_in: 2e6, before_out: 2e6 },
		{ key: [{ id: '104', name: 'S04' }], in: 1e6, out: 0, before_in: 0, before_out: 0 }
	],
	before: {},
	rest: { count: 82, row: { key: [], in: 1e6, out: 2e6, before_in: 9e5, before_out: null } }
} as unknown as Schema['Answer'];

test('a ranking as numbers: no data is never 0, and what was cut stands last', () => {
	const n = ofRanking(answer, 'Site');
	expect(toCells(n)).toEqual([
		[
			'Site',
			'Detail',
			'In, bits per second',
			'Out, bits per second',
			'Both, bits per second',
			'Change, bits per second',
			'Percent',
			'In, before, bits per second',
			'Out, before, bits per second'
		],
		['S01', 'Georgia', 5e6, null, null, null, null, 4e6, 0],
		['S02', '', null, null, null, null, null, null, null],
		['S03', '', 1e6, 2e6, 3e6, -1e6, -25, 2e6, 2e6],
		['S04', '', 1e6, 0, 1e6, 1e6, 'new', 0, 0],
		['82 more', '', 1e6, 2e6, 3e6, null, null, 9e5, null]
	]);
	expect(n.rows.map((r) => r.href)).toEqual([
		'/sites/101',
		'/sites/102',
		'/sites/103',
		'/sites/104',
		undefined
	]);
});

test('a cell is shown in words', () => {
	expect(shown(null, undefined)).toBe('no data');
	expect(shown(5e6, { name: 'In', measure: 'bits_per_second' })).toBe('5.00 Mbps');
	expect(shown('S01', undefined)).toBe('S01');
	const change = { name: 'Change', change: true } as const;
	expect(shown(-1e6, { ...change, measure: 'bits_per_second' })).toBe('−1.00 Mbps');
	expect([0.326, -0.04, Infinity].map((v) => shown(v, change))).toEqual(['+33%', '−4.0%', 'new']);
});

test('a cross keeps its columns', () => {
	const key = (name: string) => ({ id: name, name });
	const n = ofGrid(
		{ rows: [key('DC1')], cols: [key('Backup'), key('Web')], value: [[1, null]] },
		'Other end'
	);
	expect(toCells(n)[1]).toEqual(['DC1', 1, null]);
});

test('a direction that nobody asked for has no column', () => {
	const row = { key: [{ id: '101', name: 'S01' }], in: 5, out: undefined };
	const n = ofRanking(
		{ ...answer, rows: [row], rest: { count: 0, row }, before: undefined } as never,
		'Site'
	);
	expect(n.columns.map((c) => c.name)).toEqual(['Site', 'In']);
});

test('different hosts in and out have no sum', () => {
	const n = ofRanking({ ...answer, measure: 'hosts', before: undefined } as never, 'Site');
	expect(n.columns.map((c) => c.name)).toEqual(['Site', 'Detail', 'In', 'Out']);
});

const night = (total: object, more: object = {}) =>
	seriesOf({
		measure: 'bits_per_second',
		columns: [],
		rows: [],
		rest: { count: 0, row: {} },
		points: 3,
		start: '2026-11-01T05:30:00Z',
		info: { step: 3600 },
		total,
		...more
	} as never);

test('the times of a chart sort as times, and are UTC in the file', () => {
	setZone('America/New_York');
	const n = ofSeries(night({ in: 1, out: 2, points_in: [1, 2, 3], points_out: [1, 2, 3] }));
	expect(toCells(n).map((r) => r[0])).toEqual([
		'Time',
		'2026-11-01T05:30:00Z',
		'2026-11-01T06:30:00Z',
		'2026-11-01T07:30:00Z'
	]);
	expect(shown(n.rows[1]!.cells[0], n.columns[0])).toMatch(/01:30 EST$/);
	expect(sorted(n.rows, (r) => r.cells[0], true).map((r) => r.cells[1])).toEqual([3, 2, 1]);
	setZone('UTC');
});

test('the days of a table begin at midnight after a change of the clocks', () => {
	setZone('America/New_York');
	const starts = ['2026-11-01T04:00:00Z', '2026-11-02T05:00:00Z', '2026-11-03T05:00:00Z'];
	const total = { in: 1, points_in: [1, 2, 3] };
	const info = { step: 86_400, to: '2026-11-04T05:00:00Z' };
	const n = ofSeries(night(total, { start: starts[0], starts, info }));
	expect(toCells(n).map((r) => r[0])).toEqual([
		'Time',
		'2026-11-01T04:00:00Z',
		'2026-11-02T05:00:00Z',
		'2026-11-03T05:00:00Z'
	]);
	setZone('UTC');
});

test('a time chart about one direction has no column for the other', () => {
	const n = ofSeries(night({ in: 1, points_in: [1, null, 3] }));
	expect(n.columns.map((c) => c.name)).toEqual(['Time', 'All traffic, in']);
	expect(n.rows[1]!.cells[1]).toBeNull();
});
