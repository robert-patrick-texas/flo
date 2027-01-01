/** Which site goes by which gateway, and what flo says of it: another way for the answers, two gateways, or a change. */
import type { Schema } from '../api/client.ts';
import type { Answer, Question } from '../ask/ask.ts';
import { seriesOf } from '../charts/series.ts';
import { both, percent } from '../format.ts';
import type { Numbers } from '../table/numbers.ts';
import { ask, SMALL, UNSEEN } from './ways.ts';

type Term = Schema['Term'];
type Row = Schema['Row'];

/** From this part on, answers that come in by another gateway are worth a word, and so is a second gateway. */
const WORTH = 0.1;
/** From this part on, a direction goes by one gateway, as for the tunnels of a connection. Two that share the load have less. */
const MOST = 2 / 3;
/** As in Path: a gateway is on the way with a quarter of what the busiest one has, and a new way lasts three steps. */
const MAIN = 4;
const SETTLED = 3;
/** Less than this part of what came in is next to nothing. A site that only takes a download still sends more than that to confirm it. */
const NOTHING = 0.0005;

/** Only a site with two gateways can have changed from one to the other. null: there is none. */
export function overTime(s: Term[], time: Question['time'], sites: Answer): Question | null {
	const several = sitesIn(sites).filter((x) =>
		[x.out, x.in].some(
			(parts) => parts.filter((p) => p.id !== UNSEEN && p.share > SMALL).length > 1
		)
	);
	if (several.length === 0) return null;
	const term: Term = { field: 'near.site', values: several.map((x) => x.id) };
	return ask([...s, term], time, { kind: 'series', group_by: ['near.site', 'gateway'] });
}

/** What one gateway had of a site, in bytes. */
interface Amount {
	id: string;
	out: number;
	in: number;
}
interface Part {
	id: string;
	name: string;
	share: number;
}
interface Site {
	id: string;
	name: string;
	all: number;
	gates: Amount[];
	out: Part[];
	in: Part[];
}
/** The parts of each site by gateway, the largest first. A gateway with a small part has one too: else 99% would read as all. */
function sitesIn(a: Answer): Site[] {
	const found = new Map<string, Row[]>();
	for (const r of a.rows) {
		const id = r.key[0]?.id ?? '';
		found.set(id, [...(found.get(id) ?? []), r]);
	}
	return [...found].map(([id, rows]) => {
		const parts = (d: 'in' | 'out'): Part[] => {
			const sum = (list: readonly Row[]): number => list.reduce((n, r) => n + (r[d] ?? 0), 0);
			const least = (r: Row): number => (r.key[1]?.id === UNSEEN ? sum(rows) * SMALL : 0);
			const kept = rows.filter((r) => (r[d] ?? 0) > least(r));
			return kept
				.map((r) => ({
					id: r.key[1]?.id ?? '',
					name: nameOf(id, r.key[1]),
					share: (r[d] ?? 0) / sum(kept)
				}))
				.toSorted((x, y) => y.share - x.share);
		};
		return {
			id,
			name: rows[0]?.key[0]?.name ?? '',
			all: rows.reduce((n, r) => n + both(r), 0),
			gates: rows.map((r) => ({ id: r.key[1]?.id ?? '', out: r.out ?? 0, in: r.in ?? 0 })),
			out: parts('out'),
			in: parts('in')
		};
	});
}
const nameOf = (site: string, gateway: Schema['Key'] | undefined): string =>
	gateway?.id === UNSEEN
		? 'not seen'
		: gateway?.id === site
			? 'its own line'
			: (gateway?.name ?? '');

/** A ping or a wrong turn is no way out. */
const sentNothing = (g: Omit<Amount, 'id'>): boolean => g.out <= g.in * NOTHING;

/**
 * The part of the answers that came in by a gateway by which the site sent next to nothing. Two gateways that both carry both directions share the
 * load: one large download makes the bytes of the two directions differ. Where a way out was not seen, it can have been that gateway.
 */
function astray(gates: readonly Amount[]): number {
	const sum = (list: readonly Amount[], d: 'in' | 'out'): number =>
		list.reduce((n, g) => n + g[d], 0);
	const seen = gates.filter((g) => g.id !== UNSEEN);
	if (sum(seen, 'out') <= sum(gates, 'out') * (1 - SMALL)) return 0;
	// A site that only takes a stream sends next to nothing by any of them. So that says nothing of one.
	if (sentNothing({ out: sum(seen, 'out'), in: sum(seen, 'in') })) return 0;
	return sum(seen.filter(sentNothing), 'in') / Math.max(1, sum(seen, 'in'));
}
/** The points of a site, a row for each gateway. */
const pointsOf = (series: Answer | undefined, site: string): Row[] =>
	(series?.rows ?? []).filter((r) => r.key[0]?.id === site && r.key[1]?.id !== UNSEEN);

interface Moved {
	/** In ms. */
	at: number;
	/** The first step of the new way. */
	step: number;
	from: string;
	to: string;
}
/** The one moment in which a site took another gateway. A site that goes to and fro shares two, and one that shares has none. */
export function movedIn(series: Answer, site: string, way: 'in' | 'out'): Moved | null {
	const rows = pointsOf(series, site);
	if (rows.length < 2) return null;
	const at = seriesOf(series).time;
	const runs: { name: string; step: number; steps: number }[] = [];
	for (let i = 0; i < (series.points ?? 0); i++) {
		const now = rows.map((r) => (way === 'in' ? r.points_in : r.points_out)?.[i] ?? 0);
		const most = Math.max(0, ...now);
		if (most === 0) continue;
		const name = rows
			.filter((_, n) => (now[n] ?? 0) * MAIN >= most)
			.map((r) => nameOf(site, r.key[1]))
			.toSorted()
			.join(' and ');
		const last = runs.at(-1);
		if (last?.name === name) last.steps++;
		else runs.push({ name, step: i, steps: 1 });
	}
	const lasting = runs
		.filter((r) => r.steps >= SETTLED)
		.filter((r, i, all) => all[i - 1]?.name !== r.name);
	const [before, after] = lasting;
	return before && after && lasting.length === 2
		? { at: at(after.step), step: after.step, from: before.name, to: after.name }
		: null;
}

export interface SiteWays {
	id: string;
	name: string;
	out: string;
	in: string;
	/** Empty: nothing stands out. */
	says: string;
	/** A firewall that watches connections can drop such traffic. */
	look: boolean;
	/** The two directions differ, and that can be one large upload beside one large download. So it has no mark. */
	differ?: boolean;
}
/** One gateway with a small part stands by its name, and several together. */
function list(parts: readonly Part[]): string {
	const few = parts.filter((p) => p.share < SMALL);
	const named = few.length > 1 ? parts.filter((p) => p.share >= SMALL) : parts;
	const words = named.map((p) => `${percent(p.share)} ${p.name}`);
	if (few.length > 1)
		words.push(`${percent(few.reduce((n, p) => n + p.share, 0))} by ${few.length} others`);
	return words.join(', ') || 'none';
}

/** Which site goes by which gateway, those to look at first. clock writes a time. */
export function siteWays(
	sites: Answer,
	series: Answer | undefined,
	clock: (at: number) => string
): SiteWays[] {
	const rank = (s: SiteWays): number => (s.look ? 0 : s.differ ? 1 : s.says ? 2 : 3);
	return sitesIn(sites)
		.toSorted((a, b) => b.all - a.all)
		.map((s): SiteWays => {
			const out = series ? movedIn(series, s.id, 'out') : null;
			const back = series ? movedIn(series, s.id, 'in') : null;
			const told = (m: Moved | null, parts: readonly Part[]): string =>
				m ? `${m.from} until ${clock(m.at)}, then ${m.to}` : list(parts);
			return {
				id: s.id,
				name: s.name,
				out: told(out, s.out),
				in: sameMove(out, back) ? 'the same' : told(back, s.in),
				...sayOf(s, pointsOf(series, s.id), out, back, clock)
			};
		})
		.toSorted((a, b) => rank(a) - rank(b));
}

const sameMove = (a: Moved | null, b: Moved | null): boolean =>
	a !== null && a.from === b?.from && a.to === b.to;
function sayOf(
	s: Site,
	points: readonly Row[],
	out: Moved | null,
	back: Moved | null,
	clock: (at: number) => string
): Pick<SiteWays, 'says' | 'look' | 'differ'> {
	const moved = out ?? back;
	if (moved && (sameMove(out, back) || !(out && back))) {
		// One direction alone: before the change or after it the two went by different gateways. The step of the change has both ways.
		const { step } = moved;
		const apart = [points.map(within(0, step - 1)), points.map(within(step + 1))].some(
			(gates) => astray(gates) >= WORTH
		);
		return apart && !sameMove(out, back)
			? { says: `Only ${out ? 'out' : 'in'} changed, at ${clock(moved.at)}`, look: true }
			: { says: `Changed at ${clock(moved.at)}`, look: false };
	}
	const [there, home] = [seenOf(s.out), seenOf(s.in)];
	const [first, answers, other] = [there[0], home[0], astray(s.gates)];
	if (first && answers && other >= WORTH) {
		const all = s.gates.some((g) => g.id === answers.id && sentNothing(g));
		return {
			says: all
				? `Out by ${first.name}, in by ${answers.name}`
				: `${percent(other)} comes in by another gateway`,
			look: true
		};
	}
	const [goes, comes] = [leader(s.out), leader(s.in)];
	if (goes && comes && goes.id !== comes.id)
		return { says: `Mostly out by ${goes.name}, in by ${comes.name}`, look: false, differ: true };
	const two = [there, home].some((parts) => (parts[1]?.share ?? 0) >= WORTH);
	// Without its points nobody knows whether it shares them or changed from one to the other.
	const known = points.length > 1;
	return {
		says: two ? (known ? 'Two gateways share it' : 'Two gateways in this period') : '',
		look: false
	};
}
/** The gateway by which a direction goes. What was not seen is none, and it can hide another one. */
const leader = ([first]: readonly Part[]): Part | undefined =>
	first && first.id !== UNSEEN && first.share >= MOST ? first : undefined;
/** What a gateway had in some of the steps. */
const within =
	(from: number, to?: number) =>
	(r: Row): Amount => {
		const sum = (points: Row['points_in']): number =>
			(points ?? []).slice(from, to).reduce<number>((n, v) => n + (v ?? 0), 0);
		return { id: r.key[1]?.id ?? '', out: sum(r.points_out), in: sum(r.points_in) };
	};
/** The parts of what a router at a firewall saw. */
function seenOf(parts: readonly Part[]): Part[] {
	const seen = parts.filter((p) => p.id !== UNSEEN);
	const all = seen.reduce((n, p) => n + p.share, 0);
	return seen.map((p) => ({ ...p, share: p.share / all }));
}

export const ofSites = (rows: readonly SiteWays[]): Numbers => ({
	columns: [{ name: 'Site' }, { name: 'Out' }, { name: 'In' }, { name: 'What stands out' }],
	rows: rows.map((r) => ({ cells: [r.name, r.out, r.in, r.says] }))
});
