/** The page with every site: how full its busiest circuit is, the shape of its traffic, and what the page says of all of them. */
import type { Schema } from '../api/client.ts';
import type { Answer } from '../ask/ask.ts';
import { FULL, load, NEARLY } from '../charts/circuit.ts';
import type { Values } from '../charts/series.ts';
import { percent, plural } from '../format.ts';
import type { WallSite } from './data.ts';
import type { Size } from './layout.ts';

type Use = Schema['CircuitUse'];
/** unknown: a way of a circuit was not measured. gaps: all were, and some of the data is missing. */
export type State = 'full' | 'nearly' | 'silent' | 'fine' | 'gaps' | 'unknown';
export interface Cell {
	id: string;
	code: string;
	name: string;
	/** Its busiest circuit against its rate: the 95th percentile, as in every list of circuits. null: not measured. */
	share: number | null;
	state: State;
	trend: Values;
	/** "62%", "Silent", "No circuit", "no data". Nothing while the circuits are not known: the line below all cells says that. */
	says: string;
}

/** The fuller way of the busiest circuit, and what is not known of the others. One of them can be the full one. */
function busiest(uses: readonly Use[]): { share: number | null; lacks: 'unknown' | 'gaps' | null } {
	const ways = uses.flatMap((u) => [u.in, u.out]);
	const shares = ways.flatMap((w) => (w.p95 !== null && w.rate > 0 ? [w.p95 / w.rate] : []));
	return {
		share: shares.length > 0 ? Math.max(...shares) : null,
		lacks:
			shares.length === 0 || shares.length < ways.length
				? 'unknown'
				: uses.some((u) => u.coverage.status !== 'complete')
					? 'gaps'
					: null
	};
}

type Silence = Schema['Silence'];
/** Whether these are all routers that count the traffic of a site. Where another one still counts, the site is not silent. */
const all = (s: WallSite, silences: readonly Silence[]): boolean =>
	s.routers > 0 && new Set(silences.map((x) => x.router.id)).size >= s.routers;

/**
 * The points of the small line, without those in which the site was silent. The answer has them too low, down to 0, when other
 * sites still report (contract/query.md). It does not say when a point begins, so they are taken as equally long.
 */
function known(trend: Values, s: WallSite, silences: readonly Silence[], info: Answer['info']) {
	const from = Date.parse(info.from);
	const long = (Date.parse(info.to) - from) / Math.max(1, trend.length);
	const during = (x: Silence, i: number): boolean => {
		const [a, b] = [from + i * long, from + (i + 1) * long];
		const least = x.to ? long / 2 : 0;
		return Math.min(b, x.to ? Date.parse(x.to) : b) - Math.max(a, Date.parse(x.from)) > least;
	};
	return trend.map((v, i) =>
		all(
			s,
			silences.filter((x) => during(x, i))
		)
			? null
			: v
	);
}

/** S2, S10, S100. */
const byCode = (a: WallSite, b: WallSite): number =>
	a.code.localeCompare(b.code, 'en', { numeric: true });

/** `uses` undefined: the circuits are not known. `whole`: they are those of every site, so one without any has none. */
export function cellsOf(
	sites: readonly WallSite[],
	traffic: Answer | undefined,
	uses: readonly Use[] | undefined,
	whole = true
): Cell[] {
	const rows = new Map(traffic?.rows.map((r) => [r.key[0]?.id ?? '', r]));
	const silent = traffic?.info.coverage.silent ?? [];
	const bySilent = Map.groupBy(silent, (x) => x.site.id);
	/** Those of a site behind a firewall belong to the routers of another one. */
	const silencesOf = (s: WallSite): readonly Silence[] =>
		s.counted_by
			? silent.filter((x) => s.counted_by?.includes(Number(x.router.id)))
			: (bySilent.get(String(s.id)) ?? []);
	const bySite = Map.groupBy(uses ?? [], (u) => u.site.id);
	/** A circuit that ends nowhere yet can be that of any site. */
	const placed = whole && uses !== undefined && !bySite.has('0') && !bySite.has('');
	return sites.toSorted(byCode).map((s) => {
		const id = String(s.id);
		const past = silencesOf(s);
		const now = past.filter((x) => !x.to);
		const bare = placed && !bySite.has(id);
		const { share, lacks } = busiest(bySite.get(id) ?? []);
		const about = { id, code: s.code, name: s.name, share };
		const trend = traffic ? known(rows.get(id)?.trend ?? [], s, past, traffic.info) : [];
		if (all(s, now)) return { ...about, trend, state: 'silent', says: 'Silent' };
		const full = bare ? 'fine' : share === null ? 'unknown' : load(share);
		const gaps = now.length > 0 ? 'gaps' : 'fine';
		const state = full === 'fine' ? ((bare ? null : lacks) ?? gaps) : full;
		const none = s.routers === 0 ? 'Not counted' : bare ? 'No circuit' : uses ? 'no data' : '';
		return { ...about, trend, state, says: share === null ? none : percent(share) };
	});
}

const URGENT: Record<State, number> = {
	full: 0,
	silent: 1,
	nearly: 2,
	unknown: 3,
	gaps: 4,
	fine: 5
};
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
/** What is worst. "Well" is only said when every circuit of every site was measured, and no data is missing. */
export function headlineOf(cells: readonly Cell[]): string {
	if (cells.length === 0) return 'No site yet';
	const of = (state: State): Cell[] => cells.filter((c) => c.state === state);
	const [full, silent, nearly, unknown] = [of('full'), of('silent'), of('nearly'), of('unknown')];
	if (full.length > 0) return are(full, 'full');
	if (silent.length > 0) return are(silent, 'silent');
	if (nearly.length > 0) return are(nearly, 'nearly full');
	if (cells.every((c) => c.share === null))
		return `${plural(cells.length, 'site')}, no circuit measured`;
	if (unknown.length > 0) return `${plural(unknown.length, 'site')} not fully measured`;
	if (of('gaps').length > 0) return 'No circuit seen nearly full';
	return cells.length === 1 ? 'The site is well' : `All ${cells.length} sites are well`;
}

/** The figures beside the headline. */
export const KEYS: readonly { state: State; sign: string; says: string }[] = [
	{ state: 'full', sign: '▲', says: `${percent(FULL)} or more` },
	{ state: 'nearly', sign: '●', says: `${percent(NEARLY)} or more` },
	{ state: 'silent', sign: '', says: 'Silent' },
	{ state: 'unknown', sign: '', says: 'Not fully measured' },
	{ state: 'gaps', sign: '', says: 'Data missing' }
];
