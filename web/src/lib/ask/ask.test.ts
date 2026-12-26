import { expect, test, vi } from 'vitest';

vi.mock('$app/state', () => ({ page: { url: new URL('http://flo.example.com/'), state: {} } }));
vi.mock('$app/navigation', () => ({ goto: vi.fn() }));

const { moves } = await import('./ask.ts');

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
