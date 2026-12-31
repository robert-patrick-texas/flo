import { expect, test } from 'vitest';
import { bothEnds } from './fields.ts';

test('only a list of hosts, sites or servers counts each one with all of its own traffic', () => {
	for (const field of ['near.host', 'near.site', 'near.server'])
		expect(bothEnds([field]), field).toEqual({ both_ends: true });
	for (const fields of [
		['near.site', 'app'],
		['far.site'],
		['far.host'],
		['app'],
		['near.region'],
		[]
	])
		expect(bothEnds(fields), fields.join()).toEqual({});
});
