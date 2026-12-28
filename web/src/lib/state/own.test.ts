import { expect, test } from 'vitest';
import { belongTo, find, forget, keep, stay, stays } from './own.ts';

function storage(): Storage {
	const m = new Map<string, string>();
	return {
		getItem: (k: string) => m.get(k) ?? null,
		setItem: (k: string, v: string) => void m.set(k, v),
		removeItem: (k: string) => void m.delete(k)
	} as unknown as Storage;
}
const host = (n: number) => [{ term: { field: 'host', values: [`2001:db8::${n}`] } }];

test('the same terms have one key', () => {
	const s = storage();
	const key = keep(host(1), s);
	expect(keep(host(1), s)).toBe(key);
	expect(keep(host(2), s)).not.toBe(key);
	expect(find(key, s)).toEqual(host(1));
	forget(s);
	expect(find(key, s)).toBeNull();
});

test('200 are kept, and the oldest go first', () => {
	const s = storage();
	const keys = Array.from({ length: 205 }, (_, i) => keep(host(i), s));
	expect(find(keys[0]!, s)).toBeNull();
	expect(find(keys[204]!, s)).toEqual(host(204));
	expect(JSON.parse(s.getItem('flo.own')!)).toHaveLength(200);
});

test('a broken store is empty', () => {
	const s = storage();
	s.setItem('flo.own', '{');
	expect(find('x', s)).toBeNull();
});

test('the terms of one person are gone when another one comes, and stay for the same one', () => {
	const s = storage();
	expect(belongTo('100', s)).toBe(true);
	const key = keep(host(1), s);
	expect(belongTo('100', s)).toBe(false);
	expect(find(key, s)).toEqual(host(1));
	expect(belongTo('101', s)).toBe(true);
	expect(find(key, s)).toBeNull();
});

test('a dashboard stays open only for the person who asked for it, and not after signing out', () => {
	const s = storage();
	belongTo('jsmith', s);
	expect(stays(s)).toBe(false);
	stay(true, s);
	expect([belongTo('jsmith', s), stays(s)]).toEqual([false, true]);
	expect([belongTo('mjones', s), stays(s)]).toEqual([true, false]);
	stay(true, s);
	forget(s);
	expect(stays(s)).toBe(false);
});
