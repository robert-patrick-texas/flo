import { expect, test } from 'vitest';
import {
	classSection,
	differences,
	groupFacts,
	labelFacts,
	organizationFacts,
	tagFacts
} from './facts.ts';
import { GROUP, LABEL } from './kinds.ts';

const name = (kind: string, id: number): string => `${kind} ${id}`;

test('only what differs, with what came and what went', () => {
	const before = { name: 'Voice', ranges: ['192.0.2.0/25', '192.0.2.128/26'], enabled: true };
	const after = { ...before, name: 'Phones', ranges: ['192.0.2.128/26', '2001:db8::/64'] };
	expect(differences(labelFacts(before), labelFacts(after))).toEqual([
		{ name: 'Name', before: 'Voice', after: 'Phones' },
		{ name: 'Ranges', added: ['2001:db8::/64'], removed: ['192.0.2.0/25'] }
	]);
	expect(differences(labelFacts(before), labelFacts({ ...before }))).toEqual([]);
	const off = differences(labelFacts(before), labelFacts({ ...before, enabled: false }));
	expect(off).toEqual([{ name: 'State', before: 'In use', after: 'Disabled' }]);
});

test('a group says what it holds, by name', () => {
	const group = {
		name: 'Partners',
		includes: { enterprise: true, labels: [101] },
		excludes: { groups: [100] },
		enabled: true
	};
	const facts = groupFacts(group, name);
	expect(facts[1]?.list).toEqual(['Enterprise addresses', 'label 101']);
	expect(facts[2]?.list).toEqual(['group 100']);
});

test('no parent is nothing, and not number 0', () => {
	const ops = { code: 'ops', name: 'Operations', parent_id: null, enabled: true };
	expect(
		differences(organizationFacts(ops, name), organizationFacts({ ...ops, parent_id: 7 }, name))
	).toEqual([{ name: 'Belongs to', before: 'nothing', after: 'organization 7' }]);
});

test('an empty list, false and no list are the same input', () => {
	const bare = GROUP.input({ name: 'A', includes: {}, excludes: {}, enabled: true });
	const full = {
		name: 'A',
		note: '',
		includes: { enterprise: false, sites: [] },
		excludes: {},
		enabled: true
	};
	expect(JSON.stringify(GROUP.input(full))).toBe(JSON.stringify(bare));
	const stored = { ...LABEL.blank(), id: 3, revision: 2, slug: 'x', used_by: [] };
	expect(Object.keys(LABEL.input(stored))).toEqual(['name', 'ranges', 'enabled']);
});

test('what only goes away is a difference, and thousands of ranges take no time', () => {
	const range = (i: number): string => `198.${18 + (i >> 16)}.${(i >> 8) & 255}.${i & 255}/32`;
	const ranges = Array.from({ length: 60_000 }, (_, i) => range(i));
	const before = { name: 'Voice', ranges, enabled: true };
	const began = performance.now();
	expect(
		differences(labelFacts(before), labelFacts({ ...before, ranges: ranges.slice(1) }))
	).toEqual([{ name: 'Ranges', added: [], removed: [range(0)] }]);
	expect(performance.now() - began).toBeLessThan(2000);
});

test('a change in any value of a rule is shown, and not only in the first ones', () => {
	const values = (n: number, last: string): string[] => [
		...Array.from({ length: n }, (_, i) => `198.18.${i}.0/24`),
		last
	];
	const tag = (prefixes: string[], ports: string[]) =>
		tagFacts({ name: 'A', rules: [{ prefixes, ports }], enabled: true }, name);
	const before = tag(values(4, '198.18.5.0/24'), ['1', '2', '3', '4', '5', '6', '7']);
	expect(
		differences(before, tag(values(4, '203.0.113.0/24'), ['1', '2', '3', '4', '5', '6', '7']))
	).toHaveLength(1);
	expect(
		differences(before, tag(values(4, '198.18.5.0/24'), ['1', '2', '3', '4', '5', '6', '8']))
	).toHaveLength(1);
});

test('the end of a tag has its year when that is not this one, and its zone', () => {
	const tag = (to: string) => tagFacts({ name: 'A', rules: [{}], enabled: true, to }, name);
	const [now] = [new Date().getUTCFullYear()];
	const [change] = differences(tag(`${now}-12-31T10:00:00Z`), tag(`${now + 1}-12-31T10:00:00Z`));
	expect(change?.after).toContain(`Dec 31, ${now + 1}, 10:00 UTC`);
	expect(change?.before).not.toBe(change?.after);
});

test('a class that nobody can choose any more keeps its name', () => {
	const sent: string[][] = [];
	const section = classSection(['internet', 'threat'], (c) => sent.push(c));
	expect(section.options?.map((o) => o.name)).toEqual(['Extranet', 'Internal', 'Internet']);
	expect(section.chosen.map(section.of)).toEqual(['Internet', 'threat']);
	section.set([0, ...section.chosen]);
	expect(sent).toEqual([['extranet', 'internet', 'threat']]);
});
