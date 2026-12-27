import { expect, test } from 'vitest';
import type { Schema } from '../api/client.ts';
import { explained, ofFive, ofLines, rateOf, share, timesOf } from './five.ts';
import { tilesOf } from './router.ts';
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
	expect([serviceOf('TCP', 443), serviceOf('ICMP', 0), serviceOf('UDP', 0)]).toEqual([
		'tcp/443',
		'icmp',
		'udp/0'
	]);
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
		info: { from: '2026-12-26T14:00:00Z', to: '2026-12-26T14:10:00Z' },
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
	// The second step begins an hour later than its length says: the clocks changed.
	const starts = [page.start, '2026-12-26T15:05:00Z'];
	expect(ofLines({ ...page, starts }).rows[1]?.cells[0]).toBe(start + 3_900_000);
	expect(timesOf({ ...page, starts }).time(1)).toBe(start + 3_900_000);
	expect(timesOf(page).time(1)).toBe(start + 300_000);
	expect(ofLines({ ...page, counter_in: [], counter_out: [] }).columns.map((c) => c.name)).toEqual([
		'Time',
		'Flows, in',
		'Flows, out'
	]);
});

test('a router that is silent now has no loss that anybody knows', () => {
	const health = {
		state: 'silent',
		last: '2026-12-26T14:00:00Z',
		records_per_second: 0,
		average: 61,
		peak: 410,
		lost: 0,
		clock_ms: 0,
		faults: []
	} as unknown as Schema['RouterHealth'];
	const values = (h: Schema['RouterHealth']) =>
		Object.fromEntries(tilesOf(h).map((t) => [t.name, t.value]));
	expect(values(health)).toMatchObject({ State: 'Silent', 'Lost in the past hour': 'Not known' });
	expect(values({ ...health, state: 'reporting' })['Lost in the past hour']).toBe('0%');
	expect(values({ ...health, state: 'never' })['Records now']).toBe('Not known');
});
