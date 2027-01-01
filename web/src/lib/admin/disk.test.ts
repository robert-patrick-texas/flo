import { expect, test } from 'vitest';
import type { Schema } from '../api/client.ts';
import { diskTiles, limitLine, sizeOf } from './disk.ts';

const GB = 1024 ** 3;
const collector = (change: Partial<Schema['Collector']>): Schema['Collector'] => ({
	...({
		limit_by: 'disk_percent',
		limit_bytes: 900 * GB,
		limit_used: 812 * GB,
		disk_bytes: 1000 * GB,
		record_bytes: 500 * GB,
		summary_bytes: 200 * GB,
		record_days: 6,
		record_days_wanted: 10,
		shortened: [],
		disk_days_left: 4,
		pairs_counted: null,
		pair_bytes: 0,
		pair_days: 0
	} as unknown as Schema['Collector']),
	...change
});
const none = {
	limit_by: null,
	limit_bytes: null,
	limit_used: null,
	disk_bytes: null,
	record_bytes: null,
	summary_bytes: null,
	record_days: null,
	disk_days_left: null,
	pair_bytes: null,
	pair_days: null
};

test('two sizes have one unit where they can', () => {
	expect(sizeOf(812 * GB, 900 * GB)).toBe('812 of 900 GB');
	expect(sizeOf(900 * 1024 ** 2, 1.2 * 1024 * GB)).toBe('900 MB of 1.2 TB');
	expect(sizeOf(0, 900 * GB)).toBe('0 bytes of 900 GB');
});

test('the tiles say how near the limit is, and what takes the space', () => {
	const say = (c: Schema['Collector']) => diskTiles(c).map((t) => [t.value, t.note, t.tone]);
	expect(say(collector({}))).toEqual([
		['812 of 900 GB', 'all on that disk, by retention.disk_percent', undefined],
		['500 GB', '6 of 10 days', undefined],
		['200 GB', undefined, undefined],
		['4 days', 'Then flo removes the oldest data early', undefined]
	]);
	expect(say(collector({ limit_by: 'max_size' }))[0]?.[1]).toBe(
		'the data of flo, by retention.max_size'
	);
	const gone = [{ table: 'Hosts by 5 minutes', before: '2026-12-20T00:00:00Z' }];
	expect(say(collector({ shortened: gone }))[2]).toEqual([
		'200 GB',
		'1 summary shortened',
		undefined
	]);
	expect(say(collector(none)).map((t) => t[0])).toEqual(Array(4).fill('Not known'));
});

test('Host pairs have a tile while there are some, or while they are counted', () => {
	const pairs = (change: Partial<Schema['Collector']>) =>
		diskTiles(collector(change)).find((t) => t.name === 'Host pairs');
	expect(pairs({})).toBeUndefined();
	expect(pairs({ pair_bytes: 40 * GB, pair_days: 9 })).toMatchObject({
		value: '40 GB',
		note: '9 days, still being counted'
	});
	const full = { pair_bytes: 40 * GB, pair_days: 30, pairs_counted: '2026-12-26T14:58:00Z' };
	expect(pairs(full)?.note).toMatch(/^30 days, counted up to .*:58/);
});

test('the line in the graph of the disk is at the limit, or is not there', () => {
	expect(limitLine(collector({}))).toBe(90);
	expect(limitLine(collector({ limit_by: 'max_size' }))).toBeUndefined();
	expect(limitLine(collector(none))).toBeUndefined();
});
