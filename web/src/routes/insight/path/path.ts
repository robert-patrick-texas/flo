/** The words and the numbers of the page Path. */
import type { Schema } from '#lib/api/client.ts';
import { percent } from '#lib/format.ts';
import type { Column, Numbers } from '#lib/table/numbers.ts';

export type Path = Schema['PathAnswer'];
type Ref = Schema['Ref'];

type Hop = Schema['Hop'];
type GatewayHop = Schema['GatewayHop'];

/** The places of one way in their order. Hops that stand beside each other share one: no packet crossed both. */
export function places<H extends GatewayHop>(hops: readonly H[]): H[][] {
	const out: H[][] = [];
	for (const h of hops) {
		const last = out.at(-1);
		if (h.beside && last) last.push(h);
		else out.push([h]);
	}
	return out;
}

/** The routers of one gateway, with what only the whole way of the same direction says: whether the other direction has this router too. */
export const marked = (hops: readonly GatewayHop[], whole: readonly Hop[]): Hop[] =>
	hops.map((h) => {
		const same = whole.find((w) => w.router.id === h.router.id);
		return { ...h, only: same?.only ?? false, little: same?.little ?? false };
	});

/** The answer in one line. "Not known" is never "the same". */
export function headline(p: Path): string {
	if (p.info.coverage.status === 'none') return 'nothing is known of this period';
	if (p.out.hops.length + p.in.hops.length === 0) return 'no router saw this traffic';
	if (p.in.hops.length === 0) return 'no router saw the way back';
	if (p.out.hops.length === 0) return 'only the way back was seen';
	if (p.differ === null) return 'flo cannot tell whether both ways are the same';
	return p.differ
		? 'much of the traffic takes other routers on the way back'
		: 'both ways take the same routers for most of the traffic';
}

export const names = (refs: readonly Ref[]): string => refs.map((r) => r.name).join(', ');

/**
 * The routers of one way in the list of differences. One that the other way mostly uses is there too, where this way passed it. A list that an
 * older flo pinned to an investigation does not say that.
 */
export const passed = (main: readonly Ref[], little: readonly Ref[] = []): string =>
	names(main) + (little.length > 0 ? `. A little: ${names(little)}` : '');

const HOP: Column[] = [
	{ name: 'Router' },
	{ name: 'Site' },
	{ name: 'From interface' },
	{ name: 'To interface' },
	{ name: 'Traffic', measure: 'bytes' },
	{ name: 'Its place' }
];
const ofHops = (before: string[], hops: readonly GatewayHop[]): Numbers['rows'] =>
	places(hops).flatMap((place, i) =>
		place.map((h) => ({
			cells: [
				...before,
				h.router.name,
				h.site.name,
				h.in_interface.name,
				h.out_interface.name,
				h.bytes,
				`${i + 1}${h.sure ? '' : ', a guess'}${place.length > 1 ? ', side by side' : ''}`
			]
		}))
	);
/** Every router of the whole way as a row, for the table and the file. */
export const ofPath = (p: Path): Numbers => ({
	columns: [{ name: 'Way' }, ...HOP],
	rows: [...ofHops(['Out'], p.out.hops), ...ofHops(['In'], p.in.hops)]
});
/**
 * The same for each gateway: a router has a row for each one that it carried traffic of. A direction that is not divided has a row that says so, or it
 * would look like one without traffic.
 */
export const ofGateways = (g: Schema['PathGateways']): Numbers => {
	const rows = (way: string, all: readonly Schema['PathGateway'][]): Numbers['rows'] =>
		all.length > 0
			? all.flatMap((one) => ofHops([way, one.gateway.name, percent(one.share)], one.hops))
			: [{ cells: [way, 'Not divided, or not seen', '', ...HOP.map(() => '')] }];
	return {
		columns: [{ name: 'Way' }, { name: 'Gateway' }, { name: 'Its part' }, ...HOP],
		rows: [...rows('Out', g.out), ...rows('In', g.in)]
	};
};

export const ofChanges = (p: Path): Numbers => ({
	columns: [{ name: 'When', time: true }, { name: 'Way' }, { name: 'Before' }, { name: 'After' }],
	rows: p.changes.map((c) => ({
		cells: [Date.parse(c.at), c.direction === 'in' ? 'In' : 'Out', names(c.from), names(c.to)]
	}))
});

export const ofDifferences = (all: readonly Schema['PathDifference'][]): Numbers => ({
	columns: [
		{ name: 'Between' },
		{ name: 'And' },
		{ name: 'Out' },
		{ name: 'In' },
		{ name: 'Traffic', measure: 'bytes' }
	],
	rows: all.map((x) => ({
		cells: [
			x.near.name,
			x.far.name,
			passed(x.out, x.out_little),
			passed(x.in, x.in_little),
			x.bytes
		]
	}))
});
