import { expect, test } from 'vitest';
import type { Schema } from '#lib/api/client.ts';
import { fixes, headline, says } from './words.ts';

const list = (total: number, fix: number): Schema['RouterChecksList'] => ({
	items: [],
	total,
	fix,
	limits: []
});

test('the headline says how many need a fix', () => {
	expect(headline(list(5, 2), true)).toBe('2 of 5 new routers need a fix');
	expect(headline(list(5, 1), true)).toBe('1 of 5 new routers needs a fix');
	expect(headline(list(1, 1), true)).toBe('1 of 1 new router needs a fix');
	expect(headline(list(5, 0), true)).toBe('No new router needs a fix');
	expect(headline(list(0, 0), true)).toBe('No new router');
	expect(headline(list(300, 2), false)).toBe('2 of 300 routers need a fix');
});

test('a cell has the words of what is not good, and the part of the counter with its limits', () => {
	expect(says({ id: 'timeouts', state: 'good', text: '60 and 15 seconds' })).toBe('');
	expect(says({ id: 'timeouts', state: 'fix', text: '30 minutes, not 60 seconds' })).toBe(
		'30 minutes, not 60 seconds'
	);
	const bytes = '98% of what its interfaces counted. Good: 90 to 102%';
	expect(says({ id: 'bytes', state: 'good', text: bytes })).toBe(bytes);
	const loss = (text: string): string => says({ id: 'loss', state: 'good', text });
	expect(loss('Nothing is lost')).toBe('');
	expect(loss('Nothing is lost. The router names no sampling')).toBe(
		'The router names no sampling'
	);
});

test('the panel of a router says how much is to fix', () => {
	const row = (...states: Schema['RouterCheck']['state'][]): Schema['RouterChecks'] => ({
		router: { kind: 'router', id: '301', name: 's01-wan-r01' },
		site: { kind: 'site', id: '101', name: 'S01' },
		accepted_at: '2026-12-26T00:00:00Z',
		day: 1,
		shown: true,
		checks: states.map((state) => ({ id: 'sends', state, text: '' }))
	});
	expect(fixes(row('good', 'unknown'))).toBe('s01-wan-r01: nothing to fix');
	expect(fixes(row('fix', 'good'))).toBe('s01-wan-r01: 1 thing to fix');
	expect(fixes(row('fix', 'fix'))).toBe('s01-wan-r01: 2 things to fix');
});
