import { expect, test } from 'vitest';
import { below, holders, tree } from './tree.ts';

const org = (id: number, code: string, parent_id: number | null = null) => ({
	id,
	code,
	parent_id
});

test('each parent, then its members, and nothing goes missing', () => {
	const all = [
		org(1, 'ops'),
		org(2, 'ops-field', 1),
		org(3, 'a'),
		org(4, 'lost', 99),
		org(5, 'x', 6),
		org(6, 'y', 5)
	];
	expect(tree(all).map((t) => [t.of.code, t.depth])).toEqual([
		['a', 0],
		['lost', 0],
		['ops', 0],
		['ops-field', 1],
		['x', 0],
		['y', 1]
	]);
});

test('one cannot belong to itself or to what is below it', () => {
	const all = [org(1, 'a'), org(2, 'b', 1), org(3, 'c', 2), org(4, 'd')];
	expect([...below(all, 1)].sort()).toEqual([1, 2, 3]);
	expect([...below(all, 4)]).toEqual([4]);
});

test('a group that holds this one through another, also by leaving it out', () => {
	const g = (id: number, inn: number[] = [], out: number[] = []) => ({
		id,
		includes: { groups: inn },
		excludes: { groups: out }
	});
	expect([...holders([g(1), g(2, [1]), g(3, [], [2]), g(4)], 1)].sort()).toEqual([1, 2, 3]);
});
