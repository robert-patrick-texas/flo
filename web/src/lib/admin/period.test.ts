import { beforeEach, expect, test } from 'vitest';
import { setZone } from '../time.ts';
import { periodQuery } from './period.ts';

beforeEach(() => setZone('America/New_York'));
const now = Date.parse('2026-12-26T15:00:40Z');

test('a length and exact times go as they are', () => {
	expect(periodQuery({ last: '7d' }, now)).toEqual({ last: '7d' });
	const exact = { from: '2026-12-20T00:00:00Z', to: '2026-12-21T00:00:00Z' };
	expect(periodQuery(exact, now)).toEqual(exact);
});

test('days begin at midnight in the zone of flo', () => {
	expect(periodQuery({ preset: 'today' }, now)).toEqual({ from: '2026-12-26T05:00:00.000Z' });
	expect(periodQuery({ preset: 'yesterday' }, now)).toEqual({
		from: '2026-12-25T05:00:00.000Z',
		to: '2026-12-26T05:00:00.000Z'
	});
	expect(periodQuery({ preset: 'today-and-yesterday' }, now)).toEqual({
		from: '2026-12-25T05:00:00.000Z'
	});
});

test('a day of 23 or 25 hours is one day', () => {
	// The clocks changed on March 8 and November 1, 2026.
	expect(periodQuery({ preset: 'yesterday' }, Date.parse('2026-03-09T12:00:00Z'))).toEqual({
		from: '2026-03-08T05:00:00.000Z',
		to: '2026-03-09T04:00:00.000Z'
	});
	expect(periodQuery({ preset: 'yesterday' }, Date.parse('2026-11-02T12:00:00Z'))).toEqual({
		from: '2026-11-01T04:00:00.000Z',
		to: '2026-11-02T05:00:00.000Z'
	});
});
