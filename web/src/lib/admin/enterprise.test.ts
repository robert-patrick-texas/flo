import { expect, test } from 'vitest';
import type { Schema } from '../api/client.ts';
import { ApiProblem } from '../api/client.ts';
import {
	blank,
	countsAgain,
	dayOf,
	entriesOf,
	insideOf,
	knownOf,
	lineOf,
	outsideOf,
	pasted,
	serviceOf
} from './enterprise.ts';

type Input = Schema['ServerEntryInput'];
const web: Input = {
	range: '192.0.2.20',
	protocol: 6,
	ports: [{ from: 443, to: 443 }],
	public: 'no'
};

test('an entry in words', () => {
	expect(insideOf(web)).toBe('192.0.2.20 443');
	expect(insideOf({ range: '192.0.2.0/28' })).toBe('192.0.2.0/28');
	expect(serviceOf(web)).toBe('TCP 443');
	expect(
		serviceOf({
			protocol: 17,
			ports: [
				{ from: 8000, to: 8100 },
				{ from: 53, to: 53 }
			]
		})
	).toBe('UDP 8000-8100, 53');
	expect(serviceOf({ protocol: 6, ports: [] })).toBe('TCP, all ports');
	expect(serviceOf({ protocol: 0 })).toBe('all ports');
	expect(serviceOf({ protocol: 47 })).toBe('GRE');
	expect(outsideOf({ protocol: 6, public_address: '203.0.113.80', public_port: 443 })).toBe(
		'203.0.113.80 443'
	);
	expect(outsideOf({ protocol: 6, public_address: '203.0.113.80', public_port: 0 })).toBe(
		'203.0.113.80 all ports'
	);
	expect(outsideOf({ protocol: 50, public_address: '203.0.113.80' })).toBe('203.0.113.80');
});

test('what is not known of an address says nothing', () => {
	const ref = (kind: string, id: string, name: string): Schema['Ref'] => ({ kind, id, name });
	expect(
		knownOf({
			site: ref('site', '101', 'S01'),
			organization: ref('organization', '7', 'Operations'),
			tags: { env: 'prod', web: '' }
		})
	).toBe('S01, Operations, env=prod, web');
	expect(knownOf({ site: ref('site', '2', 'not known'), tags: {} })).toBe('');
});

test('traffic that is not counted yet is never 0', () => {
	const counted_since = '2026-12-16T00:00:00Z';
	expect(dayOf({ bytes_day: 0, counted_since: null, counting: false })).toBe('Not counted yet');
	expect(dayOf({ bytes_day: null, counted_since: null, counting: true })).toBe('Being counted');
	expect(dayOf({ bytes_day: null, counted_since, counting: true })).toBe('Being counted');
	expect(dayOf({ bytes_day: null, counted_since, counting: false })).toBe('Not known');
	expect(dayOf({ bytes_day: 0, counted_since, counting: false })).toBe('0 bytes');
	expect(dayOf({ bytes_day: 81.2e9, counted_since, counting: true })).toBe('81.2 GB');
});

test('a list that somebody pastes, however it is written', () => {
	expect(pasted('192.0.2.1\n192.0.2.2, 2001:db8::1;192.0.2.0/28\r\n')).toEqual([
		'192.0.2.1',
		'192.0.2.2',
		'2001:db8::1',
		'192.0.2.0/28'
	]);
	expect(pasted('192.0.2.10 - 192.0.2.20\n192.0.2.30')).toEqual([
		'192.0.2.10-192.0.2.20',
		'192.0.2.30'
	]);
	expect(pasted('192.0.2.1 192.0.2.2')).toEqual(['192.0.2.1', '192.0.2.2']);
	// A line that is no address, or more than one, is a row: Check says so there.
	expect(pasted('192.0.2.1\npayroll03\n192.0.2.3 8443')).toEqual([
		'192.0.2.1',
		'payroll03',
		'192.0.2.3 8443'
	]);
	expect(pasted('192.0.2.1 443\n192.0.2.2 443')).toEqual(['192.0.2.1 443', '192.0.2.2 443']);
});

test('a text that is no list goes into the field as it is', () => {
	for (const text of [
		' ',
		'192.0.2.1',
		'192.0.2.1\n',
		'192.0.2.10 - 192.0.2.20',
		'192.0.2.20 8443',
		'192.0.2.20 tcp 8443',
		'192.0.2.20 (the old one)',
		'Payroll, 192.0.2.20',
		'see the ticket\nof Monday'
	])
		expect(pasted(text), text).toEqual([]);
});

test('the rows of the form are the entries again', () => {
	const nat: Input = { ...web, public: 'other', public_address: '203.0.113.80', public_port: 443 };
	const any: Input = { range: '2001:db8::/64', protocol: 0, ports: [], public: 'same' };
	expect(entriesOf([web, nat, any].map(lineOf))).toEqual([web, nat, any]);
	// Ports that belong to another protocol, and a public address that nobody asks for any more, do not go along.
	const line = { ...lineOf(nat), protocol: '1', public: 'no' as const };
	expect(entriesOf([line])).toEqual([
		{ range: '192.0.2.20', protocol: 1, ports: [], public: 'no' }
	]);
});

test('a port that nobody can read is a mistake of its row', () => {
	const lines = [lineOf(web), lineOf(web), { ...lineOf(web), ports: '443 https' }];
	let said: unknown;
	try {
		entriesOf(lines);
	} catch (e) {
		said = e;
	}
	expect(said).toBeInstanceOf(ApiProblem);
	expect((said as ApiProblem).problem.fields).toEqual([
		{
			field: 'entries.2.ports',
			message: 'https is not a port, such as 443, or a range, such as 3478-3481.'
		}
	]);
	// A server answers at no port 0.
	expect(() => entriesOf([{ ...lineOf(web), ports: '0' }])).toThrow();
	expect(entriesOf([{ ...lineOf(web), ports: '443, 8000 - 8100' }])[0]?.ports).toEqual([
		{ from: 443, to: 443 },
		{ from: 8000, to: 8100 }
	]);
	const other = {
		...lineOf(web),
		public: 'other' as const,
		address: '203.0.113.80',
		port: '80-90'
	};
	expect(() => entriesOf([other])).toThrow();
	expect(entriesOf([{ ...other, port: '' }])[0]?.public_port).toBe(0);
	// A protocol without ports has none outside either, whatever stood there before.
	expect(entriesOf([{ ...other, protocol: '50' }])[0]?.public_port).toBe(0);
});

test('a new row takes the ports of the one before, and no public address', () => {
	const like = { ...lineOf(web), public: 'other' as const, address: '203.0.113.80', port: '443' };
	expect(blank('192.0.2.21', like)).toMatchObject({
		range: '192.0.2.21',
		protocol: '6',
		ports: '443',
		public: 'no',
		address: ''
	});
	expect(blank().protocol).toBe('0');
});

test('only another traffic is counted again', () => {
	const old = { entries: [web, { ...web, range: '192.0.2.21' }], from: '2026-12-01T00:00:00Z' };
	expect(countsAgain(undefined, old)).toBe(true);
	expect(countsAgain(old, { ...old, entries: old.entries.toReversed() })).toBe(false);
	expect(
		countsAgain(old, { ...old, entries: old.entries.map((e) => ({ ...e, public: 'same' })) })
	).toBe(false);
	expect(countsAgain(old, { ...old, entries: [web] })).toBe(true);
	expect(countsAgain(old, { ...old, to: '2026-12-20T00:00:00Z' })).toBe(true);
	expect(countsAgain(old, { ...old, from: '2026-12-01T00:00:00.000Z' })).toBe(false);
});
