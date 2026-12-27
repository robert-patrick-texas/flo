/** The page with every site: how full its busiest circuit is, the shape of its traffic, and what the page says of all of them. */
import type { Schema } from '../api/client.ts';
import type { Answer } from '../ask/ask.ts';
import { FULL, load, NEARLY } from '../charts/circuit.ts';
import type { Values } from '../charts/series.ts';
import { percent, plural } from '../format.ts';
import type { WallSite } from './data.ts';
import type { Size } from './layout.ts';

type Use = Schema['CircuitUse'];
export type State = 'full' | 'nearly' | 'silent' | 'fine' | 'unknown';
export interface Cell {
	id: string;
	code: string;
	name: string;
	/** Its busiest circuit against its rate: the 95th percentile, as in every list of circuits. null: not measured. */
	share: number | null;
	state: State;
	trend: Values;
	/** "62%", "Silent", "no data". Nothing while the circuits are not known: the line below all cells says that. */
	says: string;
}

/** The fuller way of the busiest circuit. null: no way of any circuit was measured against a known rate. */
function fullest(uses: readonly Use[]): number | null {
	const shares = uses
		.flatMap((u) => [u.in, u.out])
		.flatMap((w) => (w.p95 !== null && w.rate > 0 ? [w.p95 / w.rate] : []));
	return shares.length > 0 ? Math.max(...shares) : null;
}

/** S2, S10, S100. */
const byCode = (a: WallSite, b: WallSite): number =>
	a.code.localeCompare(b.code, 'en', { numeric: true });

/**
 * `uses` undefined: the circuits are not known. A site is silent when one of its routers has stopped and nothing of its newest
 * traffic is there: where another router still counts it, the site itself is not silent.
 */
export function cellsOf(
	sites: readonly WallSite[],
	traffic: Answer | undefined,
	uses: readonly Use[] | undefined
): Cell[] {
	const rows = new Map(traffic?.rows.map((r) => [r.key[0]?.id ?? '', r]));
	const stopped = new Set(traffic?.info.coverage.silent.filter((s) => !s.to).map((s) => s.site.id));
	const bySite = Map.groupBy(uses ?? [], (u) => u.site.id);
	return sites.toSorted(byCode).map((s) => {
		const id = String(s.id);
		const trend = rows.get(id)?.trend ?? [];
		const share = fullest(bySite.get(id) ?? []);
		const silent = stopped.has(id) && trend.at(-1) == null;
		const state = silent ? 'silent' : share === null ? 'unknown' : load(share);
		const says = silent
			? 'Silent'
			: share !== null
				? percent(share)
				: s.routers === 0
					? 'No router'
					: uses
						? 'no data'
						: '';
		return { id, code: s.code, name: s.name, share, state, trend, says };
	});
}

const URGENT: Record<State, number> = { full: 0, silent: 1, nearly: 2, unknown: 3, fine: 4 };
/** The smallest cell whose figure can be read, and the gap between two. */
const CELL: Size = { w: 104, h: 37 };
export const BETWEEN = 5;
export interface Sheet {
	cells: Cell[];
	columns: number;
	rows: number;
}
/**
 * All cells on one page stay in the order of their codes, so that a site is always at the same place. When there are too many,
 * the worst come first, and `turn` says which of the pages is on show.
 */
export function sheetOf(
	cells: readonly Cell[],
	room: Size,
	turn: number
): Sheet & { pages: number } {
	const most = {
		columns: Math.max(1, Math.floor((room.w + BETWEEN) / (CELL.w + BETWEEN))),
		rows: Math.max(1, Math.floor((room.h + BETWEEN) / (CELL.h + BETWEEN)))
	};
	const each = most.columns * most.rows;
	const pages = Math.max(1, Math.ceil(cells.length / each));
	const list =
		pages === 1
			? [...cells]
			: cells
					.toSorted((a, b) => URGENT[a.state] - URGENT[b.state] || (b.share ?? 0) - (a.share ?? 0))
					.slice((turn % pages) * each, ((turn % pages) + 1) * each);
	return { cells: list, pages, ...gridOf(pages === 1 ? list.length : each, most, room) };
}
/** The grid that fills the room with cells about twice and a half as wide as they are high. */
function gridOf(n: number, most: { columns: number; rows: number }, room: Size) {
	let best = { ...most };
	let off = Infinity;
	for (let columns = 1; columns <= most.columns; columns++) {
		const rows = Math.max(1, Math.ceil(n / columns));
		if (rows > most.rows) continue;
		const shape = room.w / columns / (room.h / rows);
		const empty = columns * rows - n;
		const bent = Math.abs(Math.log(shape / 2.5)) + empty / Math.max(1, n);
		if (bent < off) [best, off] = [{ columns, rows }, bent];
	}
	return best;
}
const MOST_NAMES = 3;
const and = (names: readonly string[]): string =>
	names.length < 2 ? names.join('') : `${names.slice(0, -1).join(', ')} and ${names.at(-1)}`;
function are(cells: readonly Cell[], what: string): string {
	if (cells.length > MOST_NAMES) return `${plural(cells.length, 'site')} are ${what}`;
	return `${and(cells.map((c) => c.code))} ${cells.length === 1 ? 'is' : 'are'} ${what}`;
}
/** What is worst. "Well" is only said when every site was measured. */
export function headlineOf(cells: readonly Cell[]): string {
	if (cells.length === 0) return 'No site yet';
	const of = (state: State): Cell[] => cells.filter((c) => c.state === state);
	const [full, silent, nearly, unknown] = [of('full'), of('silent'), of('nearly'), of('unknown')];
	if (full.length > 0) return are(full, 'full');
	if (silent.length > 0) return are(silent, 'silent');
	if (nearly.length > 0) return are(nearly, 'nearly full');
	if (unknown.length === cells.length)
		return `${plural(cells.length, 'site')}, no circuit measured`;
	if (unknown.length > 0)
		return `No circuit is full, ${plural(unknown.length, 'site')} not measured`;
	return cells.length === 1 ? 'The site is well' : `All ${cells.length} sites are well`;
}

/** The figures beside the headline. */
export const KEYS: readonly { state: State; sign: string; says: string }[] = [
	{ state: 'full', sign: '▲', says: `${percent(FULL)} or more` },
	{ state: 'nearly', sign: '●', says: `${percent(NEARLY)} or more` },
	{ state: 'silent', sign: '', says: 'Silent' },
	{ state: 'unknown', sign: '', says: 'Not measured' }
];
