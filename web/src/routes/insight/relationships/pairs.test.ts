import { expect, test } from 'vitest';
import type { Schema } from '#lib/api/client.ts';
import { amount, placeOf, sideOf } from './pairs.ts';

const site = { kind: 'site', id: '101', name: 'S01' };
const host = (id: string, more: Partial<Schema['PairHost']> = {}): Schema['PairHost'] => ({
	id,
	name: id,
	site,
	range: { kind: 'range', id: '1000', name: '198.18.0.0/24' },
	class: 'internal',
	...more
});
const pair: Schema['HostPair'] = {
	client: host('198.18.0.9'),
	server: host('198.18.0.25'),
	application: { kind: 'category', id: '106', name: 'Backup' },
	sent: 10,
	received: 20,
	hours: 1,
	first: '2026-12-26T12:00:00Z',
	last: '2026-12-26T12:00:00Z',
	known: true
};

test('a row stands on the side of the chosen host', () => {
	expect(sideOf(pair, ['198.18.0.9'])).toMatchObject({
		sent: 10,
		received: 20,
		began: 'This host'
	});
	expect(sideOf(pair, ['198.18.0.25'])).toMatchObject({
		here: { id: '198.18.0.25' },
		sent: 20,
		received: 10,
		began: 'The other host'
	});
	expect(sideOf({ ...pair, known: false }, ['198.18.0.25']).began).toBe('Not known');
	expect(sideOf(pair, ['198.18.0.9', '198.18.0.25']).here.id).toBe('198.18.0.9');
});

test('what nobody saw is not called zero', () => {
	expect(amount(0)).toBe('none seen');
	expect(amount(1_100_000)).toBe('1.10 MB');
});

test('the line below a name has its address and its place', () => {
	expect(placeOf(host('198.18.0.9'))).toBe('S01');
	expect(placeOf(host('198.18.0.9', { name: 'pc-9.example.com' }))).toBe('198.18.0.9, S01');
	const outside = { kind: 'site', id: '1', name: 'Outside' };
	const range = { kind: 'range', id: '1401', name: '198.51.100.240/28' };
	expect(placeOf(host('198.51.100.241', { site: outside, range, class: 'threat' }))).toBe(
		'Threat range 198.51.100.240/28'
	);
	expect(placeOf(host('203.0.113.9', { site: outside }))).toBe('198.18.0.0/24');
});
