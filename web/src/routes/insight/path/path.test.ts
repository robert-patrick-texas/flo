import { describe, expect, it } from 'vitest';
import { headline, ofPath, places, type Path } from './path.ts';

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
		sure: id !== '9',
		beside: id === '7',
		only: false
	}))
});
const path = (out: Path['out'], back: Path['in'], differ: boolean | null): Path =>
	({
		out,
		in: back,
		differ,
		changes: [],
		info: { coverage: { status: 'complete' } }
	}) as unknown as Path;

describe('a path', () => {
	it.each<[string, Path, string]>([
		[
			'the same',
			path(way('1', '2'), way('2', '1'), false),
			'both ways take the same routers for most of the traffic'
		],
		[
			'another one',
			path(way('1', '2'), way('3', '1'), true),
			'much of the traffic takes other routers on the way back'
		],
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

	it('says nothing of a period without data', () => {
		const blank = { ...path(way(), way(), null), info: { coverage: { status: 'none' } } };
		expect(headline(blank as Path)).toBe('nothing is known of this period');
	});

	it('puts hops that stand beside each other in one place', () => {
		const shown = (...routers: string[]) =>
			places(way(...routers)).map((p) => p.map((h) => h.router.id).join('+'));
		expect(shown('1', '7', '7', '2')).toEqual(['1+7+7', '2']);
		expect(shown('7', '1')).toEqual(['7', '1']);
		expect(shown()).toEqual([]);
	});

	it('has a row for each hop, and says which place is a guess', () => {
		const rows = ofPath(path(way('1', '9', '2', '7'), way('1'), true)).rows.map((r) => r.cells);
		expect(rows.map((r) => [r[0], r[1], r[6]])).toEqual([
			['Out', 'router-1', '1'],
			['Out', 'router-9', '2, a guess'],
			['Out', 'router-2', '3, side by side'],
			['Out', 'router-7', '3, side by side'],
			['In', 'router-1', '1']
		]);
	});
});
