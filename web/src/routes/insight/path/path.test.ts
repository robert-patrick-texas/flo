import { describe, expect, it } from 'vitest';
import { headline, marked, ofDifferences, ofGateways, ofPath, places, type Path } from './path.ts';

type Hop = Path['out']['hops'][number];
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
		only: false,
		little: false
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
			places(way(...routers).hops).map((p) => p.map((h) => h.router.id).join('+'));
		expect(shown('1', '7', '7', '2')).toEqual(['1+7+7', '2']);
		expect(shown('7', '1')).toEqual(['7', '1']);
		expect(shown()).toEqual([]);
	});

	it('names a router that a way passed with little traffic, beside those it mostly uses', () => {
		const one = {
			near: ref('site', '125'),
			far: ref('site', '1'),
			out: [ref('router', '1')],
			out_little: [ref('router', '2'), ref('router', '3')],
			in: [ref('router', '3'), ref('router', '2')],
			in_little: [],
			bytes: 5
		};
		expect(ofDifferences([one]).rows[0]?.cells).toEqual([
			'site-125',
			'site-1',
			'router-1. A little: router-2, router-3',
			'router-3, router-2',
			5
		]);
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

	it('has a row for each router of each gateway', () => {
		const gate = (id: string, ...routers: string[]) => ({
			gateway: ref('site', id),
			bytes: 5,
			share: 0.5,
			hops: way(...routers).hops
		});
		const numbers = ofGateways({
			out: [gate('201', '1', '2'), gate('202', '1', '7')],
			in: [],
			info: path(way(), way(), null).info
		});
		expect(numbers.rows.every((r) => r.cells.length === numbers.columns.length)).toBe(true);
		expect(numbers.columns.map((c) => c.name).slice(0, 4)).toEqual([
			'Way',
			'Gateway',
			'Its part',
			'Router'
		]);
		expect(numbers.rows.map((r) => r.cells.slice(0, 4))).toEqual([
			['Out', 'site-201', '50%', 'router-1'],
			['Out', 'site-201', '50%', 'router-2'],
			['Out', 'site-202', '50%', 'router-1'],
			['Out', 'site-202', '50%', 'router-7'],
			['In', 'Not divided, or not seen', '', '']
		]);
	});

	it('says of a router of a gateway what the whole way says of it', () => {
		const [one, two, three] = way('1', '2', '3').hops as [Hop, Hop, Hop];
		const whole = [one, { ...two, only: true }, { ...three, only: true, little: true }];
		const said = marked(way('3', '2', '1', '4').hops, whole);
		expect(said.map((h) => [h.router.id, h.only, h.little])).toEqual([
			['3', true, true],
			['2', true, false],
			['1', false, false],
			['4', false, false]
		]);
	});
});
