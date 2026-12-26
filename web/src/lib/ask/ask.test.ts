import { expect, test, vi } from 'vitest';

vi.mock('$app/state', () => ({ page: { url: new URL('http://flo.example.com/'), state: {} } }));
vi.mock('$app/navigation', () => ({ goto: vi.fn() }));

const { chart, due, moves, onlyAsked } = await import('./ask.ts');
const { page } = await import('$app/state');
const { focus } = await import('../state/focus.svelte.ts');

test('only an answer that follows the clock is asked again when new data arrives', () => {
	expect(moves(['status'])).toBe(true);
	expect(moves(['query', { time: { last: '1h' } }])).toBe(true);
	expect(moves(['query', { time: { preset: 'today-and-yesterday' } }])).toBe(true);
	expect(moves(['query', { time: { preset: 'yesterday' } }])).toBe(false);
	expect(
		moves(['query', { time: { from: '2026-12-26T14:00:00Z', to: '2026-12-26T15:00:00Z' } }])
	).toBe(false);
	expect(moves(['sites', 'west'])).toBe(false);
	expect(moves(['query', null])).toBe(false);
});

test('a direction that was not asked for is not there, and no data stays null', () => {
	const row = { key: [], in: null, out: 5, points_in: [1], points_out: [2] };
	const a = { total: row, rows: [row], rest: { count: 1, row } } as never;
	expect(onlyAsked(a, 'both')).toBe(a);
	const cut = onlyAsked(a, 'in');
	expect(cut.total.in).toBeNull();
	expect(cut.rows[0]!.out).toBeUndefined();
	expect(cut.rest.row.points_out).toBeUndefined();
});

test('new data asks again only when it gives a new point', () => {
	const key = ['query', { time: { last: '1h' } }];
	const at = (text: string): number => Date.parse(`2026-12-26T${text}Z`);
	const by = (step: number) => ({ info: { to: '2026-12-26T14:58:00Z', step } });
	expect(due(key, by(60), at('15:00:40'))).toBe(false);
	expect(due(key, by(60), at('15:01:00'))).toBe(true);
	expect(due(key, by(3600), at('15:04:00'))).toBe(false);
	expect(due(key, by(3600), at('15:05:00'))).toBe(true);
	expect(due(['status'], undefined, 0)).toBe(true);
	expect(due(['sites'], undefined, at('16:00:00'))).toBe(false);
});

test('yesterday is asked again after midnight, once the day is full, and not before', () => {
	const key = ['query', { time: { preset: 'yesterday' } }];
	const data = { info: { to: '2026-12-26T00:00:00Z', step: 600 } };
	const at = (text: string): number => Date.parse(text);
	expect(due(key, data, at('2026-12-26T23:59:00Z'))).toBe(false);
	expect(due(key, data, at('2026-12-27T00:01:00Z'))).toBe(false);
	expect(due(key, data, at('2026-12-27T00:02:00Z'))).toBe(true);
	expect(due(key, data, at('2026-12-28T15:00:00Z'))).toBe(true);
});

test('a chart leaves out only what was chosen from it, and keeps what was excluded', () => {
	page.url = new URL('http://flo.example.com/?is=app:101&not=app:106&is=site:101');
	expect(chart({ kind: 'series' }, 'app').selection).toEqual([
		{ field: 'app', op: 'not', values: ['106'] },
		{ field: 'site', op: 'is', values: ['101'] }
	]);
	expect(focus.picked('app')).toEqual(['101']);
});

test('a chart turns to what the routers saw when the selection names one', () => {
	page.url = new URL('http://flo.example.com/?is=router:301');
	expect(chart({ kind: 'series' }).view).toBe('interface');
	page.url = new URL('http://flo.example.com/?is=site:101');
	expect(chart({ kind: 'series' }).view).toBe('counted');
});
