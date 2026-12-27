import { expect, test } from 'vitest';
import type { Schema } from '../api/client.ts';
import { explained, ofFive, ofLines, rateOf, share } from './five.ts';
import { held, hostIn, serviceOf } from './thing.ts';

const at = (text: string): URL => new URL(text, 'http://flo.example.com');
const keep = (): string => 'key1';
const none = (): null => null;

test('the page of a thing gets it into its selection once', () => {
	expect(held(at('/sites/101'), '/sites/101', 'site', '101', keep, none)).toBe(
		'/sites/101?is=site%3A101'
	);
	expect(
		held(at('/sites/101?is=site:101&t=1h'), '/sites/101', 'site', '101', keep, none)
	).toBeNull();
	// Another site is chosen beside it, or two in one term: that is something else.
	const both = held(at('/sites/101?is=site:102,101'), '/sites/101', 'site', '101', keep, none);
	expect(new URLSearchParams(both?.split('?')[1]).getAll('is')).toEqual([
		'site:101',
		'site:102,101'
	]);
	expect(held(at('/sites/101?not=site:101'), '/sites/101', 'site', '101', keep, none)).toContain(
		'is=site%3A101'
	);
});

test('the period, the direction and the choices of the page stay', () => {
	const to = held(at('/apps/7?t=1h&dir=in&split=1&is=site:3'), '/apps/7', 'app', '7', keep, none);
	const query = new URLSearchParams(to?.split('?')[1]);
	expect(query.get('t')).toBe('1h');
	expect(query.get('dir')).toBe('in');
	expect(query.get('split')).toBe('1');
	expect(query.getAll('is')).toEqual(['app:7', 'site:3']);
});

test('no address of a host stays in the address of a page', () => {
	let kept: unknown;
	const to = held(
		at('/hosts/192.0.2.77?t=1h'),
		'/hosts',
		'host',
		'192.0.2.77',
		(c) => ((kept = c), 'key1'),
		none
	);
	expect(to).toBe('/hosts?own=key1&t=1h');
	expect(kept).toEqual([{ term: { field: 'host', op: 'is', values: ['192.0.2.77'] } }]);
});

test('the host that a page is about', () => {
	expect(hostIn([{ field: 'site', values: ['101'] }])).toBeNull();
	expect(hostIn([{ field: 'host', values: ['2001:db8::1'] }])).toBe('2001:db8::1');
	expect(
		hostIn([
			{ field: 'near.host', values: ['192.0.2.7'] },
			{ field: 'far.host', values: ['192.0.2.8'] }
		])
	).toBe('192.0.2.7');
});

test('a service is written as the search box takes it', () => {
	expect([serviceOf('TCP', 443), serviceOf('ICMP', 0)]).toEqual(['tcp/443', 'icmp']);
});

const five = (more: Partial<Schema['FiveFigures']>): Schema['FiveFigures'] => ({
	circuit_rate: null,
	port_speed: null,
	measured: null,
	explained: null,
	p95: null,
	...more
});

test('what is not known is no 0', () => {
	const f = five({ p95: 500, port_speed: 1000 });
	expect([rateOf(f), share(f.p95, f), share(null, f), share(5, five({}))]).toEqual([
		1000,
		0.5,
		null,
		null
	]);
	expect(share(500, five({ circuit_rate: 250, port_speed: 1000 }))).toBe(2);
	expect([explained(f), explained(five({ explained: 0 }))]).toEqual(['not known', '0%']);
});

test('the numbers behind the five figures and the lines', () => {
	const page = {
		in: five({ circuit_rate: 1000, measured: 0 }),
		out: five({ explained: 0.97 }),
		start: '2026-12-26T14:00:00Z',
		step: 300,
		counter_in: [1, null],
		counter_out: [2, 3],
		flow_in: [4, 5],
		flow_out: [null, 6]
	} as unknown as Schema['InterfacePage'];
	expect(ofFive(page).rows.map((r) => r.cells)).toEqual([
		['Rate of the circuit', 1000, null],
		['Speed of the port', null, null],
		['Measured, mean', 0, null],
		['Explained by flows', null, '97%'],
		['95th percentile', null, null]
	]);
	const start = Date.parse(page.start);
	expect(ofLines(page).rows.map((r) => r.cells)).toEqual([
		[start, 1, 4, 2, null],
		[start + 300_000, null, 5, 3, 6]
	]);
	expect(ofLines({ ...page, counter_in: [], counter_out: [] }).columns.map((c) => c.name)).toEqual([
		'Time',
		'Flows, in',
		'Flows, out'
	]);
});
