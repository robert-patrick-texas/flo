import { expect, test } from 'vitest';
import type { Server } from '#lib/admin/enterprise.ts';
import type { Schema } from '#lib/api/client.ts';
import { alsoAt, byOrganization, bySite, entriesOf, filterOf, nothing, sizeOf } from './groups.ts';

const site = (id: string, name: string): Schema['Ref'] => ({ kind: 'site', id, name });
const [dc1, dc2, unknown] = [site('201', 'DC1'), site('202', 'DC2'), site('2', 'not known')];
const server = (id: number, name: string, ...at: Schema['Ref'][]): Server => ({
	id,
	revision: 1,
	name,
	slug: name,
	entries: at.map((s, i) => ({
		range: `192.0.2.${id + i}`,
		protocol: 0,
		public: 'no',
		source: 'flo',
		site: s,
		tags: {},
		class: 'internal'
	})),
	source: 'flo',
	changed_at: '2026-12-20T14:00:00Z',
	bytes_day: 1,
	counted_since: null,
	counting: false,
	reached: 0
});

test('a server at two sites stands under both, with the addresses of each', () => {
	const groups = bySite([
		server(1, 'Payroll', dc1, dc1, dc2),
		server(9, 'Lost', unknown),
		server(8, 'Empty')
	]);
	expect(groups.map((g) => [g.name, g.rows.map((r) => r.name)])).toEqual([
		['DC1', ['Payroll']],
		['DC2', ['Payroll']],
		['No site', ['Lost', 'Empty']]
	]);
	const [one, two, none] = groups.map((g) => g.rows[0]!);
	expect(entriesOf(one!)).toHaveLength(2);
	expect(alsoAt(one!)).toBe('Also at DC2');
	expect(entriesOf(two!).map((e) => e.range)).toEqual(['192.0.2.3']);
	expect(alsoAt(none!)).toBe('');
	// The row of the whole server has all of them.
	expect(alsoAt(server(1, 'Payroll', dc1, dc2))).toBe('');
});

test('sites stand in the order of their numbers', () => {
	const at = (name: string, id: string) => server(1, 'A', site(id, name));
	expect(bySite([at('S10', '110'), at('S9', '109')]).map((g) => g.name)).toEqual(['S9', 'S10']);
});

test('by the organization of the first address, and those without one last', () => {
	const a = server(1, 'A', dc1);
	const b = server(2, 'B', dc1);
	b.entries[0]!.organization = { kind: 'organization', id: '7', name: 'Operations' };
	expect(byOrganization([a, b]).map((g) => g.name)).toEqual(['Operations', 'No organization']);
});

test('the head of a group never says 0 for what is not counted', () => {
	expect(sizeOf(84, 9.41e12, 'Not known')).toBe('84 servers, 9.41 TB in the past day');
	expect(sizeOf(1, null, 'Being counted')).toBe('1 server, traffic being counted');
	expect(sizeOf(1, null, 'Not known')).toBe('1 server, traffic not known');
	expect(sizeOf(2, undefined, 'Not known')).toBe('2 servers');
});

test('each choice of "Show" is a filter of the API', () => {
	expect(filterOf('', 'all')).toEqual({});
	expect(filterOf('pay', 'finding')).toEqual({ find: 'pay', public: 'finding' });
	expect(filterOf('', 'not-public')).toEqual({ public: 'no' });
	expect(filterOf('', 'ended')).toEqual({ ended: true });
});

test('an empty list says why, and what this person can do', () => {
	expect(nothing('', 'all', 'admin')).toBe('No server is in use. Add one, or import a file.');
	expect(nothing('', 'all', 'operator')).toBe('No server is in use. Add one.');
	expect(nothing('', 'all', 'read-only')).toBe(
		'No server is in use. Operators and admins can add one.'
	);
	expect(nothing('pay', 'all', 'admin')).toBe(
		'No server fits "pay". One that has ended stands under Show, Ended.'
	);
	expect(nothing('pay', 'ended', 'admin')).toBe('No server fits "pay".');
	expect(nothing('', 'ended', 'admin')).toBe('No server has ended.');
});
