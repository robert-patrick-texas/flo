import { expect, test } from 'vitest';
import { inside } from './inside.ts';

test('an address from outside never leads to another site', () => {
	expect(inside('/explore?is=site:101')).toBe('/explore?is=site:101');
	for (const bad of [
		null,
		'',
		'https://example.com/',
		'//example.com/',
		'//',
		'//[',
		'/\\example.com',
		'/\t/example.com',
		'/.//example.com',
		'/login?to=/'
	])
		expect(inside(bad)).toBe('/');
	expect(inside('//example.com', '/explore')).toBe('/explore');
});
