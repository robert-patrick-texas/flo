import { expect, test } from 'vitest';
import type { Schema } from '../api/client.ts';
import { ofGrid, ofRanking, shown, toCells } from './numbers.ts';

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
		{ key: [{ id: '102', name: 'S02' }], in: null, out: null }
	],
	before: {},
	rest: { count: 82, row: { key: [], in: 1e6, out: 2e6 } }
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
			'In, before, bits per second',
			'Out, before, bits per second'
		],
		['S01', 'Georgia', 5e6, null, null, 4e6, 0],
		['S02', '', null, null, null, null, null],
		['82 more', '', 1e6, 2e6, 3e6, null, null]
	]);
	expect(n.rows.map((r) => r.href)).toEqual(['/sites/101', '/sites/102', undefined]);
});

test('a cell is shown in words', () => {
	expect(shown(null, undefined)).toBe('no data');
	expect(shown(5e6, { name: 'In', measure: 'bits_per_second' })).toBe('5.00 Mbps');
	expect(shown('S01', undefined)).toBe('S01');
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
