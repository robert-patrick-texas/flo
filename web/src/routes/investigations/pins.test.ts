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
	expect(first({ group_by: ['near.site'], limit: 250 })).toBe('bars');
	expect(first({ group_by: ['near.site'], limit: 500 })).toBe('map');
	expect(first({ group_by: ['far.site_kind'] })).toBe('waffle');
	expect(first({ kind: 'cross', group_by: ['near.site', 'app'] })).toBe('heatmap');
	expect(first({ kind: 'cross', group_by: ['near.site', 'app', 'far.site'] })).toBe('sankey');
	expect(first({ kind: 'total', group_by: [] })).toBe('whole');
});

test('a chart is pinned with the times on show', () => {
	expect(exact(query(), info).time).toEqual({ from: info.from, to: info.to });
	expect(exact(query(), undefined).time).toEqual({ last: '1h' });
	// The answer began earlier, at a full step. A longer question could get coarser ones.
	const asked = { from: '2026-12-26T14:02:00Z', to: '2026-12-26T14:58:00Z' };
	expect(exact(query({ time: asked }), info).time).toEqual(asked);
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
	const path = pin({ source: 'getPath', ask: { near: '198.18.0.10', far: 'site/1' } });
	expect(captionOf(path)).toMatch(/^Address 198\.18\.0\.10; Site, other end outside {2}· /);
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
