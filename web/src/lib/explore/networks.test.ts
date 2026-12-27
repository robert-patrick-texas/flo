import { expect, test, vi } from 'vitest';
vi.mock('$app/state', () => ({ page: { url: new URL('http://flo.example.com/'), state: {} } }));
vi.mock('$app/navigation', () => ({ goto: vi.fn() }));

import type { Schema } from '../api/client.ts';
import type { Answer } from '../ask/ask.ts';
import { grid } from '../charts/series.ts';

const { byNetwork, cut, endOf, outsideOf, split } = await import('./networks.ts');
const { placesOf, stayed } = await import('./where.ts');
const { page } = await import('$app/state');

type Key = Schema['Key'];
const app = (id: string, slot = 0): Key => ({ id, name: `app ${id}`, slot });
const site = (id: string): Key => ({ id, name: id === '1' ? 'Outside' : `S${id}` });
const provider = (id: string): Key => ({ id, name: id === '0' ? 'No provider' : `P${id}` });
const REST: Key = { id: '', name: 'Rest', rest: true };
const row = (key: Key[], v: number | null) => ({ key, in: v, out: v === null ? null : 0 });
const info = {
	from: '2026-12-26T14:00:00Z',
	to: '2026-12-26T15:00:00Z',
	coverage: { status: 'complete' }
} as Schema['Info'];
const answerOf = (columns: string[], rows: Schema['Row'][], rest = 0): Answer => ({
	measure: 'bytes',
	columns,
	info,
	rows,
	total: row([], 0),
	rest: { count: rest > 0 ? 1 : 0, row: row([], rest) }
});
const totalOf = (a: Answer): number => {
	const g = grid(a);
	return g.value.flat().reduce<number>((s, v) => s + (v ?? 0), 0);
};

const places = answerOf(
	['app', 'far.site'],
	[
		row([app('101'), site('105')], 500),
		row([app('101'), site('1')], 300),
		row([app('102'), site('1')], 40),
		row([app('102'), REST], 7)
	]
);
const outside = answerOf(
	['app', 'far.provider'],
	[
		row([app('101'), provider('1301')], 250),
		row([app('101'), provider('0')], 50),
		row([app('102'), provider('1301')], 30),
		row([app('102'), REST], 10)
	]
);

test('the providers take the place of Outside, and the sum stays', () => {
	const g = grid(split(places, outside));
	expect(g.cols.map((c) => [c.id, c.name])).toEqual([
		['far.site:105', 'S105'],
		['far.provider:1301', 'P1301'],
		['far.provider:0', 'Other Internet'],
		['', 'All others']
	]);
	expect(totalOf(split(places, outside))).toBe(totalOf(places));
	expect(endOf('far.provider:1301')).toEqual({ field: 'far.provider', id: '1301' });
});

test('where the row Outside was cut off, its providers are not added to it', () => {
	const without = answerOf(['app', 'far.site'], [row([app('101'), REST], 900)]);
	expect(totalOf(split(without, outside))).toBe(900);
});

test('an application that one answer cut is never shown with a part of its traffic', () => {
	const some = answerOf(
		['app', 'far.site'],
		[
			row([app('101'), site('105')], 500),
			row([app('101'), site('1')], 300),
			row([REST, site('1')], 40)
		]
	);
	const g = grid(split(some, outside));
	expect(g.rows.map((r) => r.id)).toEqual(['101', '']);
	expect(totalOf(split(some, outside))).toBe(totalOf(some));
});

test('a part that is not known stays not known', () => {
	const holes = answerOf(['app', 'far.provider'], [row([app('101'), provider('1301')], null)]);
	const g = grid(split(places, holes));
	const at = g.cols.findIndex((c) => c.id === 'far.provider:1301');
	expect(g.value[0]?.[at]).toBeNull();
});

test('a cut joins the smallest values and keeps the sum', () => {
	const few = cut(split(places, outside), 1, 1);
	expect(grid(few).cols.map((c) => c.name)).toEqual(['S105', 'All others']);
	expect(totalOf(few)).toBe(totalOf(places));
});

test('where the other end is: four kinds, and what has no place is said apart', () => {
	const ranking = split(
		answerOf(
			['far.site'],
			[row([site('105')], 500), row([site('101')], 20), row([site('1')], 340), row([site('2')], 5)],
			3
		),
		answerOf(['far.provider'], [row([provider('1301')], 280), row([provider('0')], 60)])
	);
	const kinds = new Map([
		['105', 'data-center' as const],
		['101', 'field' as const]
	]);
	expect(placesOf(ranking, kinds).map((p) => [p.id, p.value])).toEqual([
		['center', 500],
		['cloud', 280],
		['internet', 60],
		['site', 20],
		['nowhere', 8]
	]);
	// No name says "other": the site itself is among them.
	expect(placesOf(ranking, kinds).find((p) => p.id === 'site')?.name).toBe('Field sites');
	// The clouds are on the Internet too, so the rest of it has the name that the other charts give it.
	expect(placesOf(ranking, kinds).find((p) => p.id === 'internet')?.name).toBe('Other Internet');
	expect(stayed(ranking, '101')).toBe(20);
	expect(stayed(ranking, '102')).toBeNull();
});

test('the chart of networks keeps all of them after a click, and the second question is about the same flows', () => {
	page.url = new URL('http://flo.example.com/?is=far.provider:1301&is=site:101&is=app:106');
	const q = byNetwork({ kind: 'cross', group_by: ['app', 'far.site'] }, 'app');
	expect(q.selection).toEqual([{ field: 'site', op: 'is', values: ['101'] }]);
	expect(outsideOf(q)).toMatchObject({
		group_by: ['app', 'far.provider'],
		selection: [
			{ field: 'site', op: 'is', values: ['101'] },
			{ field: 'far.site', op: 'is', values: ['1'] }
		]
	});
});
