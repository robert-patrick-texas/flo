import { expect, test } from 'vitest';
import { pageAfter } from './to.ts';

test('after signing in the browser stays on flo', () => {
	expect(pageAfter('/explore?is=site:101')).toBe('/explore?is=site:101');
	for (const bad of [
		null,
		'',
		'https://example.com/',
		'//example.com/',
		'/\\example.com',
		'/\t/example.com',
		'/login?to=/'
	])
		expect(pageAfter(bad)).toBe('/');
});
