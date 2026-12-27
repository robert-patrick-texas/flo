/** The words and the numbers of the page Path. */
import type { Schema } from '#lib/api/client.ts';
import type { Numbers } from '#lib/table/numbers.ts';

export type Path = Schema['PathAnswer'];
type Ref = Schema['Ref'];

const idsOf = (w: Schema['PathWay']): Set<string> => new Set(w.hops.map((h) => h.router.id));

/** The routers of one way that the other one does not have. None while flo does not know whether the ways differ. */
export function onlyIn(p: Path, way: 'in' | 'out'): Set<string> {
	if (p.differ !== true) return new Set();
	const other = idsOf(p[way === 'in' ? 'out' : 'in']);
	return new Set([...idsOf(p[way])].filter((id) => !other.has(id)));
}

/** The answer in one line. "Not known" is never "the same". */
export function headline(p: Path): string {
	if (p.out.hops.length + p.in.hops.length === 0) return 'no router saw this traffic';
	if (p.in.hops.length === 0) return 'no router saw the way back';
	if (p.out.hops.length === 0) return 'only the way back was seen';
	if (p.differ === null) return 'flo cannot tell whether both ways are the same';
	return p.differ ? 'the way back takes other routers' : 'both ways take the same routers';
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
			p[way].hops.map((h, i) => ({
				cells: [
					way === 'out' ? 'Out' : 'In',
					h.router.name,
					h.site.name,
					h.in_interface.name,
					h.out_interface.name,
					h.bytes,
					h.sure ? `${i + 1}` : `${i + 1}, a guess`
				]
			}))
		)
	};
}
