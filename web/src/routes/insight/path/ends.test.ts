import { describe, expect, it } from 'vitest';
import { endsOf, fit, wire } from './ends.ts';
import type { Term } from '#lib/state/terms.ts';

const is = (field: string, ...values: string[]): Term => ({ field, op: 'is', values });
const shown = (terms: Term[]): string => {
	const e = endsOf(terms);
	return e ? `${wire(e.near)} ${wire(e.far)} +${e.rest.length}` : 'none';
};

describe('the two ends of a path', () => {
	it.each<[string, Term[], string]>([
		[
			'a site and a data center',
			[is('site', '101'), is('far.site', '201')],
			'site/101 site/201 +0'
		],
		['in any order', [is('far.site', '201'), is('site', '101')], 'site/101 site/201 +0'],
		['two values of one term', [is('site', '101', '102')], 'site/101 site/102 +0'],
		[
			'two terms without an end',
			[is('site', '101'), is('host', '192.0.2.1')],
			'site/101 192.0.2.1 +0'
		],
		[
			'two hosts and more',
			[is('near.address', '192.0.2.1'), is('app', '106'), is('far.address', '2001:db8::1')],
			'192.0.2.1 2001:db8::1 +1'
		],
		['one end', [is('site', '101'), is('app', '106')], 'none'],
		['only the other end', [is('far.site', '101'), is('far.host', '192.0.2.1')], 'none'],
		['three sites', [is('site', '101', '102', '103')], 'none'],
		['two and one', [is('site', '101', '102'), is('far.site', '201')], 'none'],
		['one of them excluded', [is('site', '101'), { ...is('far.site', '201'), op: 'not' }], 'none'],
		['a sender', [is('site', '101'), is('dst.site', '201')], 'none'],
		['nothing', [], 'none']
	])('%s', (_, terms, want) => {
		expect(shown(terms)).toBe(want);
	});

	it('leaves out what a path cannot be held to', () => {
		const app = is('app', '106');
		expect(fit([is('router', '1'), app, { field: 'bytes', op: 'over', values: ['1'] }])).toEqual([
			app
		]);
	});
});
