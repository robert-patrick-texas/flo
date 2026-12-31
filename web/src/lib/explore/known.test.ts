/** Where Explore must not say more than it knows. */
import { expect, test, vi } from 'vitest';
vi.mock('$app/state', () => ({ page: { url: new URL('http://flo.example.com/'), state: {} } }));
vi.mock('$app/navigation', () => ({ goto: vi.fn() }));

import type { Schema } from '../api/client.ts';
import { distinct } from './distinct.ts';

const { overlap } = await import('./compare.ts');
const { FIELDS } = await import('./fields.ts');
const { STACKED } = await import('../entity/byserver.ts');
const { reachOf } = await import('./reach.ts');
const { open } = await import('./records.ts');
const { page } = await import('$app/state');
const { goto } = await import('$app/navigation');

const is = (field: string, ...values: string[]) => ({ field, op: 'is' as const, values });
const went = (): string => decodeURIComponent(String(vi.mocked(goto).mock.lastCall?.[0]));

test('two periods that share hours are not two', () => {
	expect(overlap({ from: 0, to: 10 }, { from: 5, to: 15 })).toBe(true);
	expect(overlap({ from: 10, to: 20 }, { from: 0, to: 10 })).toBe(false);
	expect(overlap({ from: 10, to: 20 }, null)).toBe(false);
});

test('a chart from the routers of the data centers shows every record, because no list has theirs alone', async () => {
	const question = {
		view: 'interface',
		kind: 'cross',
		group_by: ['near.site', 'data_center'],
		selection: [],
		time: { last: '1h' }
	} as Schema['Query'];
	page.url = new URL('http://flo.example.com/explore/sankey?is=site:101');
	await open({ title: 'x', question });
	expect(went()).toBe('/explore/records?is=site:101&t=1h&view=all');
	await open({ title: 'x', question: { ...question, selection: [is('router', '301')] } });
	expect(went()).toContain('view=interface');
});

test('a row that comes again on the next page is there once', () => {
	expect(distinct(['a1', 'b1', 'b2', 'c1'], (r) => r.slice(0, 1))).toEqual(['a1', 'b1', 'c1']);
});

test('a panel says what the headline does not: a later start, and what else is missing', () => {
	const info = (from: string, ...notes: string[]): Schema['Info'] =>
		({
			from,
			to: '2026-12-26T14:00:00Z',
			coverage: { status: notes.length > 0 ? 'incomplete' : 'complete', silent: [], lost: 0, notes }
		}) as unknown as Schema['Info'];
	const headline = info('2026-12-25T00:00:00Z', 'S14 was silent.');
	expect(reachOf(info('2026-12-26T01:00:00Z', 'S14 was silent.', 'Kept since.'), headline)).toEqual(
		{
			since: 'Only from Dec 26, 01:00 on',
			lines: ['Kept since.']
		}
	);
	expect(reachOf(info('2026-12-25T00:30:00Z', 'S14 was silent.'), headline)).toEqual({
		since: '',
		lines: []
	});
	expect(reachOf(info('2026-12-26T01:00:00Z', 'Kept since.'), undefined)).toEqual({
		since: '',
		lines: ['Kept since.']
	});
});

test('tags are not in a stack, because a flow can have several', () => {
	expect(FIELDS.some((f) => f.id === 'tag')).toBe(true);
	expect(STACKED.some((f) => f.id === 'tag')).toBe(false);
});
