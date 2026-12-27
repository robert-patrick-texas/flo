import { describe, expect, it } from 'vitest';
import { headline, ofPath, onlyIn, type Path } from './path.ts';

const ref = (kind: string, id: string) => ({ kind, id, name: `${kind}-${id}` });
const way = (...routers: string[]): Path['out'] => ({
	inferred: '',
	hops: routers.map((id) => ({
		router: ref('router', id),
		site: ref('site', '101'),
		in_interface: ref('interface', '1'),
		out_interface: ref('interface', '2'),
		bytes: 10,
		share: 1,
		sure: id !== '9'
	}))
});
const path = (out: Path['out'], back: Path['in'], differ: boolean | null): Path =>
	({ out, in: back, differ, changes: [] }) as unknown as Path;

describe('a path', () => {
	it.each<[string, Path, string]>([
		['the same', path(way('1', '2'), way('2', '1'), false), 'both ways take the same routers'],
		['another one', path(way('1', '2'), way('3', '1'), true), 'the way back takes other routers'],
		[
			'not known',
			path(way('1', '2'), way('2'), null),
			'flo cannot tell whether both ways are the same'
		],
		['one way', path(way('1'), way(), null), 'no router saw the way back'],
		['the way back only', path(way(), way('1'), null), 'only the way back was seen'],
		['nothing', path(way(), way(), null), 'no router saw this traffic']
	])('says %s', (_, p, want) => {
		expect(headline(p)).toBe(want);
	});

	it('marks a router of one way only where the ways are known to differ', () => {
		expect([...onlyIn(path(way('1', '2'), way('3', '1'), true), 'out')]).toEqual(['2']);
		expect([...onlyIn(path(way('1', '2'), way('3', '1'), true), 'in')]).toEqual(['3']);
		expect(onlyIn(path(way('1', '2'), way('1'), null), 'out').size).toBe(0);
	});

	it('has a row for each hop, and says which place is a guess', () => {
		const rows = ofPath(path(way('1', '9'), way('1'), true)).rows.map((r) => r.cells);
		expect(rows.map((r) => [r[0], r[1], r[6]])).toEqual([
			['Out', 'router-1', '1'],
			['Out', 'router-9', '2, a guess'],
			['In', 'router-1', '1']
		]);
	});
});
