import { describe, expect, it } from 'vitest';
import type { Schema } from '#lib/api/client.ts';
import {
	blank,
	countsAgain,
	lineOf,
	otherEnd,
	several,
	short,
	tunnelsOf,
	type Connection
} from '#lib/admin/connections.ts';
import {
	headline,
	insideTerm,
	linesOf,
	nameOf,
	needsLook,
	rateOf,
	rowsOf,
	shareWords,
	type Answer,
	type Compared
} from './tunnels.ts';

const ways = (i: number | null, o: number | null) => ({
	in: i,
	out: o,
	packets_in: i,
	packets_out: o
});
const compared = (
	id: number,
	kind: Schema['ConnectionKind'],
	more: Partial<Compared> = {}
): Compared => ({
	connection: { kind: 'connection', id: String(id), name: `C${id}` },
	kind,
	fit: 'fits',
	text: '',
	outside: ways(1, 1),
	inside: ways(1, 1),
	wraps: [],
	added: null,
	expected: null,
	addresses: 1,
	findings: [],
	tunnels: [],
	...more
});
const answer = (items: Compared[]): Answer =>
	({ items, total: items.length, look: items.filter(needsLook).length }) as unknown as Answer;
const partner = {
	id: 5,
	name: 'Example partner',
	kind: 'partner',
	site_id: null,
	ranges: ['192.0.2.40/32'],
	tunnels: [
		{
			id: 7,
			outside: ['203.0.113.92'],
			other_end: ['198.51.100.44/32'],
			provider_id: null,
			ends_at_id: 201,
			ends_at: { kind: 'site', id: '201', name: 'DC1' },
			use: 'main'
		},
		{
			id: 8,
			outside: ['203.0.113.108', '2001:db8::1'],
			other_end: [],
			provider_id: null,
			ends_at_id: null,
			use: 'backup',
			ports: ['udp/10000']
		}
	]
} as unknown as Connection;

describe('the page', () => {
	it('says how many need a look', () => {
		const look = compared(2, 'vpn', { fit: 'less' });
		const finding = compared(3, 'partner', {
			findings: [{ kind: 'silent', since: null, bytes: null, text: 'Silent' }]
		});
		expect(headline(answer([]))).toBe('No VPN and no partner yet');
		expect(headline(answer([compared(1, 'vpn')]))).toBe('The connection fits');
		expect(headline(answer([compared(1, 'vpn'), compared(4, 'vpn')]))).toBe(
			'All 2 connections fit'
		);
		expect(headline(answer([look, compared(1, 'vpn')]))).toBe('1 of 2 connections needs a look');
		expect(headline(answer([look, finding, compared(1, 'vpn')]))).toBe(
			'2 of 3 connections need a look'
		);
		expect(headline(answer([compared(1, 'vpn', { fit: 'not-counted' })]))).toBe(
			'flo is counting the tunnels'
		);
	});
	it('puts the kinds together, and keeps those to look at first in each', () => {
		const all = [
			compared(3, 'partner', { fit: 'less' }),
			compared(2, 'vpn', { fit: 'more' }),
			compared(5, 'partner'),
			compared(1, 'vpn')
		];
		const rows = rowsOf(answer(all), [partner]);
		expect(rows.map((r) => r.id)).toEqual([2, 1, 3, 5]);
		expect(rows.map((r) => r.typed?.name)).toEqual([
			undefined,
			undefined,
			undefined,
			'Example partner'
		]);
	});
	it('never makes 0 of what is not known', () => {
		const info = { from: '2026-12-26T10:00:00Z', to: '2026-12-26T10:00:08Z' };
		expect(rateOf(ways(1000, 500), info)).toBe(1500);
		expect(rateOf(ways(null, 500), info)).toBeNull();
		expect(rateOf(ways(0, 0), info)).toBe(0);
		expect(rateOf(ways(1, 1), { from: info.to, to: info.to })).toBeNull();
	});
	it('says a share once where in and out are the same', () => {
		const share = (i: number | null, o: number | null) =>
			shareWords({ tunnel: 1, outside: ways(1, 1), share_in: i, share_out: o, last: null });
		expect(share(0.61, 0.61)).toBe('61%');
		expect(share(1, 0)).toBe('100% in, 0% out');
		expect(share(null, 1)).toBe('0% in, 100% out');
		expect(share(null, null)).toBeNull();
	});
	it('draws the inside and each tunnel, and leaves a gap open', () => {
		const now = compared(5, 'partner', {
			points: { in: [1, null], out: [2, 3] },
			tunnels: [
				{
					tunnel: 8,
					outside: ways(1, 1),
					share_in: 1,
					share_out: 1,
					last: null,
					points: { in: [4, 5], out: [6, null] }
				}
			]
		});
		const row = { id: 5, now, typed: partner };
		expect(linesOf(row, 'both')).toEqual([
			{ name: 'Inside', slot: null, values: [3, null] },
			{ name: 'Outside: Backup, 203.0.113.108', slot: 1, values: [10, null] }
		]);
		expect(linesOf(row, 'out')[1]?.values).toEqual([6, null]);
	});
	it('asks about the inside from the right end', () => {
		expect(insideTerm(partner)).toEqual({ field: 'far.address', values: ['192.0.2.40/32'] });
		expect(insideTerm({ ...partner, kind: 'vpn' })).toEqual({
			field: 'near.address',
			values: ['192.0.2.40/32']
		});
		expect(insideTerm({ ...partner, site_id: 105 })).toEqual({
			field: 'near.site',
			values: ['105']
		});
	});
});

describe('the form', () => {
	it('gives back what it was given', () => {
		const lines = partner.tunnels.map(lineOf);
		expect(tunnelsOf(lines)).toEqual([
			{
				id: 7,
				outside: ['203.0.113.92'],
				other_end: ['198.51.100.44/32'],
				provider_id: null,
				ends_at_id: 201,
				use: 'main',
				ports: []
			},
			{
				id: 8,
				outside: ['203.0.113.108', '2001:db8::1'],
				other_end: [],
				provider_id: null,
				ends_at_id: null,
				use: 'backup',
				ports: ['udp/10000']
			}
		]);
		expect(countsAgain(partner, { tunnels: tunnelsOf(lines) })).toBe(false);
		const [first] = lines;
		if (first) first.ends = '202';
		expect(countsAgain(partner, { tunnels: tunnelsOf(lines) })).toBe(false); // only a word for people
		if (first) first.outside = '203.0.113.93';
		expect(countsAgain(partner, { tunnels: tunnelsOf(lines) })).toBe(true);
		expect(countsAgain(undefined, { tunnels: tunnelsOf([blank()]) })).toBe(true);
	});
	it('begins a second tunnel as the backup of a main one, with the same other end', () => {
		const second = blank(partner.tunnels.map(lineOf)[0]);
		expect([second.use, second.other, second.outside]).toEqual(['backup', '198.51.100.44/32', '']);
		expect(tunnelsOf([second])[0]?.use).toBe('any'); // alone it is no backup
	});
	it('reads several addresses, however they are typed', () => {
		expect(several(' 192.0.2.1,\n2001:db8::1;  192.0.2.0/24 ')).toEqual([
			'192.0.2.1',
			'2001:db8::1',
			'192.0.2.0/24'
		]);
		expect(['192.0.2.1/32', '192.0.2.0/24', '2001:db8::1/128', '2001:db8::/32'].map(short)).toEqual(
			['192.0.2.1', '192.0.2.0/24', '2001:db8::1', '2001:db8::/32']
		);
	});
	it('names the other end', () => {
		expect(partner.tunnels.map(otherEnd)).toEqual(['198.51.100.44', 'anybody']);
		expect(partner.tunnels.map(nameOf)).toEqual(['Main, DC1', 'Backup, 203.0.113.108']);
	});
});
