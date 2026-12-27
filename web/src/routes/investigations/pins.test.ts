import { expect, test } from 'vitest';
import type { Schema } from '#lib/api/client.ts';
import {
	captionOf,
	changeOf,
	chartsOf,
	exact,
	focusOf,
	lookOfPin,
	looksOf,
	moved,
	pageOf,
	partsOf,
	periodOf,
	sketchOf,
	tableOf,
	type Investigation,
	type Pin
} from './pins.ts';

const info = {
	from: '2026-12-26T14:00:00Z',
	to: '2026-12-26T15:00:00Z',
	coverage: { status: 'complete', share: 1, lost: 0, silent: [], notes: [] }
} as unknown as Schema['Info'];
const query = (more: Partial<Schema['Query']> = {}): Schema['Query'] => ({
	view: 'counted',
	kind: 'ranking',
	group_by: ['app'],
	time: { last: '1h' },
	...more
});
const pin = (more: Partial<Pin> = {}): Pin => ({
	id: 'n1',
	title: 'Chart',
	page: '/explore',
	visual: 'bars',
	source: 'query',
	ask: { ...query({ time: { from: info.from, to: info.to } }) },
	answer: { info },
	cut: false,
	expired: false,
	at: '2026-12-26T15:00:00Z',
	by: 'Example Operator',
	...more
});

test('the first look is the one that the page used', () => {
	const first = (q: Partial<Schema['Query']>): string | undefined => looksOf(query(q))[0]?.id;
	expect(first({})).toBe('bars');
	expect(first({ kind: 'series' })).toBe('area');
	expect(first({ compare: { with: 'previous' } })).toBe('changed');
	expect(first({ group_by: ['near.site'], limit: 10 })).toBe('bars');
	expect(first({ group_by: ['near.site'], limit: 500 })).toBe('map');
	expect(first({ group_by: ['far.site_kind'] })).toBe('waffle');
	expect(first({ kind: 'cross', group_by: ['near.site', 'app'] })).toBe('heatmap');
	expect(first({ kind: 'cross', group_by: ['near.site', 'app', 'far.site'] })).toBe('sankey');
	expect(first({ kind: 'total', group_by: [] })).toBe('whole');
});

test('a chart is pinned with the times on show', () => {
	expect(exact(query(), info).time).toEqual({ from: info.from, to: info.to });
	expect(exact(query(), undefined).time).toEqual({ last: '1h' });
});

test('a page comes back with its choices of how to draw', () => {
	const page = pageOf('/explore/rankings', { by: 'near.host', split: '' }, true);
	expect(partsOf(page)).toEqual({
		path: '/explore/rankings',
		options: { by: 'near.host', split: '' },
		total: true
	});
	expect(partsOf('/explore')).toEqual({ path: '/explore', options: {}, total: false });
	// The API takes no longer one. The page alone still opens.
	expect(pageOf('/explore', { x: 'y'.repeat(300) }, false)).toBe('/explore');
});

test('a pin opens what the page had selected, and else what its chart asked for', () => {
	const site = [{ field: 'site', values: ['101'] }];
	const time = { from: info.from, to: info.to };
	const focus = { selection: site, direction: 'in' as const, time: { last: '24h' } };
	expect(focusOf(pin({ focus }))).toEqual({ selection: site, direction: 'in', time });
	expect(focusOf(pin())).toEqual({ selection: [], direction: 'both', time });
	expect(focusOf(pin({ source: 'getLoss', ask: { ...time } })).time).toEqual(time);
	expect(focusOf(pin({ ask: { ...query({ search: 'port 445' }) } })).search).toBe('port 445');
});

test('a look that does not fit is not drawn', () => {
	expect(lookOfPin(pin({ visual: 'waffle' }))?.id).toBe('waffle');
	expect(lookOfPin(pin({ visual: 'sankey' }))?.id).toBe('bars');
	expect(lookOfPin(pin({ visual: '<b>' }))?.id).toBe('bars');
	expect(lookOfPin(pin({ source: 'listConversations' }))).toBeNull();
});

test('words of a pin and of an investigation', () => {
	expect(captionOf(pin())).toMatch(/^Everything {2}· {2}Dec 26, .* {2}· {2}100% covered$/);
	expect(periodOf(pin({ answer: {}, ask: {} }))).toBe('');
	const x = (expired_pins: number | null, n = 2) =>
		({ pins: Array.from({ length: n }, () => pin()), expired_pins }) as Investigation;
	expect(chartsOf(x(0))).toBe('2 charts');
	expect(chartsOf(x(1))).toBe('2 charts, 1 without detail');
	expect(chartsOf(x(2))).toBe('2 charts, all without detail');
	expect(chartsOf(x(null))).toBe('2 charts');
	expect(changeOf(pin())).toEqual({ id: 'n1', title: 'Chart' });
});

test('up and down', () => {
	expect(moved(['a', 'b', 'c'], 1, -1)).toEqual(['b', 'a', 'c']);
	expect(moved(['a', 'b', 'c'], 1, 1)).toEqual(['a', 'c', 'b']);
	expect(moved(['a', 'b', 'c'], 0, -1)).toEqual(['a', 'b', 'c']);
	expect(moved(['a', 'b', 'c'], 2, 1)).toEqual(['a', 'b', 'c']);
});

test('the drawing of an investigation has whole rows', () => {
	const widths = (n: number): number[] =>
		sketchOf(Array.from({ length: n }, () => pin())).map((p) => p.width);
	expect(widths(1)).toEqual([12]);
	expect(widths(2)).toEqual([6, 6]);
	expect(widths(3)).toEqual([6, 6, 12]);
	expect(widths(9)).toEqual([6, 6, 6, 6]);
});

test('the rows of any route are a table, and what is not known is not 0', () => {
	const table = (items: object[], source: Pin['source'] = 'listFanOut') =>
		tableOf(pin({ source, answer: { one_way: 1, items } }));
	const t = table([
		{
			bytes_in: null,
			start: '2026-12-26T14:00:00Z',
			bytes_out: 2_000_000,
			note: 'new',
			share: 0.987,
			near: { address: '198.18.0.25', host: '', port: 50000 },
			router: { kind: 'router', id: '301', name: 's01-wan-r01' },
			points: [1, 2]
		},
		{ near: { address: '2001:db8::1', port: 0 }, bytes_in: 0, one_way: true }
	]);
	expect(t.columns.map((c) => c.name)).toEqual([
		'Near',
		'Router',
		'Note',
		'One way',
		'Bytes in',
		'Bytes out',
		'Share',
		'Start'
	]);
	expect(t.rows.map((r) => r.cells.slice(0, 7))).toEqual([
		['198.18.0.25, port 50000', 's01-wan-r01', 'new', '', 'no data', '2.00 MB', '0.987'],
		['2001:db8::1', '', '', 'yes', '0 bytes', '', '']
	]);
	expect(table([]).rows).toEqual([]);
	const talks = table(
		[{ bytes_in: 5, protocol: 6, near: { host: 'a.example.com', port: 1 } }],
		'listConversations'
	);
	expect(talks.columns.map((c) => c.name).slice(0, 3)).toEqual([
		'Here',
		'Other end',
		'Application'
	]);
	expect(talks.rows[0]?.cells.slice(0, 2)).toEqual(['a.example.com, port 1', '']);
});
