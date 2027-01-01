import { expect, test, vi } from 'vitest';
vi.mock('$app/state', () => ({ page: { url: new URL('http://flo.example.com/'), state: {} } }));
vi.mock('$app/navigation', () => ({ goto: vi.fn() }));

import type { Schema } from '../api/client.ts';
import type { Answer } from '../ask/ask.ts';
import type { Ranked } from '../charts/series.ts';

const { changeOf, shareWords } = await import('../charts/change.ts');
const { compareOf, readStart, usual, wayFor, writeStart } = await import('./compare.ts');
const { hasSize } = await import('../state/terms.ts');
const { FIELDS, limitOf, oneOf, worded } = await import('./fields.ts');
const { headlineOf } = await import('./headline.ts');
const { isNew } = await import('./choices.ts');
const { levelOf } = await import('./level.ts');
const { lineOf } = await import('./line.ts');
const { narrow } = await import('./pick.ts');
const { behind } = await import('./records.ts');
const { lineIn, scopeOf, startsAt, subjectOf } = await import('./subject.ts');
const { tabsFor, titleOf, viewOf } = await import('./tabs.ts');
const { page } = await import('$app/state');
const { goto } = await import('$app/navigation');
const { ACTIONS } = await import('../frame/actions.ts');

const is = (field: string, ...values: string[]) => ({ field, op: 'is' as const, values });
const went = (): string => decodeURIComponent(String(vi.mocked(goto).mock.lastCall?.[0]));

test('one address, two, or one line are a subject, and a range or a name is none', () => {
	expect(subjectOf([is('host', '192.0.2.77')])).toEqual({ kind: 'address', address: '192.0.2.77' });
	expect(subjectOf([is('site', '101'), is('far.address', '2001:db8::1')])).toEqual({
		kind: 'address',
		address: '2001:db8::1'
	});
	expect(subjectOf([is('near.host', '192.0.2.77'), is('far.host', '198.51.100.14')])).toEqual({
		kind: 'pair',
		near: '192.0.2.77',
		far: '198.51.100.14'
	});
	for (const t of [
		is('address', '192.0.2.0/24'),
		is('address', '2001:db8::/32'),
		is('address', 's01-ws-149'),
		is('host', '192.0.2.77', '192.0.2.78'),
		{ field: 'host', op: 'not' as const, values: ['192.0.2.77'] }
	])
		expect(subjectOf([t]), JSON.stringify(t)).toEqual({ kind: 'none' });
	expect(subjectOf([is('interface', '501')])).toEqual({ kind: 'interface', id: '501' });
	expect(subjectOf([is('interface', '501'), is('circuit', '801')])).toEqual({ kind: 'none' });
});

test('the words before the headline name the closest thing that is chosen', () => {
	expect(scopeOf([])).toBe('All sites');
	expect(scopeOf([is('app', '106')])).toBe('All sites');
	expect(scopeOf([is('site', '1'), is('host', '192.0.2.77')])).toBe('192.0.2.77');
	expect(scopeOf([{ field: 'site', op: 'not', values: ['1'] }])).toBe('All sites');
	// In and out are those of the near end. The thing at the other one does not own them.
	expect(scopeOf([is('far.site', '1')])).toBe('All sites with outside');
	expect(scopeOf([is('group', '0')])).toBe('All sites with not grouped');
	expect(scopeOf([is('far.host', '192.0.2.77'), is('site', '1')])).toBe('outside');
	expect(scopeOf([is('role', 'wan')])).toBe('WAN interfaces');
	expect(startsAt([is('app', '106')])).toBe('at the site');
	expect(startsAt([is('host', '192.0.2.77'), is('site', '1')])).toBe('at the site');
	expect(startsAt([is('host', '192.0.2.77')])).toBe('by this address');
	expect(startsAt([is('host', '192.0.2.77'), is('far.host', '198.51.100.14')])).toBe('here');
	expect(startsAt([is('label', '701')])).toBe('here');
	expect(startsAt([is('far.host', '192.0.2.77')])).toBe('at the site');
	// These two say of no end that it is near, so the site is.
	expect(startsAt([is('src.host', '192.0.2.77')])).toBe('at the site');
	expect(startsAt([is('dst.host', '192.0.2.77')])).toBe('at the site');
	// The address is the other end, or no place is chosen.
	expect(startsAt([is('label', '701'), is('far.host', '192.0.2.77')])).toBe('here');
	const not = { field: 'site', op: 'not' as const, values: ['114'] };
	expect(startsAt([is('host', '192.0.2.77'), not])).toBe('by this address');
});

test('a view has a title of its own, and no address stands in it', () => {
	expect(viewOf('/explore')).toBe('');
	expect(titleOf([], '/explore/map')).toBe('Map · All sites · flo');
	expect(titleOf([is('site', '1')], '/explore')).toBe('Overview · outside · flo');
	const pair = [is('near.host', '192.0.2.77'), is('far.host', '198.51.100.14')];
	expect(titleOf(pair, '/explore/address')).toBe('These two · flo');
	expect(titleOf([is('site', '1'), is('host', '192.0.2.77')], '/explore')).toBe('Overview · flo');
	expect(tabsFor([], '').map(([, name]) => name)).not.toContain('This address');
	expect(tabsFor([is('circuit', '801')], '')[1]).toEqual(['/line', 'This line']);
});

test('a host that is chosen on the page of a line takes nothing away: both have a tab', () => {
	const both = [is('interface', '501'), is('host', '192.0.2.77')];
	expect(lineIn(both)).toEqual({ kind: 'interface', id: '501' });
	expect(lineIn([is('interface', '501', '502')])).toBeNull();
	expect(lineIn([is('interface', '501'), is('circuit', '801')])).toBeNull();
	expect(tabsFor(both, '/line').map(([path]) => path)).toEqual(
		expect.arrayContaining(['/address', '/line'])
	);
});

const answer = (total: number | null, ...values: (number | null)[]): Answer =>
	({
		measure: 'bytes',
		columns: ['app'],
		total: { key: [], in: total, out: 0 },
		rows: values.map((v, i) => ({
			key: [{ id: String(101 + i), name: `app ${i}`, slot: i + 1 }],
			in: v,
			out: 0
		}))
	}) as unknown as Answer;

test('the headline is a share of a total that is known, and never made up', () => {
	expect(headlineOf(answer(100, 20, 30), [])).toEqual({
		kind: 'lead',
		lead: { name: 'app 1', slot: 2, share: 0.3, chosen: false, in: 30, out: 0 }
	});
	expect(headlineOf(answer(100, 20, 30), ['101'])).toMatchObject({
		lead: { name: 'app 0', share: 0.2, chosen: true }
	});
	expect(headlineOf(answer(null, 20), [])?.kind).toBe('unknown');
	expect(headlineOf(answer(0), [])?.kind).toBe('nothing');
	expect(headlineOf(answer(100, null), [])?.kind).toBe('unknown');
});

test('the headline never names an application that was not chosen', () => {
	const all = answer(100, 20, 30, 40);
	const own = (up: number | null) => ({ key: [], in: up, out: 0 });
	// One without a row, and several: what they have together is a question of its own.
	for (const picked of [['999'], ['101', '102']]) {
		expect(headlineOf(all, picked)).toBeNull();
		expect(headlineOf(all, picked, own(0))).toEqual({ kind: 'none' });
		expect(headlineOf(all, picked, own(null))).toEqual({ kind: 'unknown' });
		expect(headlineOf(all, picked, own(50))).toMatchObject({
			lead: { name: '', share: 0.5, chosen: true, in: 50 }
		});
	}
});

test('a flo is new while all that it knows lies in the last hours', () => {
	const two = (covered: (number | null)[]): Answer =>
		({
			covered,
			start: '2026-12-25T05:00:00Z',
			info: { step: 3600, to: '2026-12-26T15:00:00Z' }
		}) as unknown as Answer;
	const hours = (known: number) => Array.from({ length: 34 }, (_, i) => (i >= 34 - known ? 1 : 0));
	expect(isNew(two(hours(1)))).toBe(true);
	expect(isNew(two(hours(7)))).toBe(false);
	expect(isNew(two(hours(0)))).toBe(false);
	expect(isNew(two([null, null]))).toBe(false);
});

const ranked = (now: number | null, was: number | null): Ranked => ({
	id: '1',
	name: 'x',
	in: now,
	out: 0,
	before: { in: was, out: 0 }
});

test('a change without one of its two figures is not known, and new is said in words', () => {
	expect(shareWords(changeOf(ranked(150, 100)))).toBe('↑ 50%');
	expect(shareWords(changeOf(ranked(10, 0)))).toBe('new');
	// The words of the chart beside it.
	expect(shareWords(changeOf(ranked(0, 10)))).toBe('↓ 100%');
	expect(shareWords(changeOf(ranked(0, 0)))).toBe('no change');
	expect(changeOf(ranked(10, null))).toEqual({ now: 10, was: null, by: null, share: null });
	expect(shareWords(changeOf(ranked(null, 10)))).toBe('not known');
});

test('hours are compared with the same hours, and two periods never lie over each other', () => {
	expect(usual({ preset: 'today-and-yesterday' })).toEqual({
		time: { preset: 'today' },
		with: 'day-before'
	});
	expect(wayFor({ last: '24h' })).toBe('day-before');
	expect(wayFor({ preset: 'today-and-yesterday' })).toBe('week-before');
	expect(wayFor({ last: '7d' })).toBe('week-before');
	expect(wayFor({ last: '30d' })).toBe('previous');
	expect(wayFor({ from: '2026-12-26T14:00:00Z', to: '2026-12-26T15:00:00Z' })).toBe('day-before');
});

test('a time of your choice is as long as the first period', () => {
	const at = Date.parse('2026-12-20T10:00:00Z');
	expect(readStart(writeStart(at))).toBe(at);
	expect(readStart('soon')).toBeNull();
	const first = { from: at + 3_600_000, to: at + 5_400_000 };
	expect(compareOf('period', at, first)).toEqual({
		with: 'period',
		period: { from: '2026-12-20T10:00:00.000Z', to: '2026-12-20T10:30:00.000Z' }
	});
	expect(compareOf('period', at, null)).toBeNull();
	expect(compareOf('week-before', null, null)).toEqual({ with: 'week-before' });
});

test('a line is measured against its circuit, and against its port only without one', () => {
	const port = { router: { name: 'r1' }, name: 'Te0/0/0', speed: 10e9 } as Schema['Interface'];
	const circuit = { name: 'S01 main', rate_in: 1e9, rate_out: 5e8 } as Schema['Circuit'];
	expect(lineOf(port, circuit)).toMatchObject({ rate: { in: 1e9, out: 5e8 }, of: 'circuit' });
	expect(lineOf(port, undefined)).toMatchObject({ rate: { in: 10e9, out: 10e9 }, of: 'port' });
	expect(lineOf({ ...port, speed: null }, undefined).rate).toBeNull();
});

test('the near side of the Sankey opens the next level down', () => {
	expect(levelOf([], 4)?.id).toBe('near.region');
	expect(levelOf([], 1)?.id).toBe('near.site');
	expect(levelOf([is('region', '101')], 4)?.id).toBe('near.site');
	expect(levelOf([is('site', '101')], 4)?.id).toBe('near.range');
	expect(levelOf([is('far.site', '105')], 4)?.id).toBe('near.region');
	expect(levelOf([is('host', '192.0.2.77')], 4)).toBeNull();
});

test('a click narrows to several values in one step, and the same click takes them away', () => {
	page.url = new URL('http://flo.example.com/explore?is=far.provider:1301&is=region:101');
	narrow([
		{ field: 'far.site', id: '105', name: 'DC5' },
		{ field: 'app', id: '106', name: 'Backup' }
	]);
	expect(went()).toBe('/explore?is=region:101&is=far.site:105&is=app:106');
	page.url = new URL('http://flo.example.com/explore?is=far.site:105&is=app:106');
	narrow([
		{ field: 'far.site', id: '105' },
		{ field: 'app', id: '106' }
	]);
	expect(went()).toBe('/explore');
	page.url = new URL('http://flo.example.com/explore?is=site:101');
	narrow([{ field: 'near.site', id: '102' }], true);
	expect(went()).toBe('/explore?is=site:101,102');
	vi.mocked(goto).mockClear();
	narrow([{ field: 'carrier', id: '' }]);
	expect(goto).not.toHaveBeenCalled();
});

test('the records behind a chart are those of its question and of what was chosen in it', () => {
	page.url = new URL('http://flo.example.com/explore?is=app:106&is=site:101&is=label:7');
	const question = {
		view: 'counted',
		kind: 'series',
		group_by: ['app'],
		selection: [is('site', '101')],
		time: { last: '1h' }
	} as Schema['Query'];
	// The label is not in the question, as in a panel with a selection of its own: then it is not in its records.
	expect(behind(question)).toEqual({
		selection: [is('site', '101'), is('app', '106')],
		time: { last: '1h' }
	});
	expect(ACTIONS.filter((a) => a.name === 'Show the flow records')).toHaveLength(1);
});

test('a chart of networks gives the provider that was chosen in it to its records', () => {
	page.url = new URL('http://flo.example.com/explore?is=far.provider:1301&is=site:101');
	const question = {
		view: 'counted',
		kind: 'ranking',
		group_by: ['far.site'],
		selection: [is('site', '101')],
		time: { last: '1h' }
	} as Schema['Query'];
	expect(behind(question).selection).toEqual([is('site', '101'), is('far.provider', '1301')]);
});

test('a size has no chart, an old link with a field that is gone has the usual one, and starters have words', () => {
	expect(hasSize([{ field: 'bytes', op: 'over', values: ['1'] }])).toBe(true);
	expect(hasSize([is('app', '1')])).toBe(false);
	expect(oneOf(FIELDS, 'gone', 'near.site').id).toBe('near.site');
	const a = { columns: ['initiator'], rows: [{ key: [{ id: 'near', name: 'near' }] }] };
	expect(worded(a as unknown as Answer).rows[0]?.key[0]?.name).toBe('Started here');
});

test('a network on the Internet begins with its number, because a long name is cut at its end', () => {
	const keys = [
		{ id: '65537', name: 'Example network', detail: 'AS65537' },
		{ id: '65538', name: 'AS65538' },
		{ id: '0', name: 'No AS number' },
		{ id: '', name: 'All others', detail: '12', rest: true }
	];
	const a = { columns: ['far.as'], rows: keys.map((k) => ({ key: [k] })) };
	expect(worded(a as unknown as Answer).rows.map((r) => r.key[0]?.name)).toEqual([
		'AS65537 Example network',
		'AS65538',
		'No AS number',
		'All others'
	]);
});

test('a chart by circuit needs a chosen router, and one by router says what it counts', () => {
	const role = { field: 'role', values: ['wan'] };
	for (const f of ['interface', 'circuit', 'carrier']) {
		expect(limitOf([f], []), f).toBe('refused');
		expect(limitOf(['app', f], [{ field: 'site', values: ['101'] }]), f).toBe('refused');
		expect(limitOf([f], [role]), f).toBeNull();
	}
	expect(limitOf(['router'], [])).toBe('noted');
	expect(limitOf(['router'], [role])).toBeNull();
	expect(limitOf(['near.site', 'app'], [])).toBeNull();
});
