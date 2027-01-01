import { describe, expect, it } from 'vitest';
import { byHosts, fromInside, hasOutside, hasWays, isLong, ownsPage } from './ways.ts';

describe('the selection', () => {
	const field = (terms: ReturnType<typeof fromInside>) => terms.map((t) => t.field);
	const site = { field: 'site', values: ['114'] };
	it('has an address outside at the far end', () => {
		const host = { field: 'host', values: ['203.0.113.49'] };
		expect(field(fromInside([host, site], '203.0.113.49'))).toEqual([
			'far.host',
			'site',
			'far.scope'
		]);
		const pair = [
			{ field: 'near.host', values: ['203.0.113.49'] },
			{ field: 'far.host', values: ['192.0.2.1'] }
		];
		expect(field(fromInside(pair, '203.0.113.49'))).toEqual(['far.host', 'near.host', 'far.scope']);
		expect(field(fromInside(pair.toReversed(), '198.51.100.9'))).toEqual([
			'far.host',
			'near.host',
			'far.scope'
		]);
	});
	it('owns the in and out of the page, unless a site is chosen beside it', () => {
		const THERE = '203.0.113.49';
		const owns = (...terms: [field: string, value: string, op?: 'not'][]) =>
			ownsPage(
				terms.map(([f, v, op = 'is' as const]) => ({ field: f, op, values: [v] })),
				THERE
			);
		expect(owns(['host', THERE])).toBe(true);
		expect(owns(['near.host', THERE])).toBe(true);
		expect(owns(['host', THERE], ['app', '106'])).toBe(true);
		for (const [f, v] of [
			['site', '114'],
			['region', '4'],
			['site_kind', 'field']
		] as const)
			expect(owns(['host', THERE], [f, v]), f).toBe(false);
		// At the other end a site takes nothing from it, and neither does one that is left out, or the outside itself.
		expect(owns(['host', THERE], ['far.site', '114'])).toBe(true);
		expect(owns(['host', THERE], ['site', '114', 'not'])).toBe(true);
		expect(owns(['host', THERE], ['site', '1'])).toBe(true);
		expect(owns(['site', '1'])).toBe(true);
		for (const f of ['far.host', 'src.host', 'dst.host']) expect(owns([f, THERE]), f).toBe(false);
	});
	it('keeps who started a conversation when the ends change places', () => {
		const near = { field: 'initiator', values: ['near', 'unknown'] };
		const values = (terms: ReturnType<typeof fromInside>) =>
			terms.find((t) => t.field === 'initiator')?.values;
		const host = { field: 'host', values: ['203.0.113.49'] };
		expect(values(fromInside([host, near], '203.0.113.49'))).toEqual(['far', 'unknown']);
		expect(values(fromInside([{ ...host, field: 'far.host' }, near], '203.0.113.49'))).toEqual(
			near.values
		);
		expect(values(byHosts([near], { last: '1h' }).selection ?? [])).toEqual(['far', 'unknown']);
	});
	it('has the outside at the far end, however it is named', () => {
		for (const [f, v] of [
			['site', '1'],
			['near.site', '1'],
			['near.scope', 'internet'],
			['near.provider', '1301'],
			['near.site_kind', 'outside']
		] as const) {
			const terms = [
				{ field: f, values: [v] },
				{ field: 'far.site', values: ['114'] },
				{ field: 'group', values: ['3'] }
			];
			const far = f.replace(/^(near\.)?/, 'far.');
			expect(field(fromInside(terms)), f).toEqual([far, 'near.site', 'near.group', 'far.scope']);
		}
		// Such a list only narrows: it says of no end that it is near.
		const list = [{ field: 'provider', values: ['1301'] }, site];
		expect(field(fromInside(list))).toEqual(['provider', 'site', 'far.scope']);
	});
	it('leaves what fits either end as it is', () => {
		const terms = ['provider', 'port', 'far.port'].map((f) => ({ field: f, values: ['443'] }));
		const q = byHosts(fromInside(terms), { last: '1h' });
		expect(field(q.selection ?? []).join(' ')).toBe('provider port near.port near.scope');
	});
	it('asks for the hosts from the outside', () => {
		const q = byHosts(fromInside([site, { field: 'app', values: ['106'] }]), { last: '1h' });
		expect(q.selection?.map((t) => t.field)).toEqual(['far.site', 'app', 'near.scope']);
	});
	it('has no gateways for one router or a size', () => {
		expect(hasWays([site])).toBe(true);
		expect(hasWays([{ field: 'router', values: ['1'] }])).toBe(false);
		expect(hasWays([{ field: 'bytes', op: 'over', values: ['9'] }])).toBe(false);
	});
	it('reads a lot over a long period, unless it is about one address', () => {
		const week = { last: '7d' };
		const host = (v: string) => [site, { field: 'far.address', values: [v] }];
		expect(isLong([site], week)).toBe(true);
		expect(isLong([], { last: '49h' })).toBe(true);
		expect(isLong([], { from: '2026-12-01T00:00:00Z', to: '2026-12-04T00:00:00Z' })).toBe(true);
		expect(isLong([], { preset: 'today-and-yesterday' })).toBe(false);
		expect(isLong([], { last: '24h' })).toBe(false);
		expect(isLong(host('203.0.113.49'), week)).toBe(false);
		expect(isLong(host('203.0.113.0/24'), week)).toBe(true);
		expect(isLong([{ field: 'host', op: 'not', values: ['203.0.113.49'] }], week)).toBe(true);
	});
	it('names something outside', () => {
		for (const [f, v, want] of [
			['far.provider', '1301', true],
			['provider', '0', false],
			['far.site', '1', true],
			['far.site', '101', false],
			['far.scope', 'internet', true],
			['scope', 'internet', true],
			['site', '1', true],
			['site', '114', false],
			['far.host', '203.0.113.49', true],
			['far.address', '203.0.113.0/24', true],
			['far.range', '1', true],
			['far.organization', '1', true],
			['far.label', '1', true],
			['group', '3', true],
			['near.group', '3', false],
			['near.range', '1', false],
			['src.scope', 'internet', false]
		] as const)
			expect(hasOutside([{ field: f, values: [v] }]), f).toBe(want);
	});
});
