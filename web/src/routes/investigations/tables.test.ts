import { expect, test } from 'vitest';
import type { Schema } from '#lib/api/client.ts';
import type { Numbers } from '#lib/table/numbers.ts';
import { lookOfPin, type Pin } from './pins.ts';
import { tableOf } from './tables.ts';

const pin = (source: Pin['source'], answer: object, ask: object = {}): Pin => ({
	id: 'n1',
	title: 'Chart',
	page: '/explore',
	visual: 'table',
	source,
	ask: { ...ask },
	answer: { ...answer },
	cut: false,
	expired: false,
	at: '2026-12-26T15:00:00Z',
	by: 'Example Operator'
});
const heads = (t: Numbers): string[] => t.columns.map((c) => c.name);
const cells = (t: Numbers) => t.rows.map((r) => r.cells);
const router = { kind: 'router', id: '301', name: 's01-wan-r01' };
const site = { kind: 'site', id: '101', name: 'S01' };

test('the rows of any route are a table, and what is not known is not 0', () => {
	const table = (items: object[], source: Pin['source'] = 'getGraph') =>
		tableOf(pin(source, { one_way: 1, items }));
	const t = table([
		{
			bytes_in: null,
			start: '2026-12-26T14:00:00Z',
			bytes_out: 2_000_000,
			note: 'new',
			share: 0.987,
			near: { address: '198.18.0.25', host: '', port: 50000 },
			router: { kind: 'router', id: '301', name: 's01-wan-r01' },
			points: [1, 2]
		},
		{ near: { address: '2001:db8::1', port: 0 }, bytes_in: 0, one_way: true }
	]);
	expect(t.columns.map((c) => c.name)).toEqual([
		'Near',
		'Router',
		'Note',
		'One way',
		'Bytes in',
		'Bytes out',
		'Share',
		'Start'
	]);
	expect(t.rows.map((r) => r.cells.slice(0, 7))).toEqual([
		['198.18.0.25, port 50000', 's01-wan-r01', 'new', '', 'no data', '2.00 MB', '0.987'],
		['2001:db8::1', '', '', 'yes', '0 bytes', '', '']
	]);
	expect(table([]).rows).toEqual([]);
	const talks = table(
		[{ bytes_in: 5, protocol: 6, near: { host: 'a.example.com', port: 1 } }],
		'listConversations'
	);
	expect(talks.columns.map((c) => c.name).slice(0, 3)).toEqual([
		'Here',
		'Other end',
		'Application'
	]);
	expect(talks.rows[0]?.cells.slice(0, 2)).toEqual(['a.example.com, port 1', '']);
});

test('flow records have the columns of their page', () => {
	const src = { address: '198.18.1.10', name: '', port: 50000 };
	const dst = { address: '203.0.113.5', name: 'www.example.com', port: 443 };
	const t = tableOf(
		pin('listFlows', {
			items: [{ router, dst, src, bytes: 48_211, mark: 'kept', dscp: 0, tos: 0 }]
		})
	);
	expect(heads(t)).toEqual([
		'Began',
		'From',
		'To',
		'Application',
		'Protocol',
		'Bytes',
		'Packets',
		'Router',
		'Counts'
	]);
	expect(cells(t)[0]?.slice(1, 3)).toEqual([
		'198.18.1.10, port 50000',
		'www.example.com, port 443'
	]);
	expect(cells(t)[0]?.at(-1)).toBe('kept');
});

test('lists of numbers over time have a row for each step', () => {
	const start = '2026-12-26T14:00:00Z';
	const usual = tableOf(
		pin(
			'getUsual',
			{ value: [1200, null], usual: [1100, 1250], low: [900], start, step: 3600, weeks: 4 },
			{ measure: 'flows' }
		)
	);
	expect(heads(usual)).toEqual(['Time', 'Value', 'Usual', 'Low']);
	expect(usual.columns[1]?.measure).toBe('flows');
	expect(cells(usual)).toEqual([
		[Date.parse(start), 1200, 1100, 900],
		[Date.parse(start) + 3600_000, null, 1250, null]
	]);
	const line = tableOf(
		pin('getInterfacePage', { start, step: 300, flow_in: [5], counter_in: [], in: { p95: 5 } })
	);
	expect(heads(line)).toEqual(['Time', 'Flow in']);
	expect(line.columns[1]?.measure).toBe('bits_per_second');
});

test('the hops of a path are there, for both ways', () => {
	const hop = { router, bytes: 912_345_678, share: 1, sure: true };
	const path = tableOf(
		pin('getPath', {
			out: { hops: [hop] },
			in: { hops: [hop] },
			differ: true,
			changes: [{ at: 'x' }]
		})
	);
	expect(cells(path).map((r) => r.slice(0, 2))).toEqual([
		['s01-wan-r01', 'Out'],
		['s01-wan-r01', 'In']
	]);
	expect(cells(path)[0]).toContain('912 MB');
});

test('a path by gateway is the table of its page, and an older pin with gateways inside is as it was', () => {
	const end = { kind: 'interface', id: '1', name: 'Te0/0/0' };
	const hop = { router, site, in_interface: end, out_interface: end, bytes: 5, sure: true };
	const gateway = { gateway: { ...site, name: 'DC1' }, bytes: 5, share: 0.6, hops: [hop] };
	const pinned = tableOf(pin('getPathGateways', { out: [gateway], in: [] }));
	expect(heads(pinned).slice(0, 4)).toEqual(['Way', 'Gateway', 'Its part', 'Router']);
	expect(cells(pinned)).toEqual([
		['Out', 'DC1', '60%', 's01-wan-r01', 'S01', 'Te0/0/0', 'Te0/0/0', 5, '1'],
		['In', 'Not divided, or not seen', '', '', '', '', '', '', '']
	]);
	const way = { hops: [hop, hop], inferred: '' };
	const old = { out: { ...way, gateways: [gateway] }, in: way, changes: [] };
	expect(tableOf(pin('getPath', old))).toEqual(tableOf(pin('getPath', { ...old, out: way })));
	expect(heads(tableOf(pin('getPath', old)))).not.toContain('Gateway');
});

test('a grid says the worst share of each row, and what is not known is no 0', () => {
	const loss = tableOf(
		pin('getLoss', {
			routers: [
				{ router, lost: [0, 0.02, null] },
				{ router, lost: [null] }
			]
		})
	);
	expect(heads(loss)).toEqual(['Router', 'Most lost']);
	expect(cells(loss)).toEqual([
		['s01-wan-r01', '2.0%'],
		['s01-wan-r01', 'no data']
	]);
	const coverage = tableOf(pin('getCoverage', { sites: [{ site, out: [1, 0.5], in: [null] }] }));
	expect(cells(coverage)).toEqual([['S01', '50%', 'no data']]);
});

test('the lists of Internet have the columns of their page, and only the sites that a pin is about', () => {
	const side = (out: number): Partial<Schema['Answer']> => ({
		columns: ['far.provider'],
		rows: [{ key: [{ id: '7', name: 'Example cloud' }], in: 1, out }],
		rest: { count: 0, row: { key: [], in: 0, out: 0 } },
		total: { key: [], in: 1, out }
	});
	const both = tableOf(pin('getBothSides', { inside: side(5), outside: side(9) }));
	expect(heads(both)).toEqual([
		'Provider',
		'In, inside',
		'In, outside',
		'Out, inside',
		'Out, outside'
	]);
	expect(cells(both)[0]).toEqual(['Example cloud', 1, 1, 5, 9]);
	const gains = { site, why: 'Half of its circuit', internet_p95: 5e7, way: 'in', rate: 1e8 };
	const exits = tableOf(pin('getSiteExits', { items: [gains], own: [site, router, site] }));
	expect(cells(exits)).toEqual([['S01', 'Half of its circuit', 5e7, 'in', 1e8, null]]);
	const server = { name: 'www', public_address: '203.0.113.5', public_port: 443 };
	const joined = { server: { ...server, server_address: '198.18.9.5', server_port: 0 } };
	expect(cells(tableOf(pin('getServersJoined', { items: [joined] })))[0]?.slice(0, 3)).toEqual([
		'www',
		'203.0.113.5 : 443',
		'198.18.9.5'
	]);
});

test('a pin shows the part of the answer that its panel showed', () => {
	const end = { name: 'pc-1.example.com', address: '198.18.1.1' };
	const contact = (verdict: string) => ({
		host: end,
		far: end,
		watch: { class: 'threat', prefix: '203.0.113.0/24' },
		verdict
	});
	const items = [contact('tried'), contact('blocked')];
	const shown = (source: Pin['source'], all: object[], visual: string) =>
		cells(tableOf({ ...pin(source, { items: all }), visual }));
	expect(shown('listContacts', items, 'table')).toHaveLength(2);
	expect(shown('listContacts', items, 'through')).toEqual([]);
	expect(shown('listContacts', items, 'tried').map((r) => r[0])).toEqual([
		'Tried, and was stopped'
	]);
	const fresh = (new_host: boolean) => ({
		host: end,
		far: end,
		network: site,
		new_host,
		category: site
	});
	const news = [fresh(true), fresh(false)];
	expect(shown('listNewDestinations', news, 'table')).toHaveLength(2);
	expect(shown('listNewDestinations', news, 'known-hosts').map((r) => r[2])).toEqual(['no']);
	const way = { rate: 1e9, p95: 3e8, peak: 9e8, average: 1e8 };
	const use = (name: string, backup: boolean) => ({
		circuit: { name, backup, internet: false },
		site,
		in: way,
		out: way
	});
	const two = [use('S01 main', false), use('S01 backup', true)];
	expect(shown('listCircuitUse', two, 'table')).toHaveLength(2);
	expect(shown('listCircuitUse', two, 'pairs')).toEqual([['S01', 'S01 main', 'S01 backup', '50%']]);
});

test('the pairs beside a matrix are a list in a pin too, and not the matrix again', () => {
	const row = (from: string, to: string, out: number) => ({
		key: [
			{ id: `10${from}`, name: `S0${from}` },
			{ id: `10${to}`, name: `S0${to}` }
		],
		in: 0,
		out
	});
	const answer = {
		measure: 'bytes',
		columns: ['src.site', 'dst.site'],
		rows: [row('1', '2', 5), row('2', '1', 2), row('3', '1', 90)],
		rest: { count: 0, row: { key: [], in: 0, out: 0 } },
		info: { coverage: { status: 'complete' } }
	};
	const p = { ...pin('query', answer), visual: 'pairs' };
	expect(lookOfPin(p)).toBeNull();
	expect(cells(tableOf(p)).map((r) => r.slice(0, 2).toSorted())).toEqual([
		['S01', 'S03'],
		['S01', 'S02']
	]);
});

test('a pinned series has the times of the answer when the clocks change', () => {
	const starts = ['2026-10-31T04:00:00Z', '2026-11-01T04:00:00Z', '2026-11-02T05:00:00Z'];
	const answer = { start: starts[0], starts, step: 86_400, flow_in: [1, 2, 3] };
	expect(tableOf(pin('getInterfacePage', answer)).rows.map((r) => r.cells[0])).toEqual(
		starts.map((t) => Date.parse(t))
	);
});

test('a pinned list has the numbers of its page: the use of a circuit, and the kind of a watched range', () => {
	const way = { rate: 1e9, p95: 3e8, peak: 9e8 };
	const use = { circuit: { name: 'S01 main' }, site, in: way, out: { ...way, p95: null } };
	expect(cells(tableOf(pin('listCircuitUse', { items: [use] })))).toEqual([
		['S01 main', 'S01', 1e9, 3e8, 9e8, 1e9, null, 9e8]
	]);
	const end = { name: 'pc-1.example.com', address: '198.18.1.1' };
	const watch = { class: 'threat', prefix: '203.0.113.0/24', reason: 'Example' };
	const contact = { host: end, far: end, watch, verdict: 'tried', why: '', direction: 'out' };
	expect(cells(tableOf(pin('listContacts', { items: [contact] })))[0]).toContain('threat');
	const fan = { host: end, hosts: 5, bytes: 7, usual: 1, usual_bytes: 2, at: '' };
	expect(heads(tableOf(pin('listFanOut', { items: [fan] })))).toContain('Ports');
	expect(cells(tableOf(pin('listFanOut', { items: [fan] }, { order: 'bytes' })))[0]?.[2]).toBe(7);
	const both = { near: site, far: site, out: [router], in: [], bytes: 9 };
	expect(cells(tableOf(pin('listPathDifferences', { items: [both] })))[0]).toContain('s01-wan-r01');
});
