/** The words and the numbers of the page Path. */
import type { Schema } from '#lib/api/client.ts';
import type { Numbers } from '#lib/table/numbers.ts';

export type Path = Schema['PathAnswer'];
type Ref = Schema['Ref'];

type Hop = Schema['Hop'];

/** The places of one way in their order. Hops that stand beside each other share one: no packet crossed both. */
export function places(w: Schema['PathWay']): Hop[][] {
	const out: Hop[][] = [];
	for (const h of w.hops) {
		const last = out.at(-1);
		if (h.beside && last) last.push(h);
		else out.push([h]);
	}
	return out;
}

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

/** Every hop as a row, for the table and the file. */
export function ofPath(p: Path): Numbers {
	return {
		columns: [
			{ name: 'Way' },
			{ name: 'Router' },
			{ name: 'Site' },
			{ name: 'From interface' },
			{ name: 'To interface' },
			{ name: 'Traffic', measure: 'bytes' },
			{ name: 'Its place' }
		],
		rows: (['out', 'in'] as const).flatMap((way) =>
			places(p[way]).flatMap((place, i) =>
				place.map((h) => ({
					cells: [
						way === 'out' ? 'Out' : 'In',
						h.router.name,
						h.site.name,
						h.in_interface.name,
						h.out_interface.name,
						h.bytes,
						`${i + 1}${h.sure ? '' : ', a guess'}${place.length > 1 ? ', side by side' : ''}`
					]
				}))
			)
		)
	};
}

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
		cells: [x.near.name, x.far.name, names(x.out), names(x.in), x.bytes]
	}))
});
