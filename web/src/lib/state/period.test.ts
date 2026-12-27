import { expect, test } from 'vitest';
import { begun, remember } from './period.ts';

function storage(): Storage {
	const m = new Map<string, string>();
	return {
		getItem: (k: string) => m.get(k) ?? null,
		setItem: (k: string, v: string) => void m.set(k, v),
		removeItem: (k: string) => void m.delete(k)
	} as unknown as Storage;
}
const at = (pathname: string, search = '') => ({ pathname, search });

test('a page without a word about what to show begins with the last period', () => {
	const s = storage();
	expect(begun(at('/explore'), s)).toBeNull();
	remember({ last: '7d' }, s);
	expect(begun(at('/explore'), s)).toBe('/explore?t=7d');
	expect(begun(at('/'), s)).toBe('/?t=7d');
	expect(begun(at('/sites/101'), s)).toBe('/sites/101?t=7d');
	remember({ preset: 'yesterday' }, s);
	expect(begun(at('/insight/capacity'), s)).toBe('/insight/capacity?t=yesterday');
});

test('an address that says something, and a page with a period of its own, stay as they are', () => {
	const s = storage();
	remember({ last: '7d' }, s);
	expect(begun(at('/explore', '?is=site:101'), s)).toBeNull();
	for (const path of ['/dashboards/100', '/wall/100', '/admin', '/login', '/s/abc', '/explorer'])
		expect(begun(at(path), s), path).toBeNull();
});

test('exact times are not kept, and the usual period forgets the last one', () => {
	const s = storage();
	remember({ last: '7d' }, s);
	remember({ from: '2026-12-01T00:00:00Z', to: '2026-12-02T00:00:00Z' }, s);
	expect(begun(at('/explore'), s)).toBe('/explore?t=7d');
	remember({ preset: 'today-and-yesterday' }, s);
	expect(begun(at('/explore'), s)).toBeNull();
	s.setItem('flo.period', '20261201T0000/20261202T0000');
	expect(begun(at('/explore'), s)).toBeNull();
	s.setItem('flo.period', 'nonsense');
	expect(begun(at('/explore'), s)).toBeNull();
});
