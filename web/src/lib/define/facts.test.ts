import { expect, test } from 'vitest';
import { differences, groupFacts, labelFacts, organizationFacts } from './facts.ts';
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
