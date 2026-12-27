/** What the page Internet and cloud asks, and what it says of the answers. */
import type { Schema } from '#lib/api/client.ts';
import { chart, type Answer, type Question } from '#lib/ask/ask.ts';
import { grid, REST, type Values } from '#lib/charts/series.ts';
import { MEAN, stepFor, useOf, type Use } from '#lib/explore/use.ts';
import { both, percent, sum, whole, type Value } from '#lib/format.ts';
import { missing } from '#lib/frame/states.ts';
import { focus } from '#lib/state/focus.svelte.ts';
import { plain } from '#lib/state/terms.ts';
import type { Numbers } from '#lib/table/numbers.ts';

type Term = Schema['Term'];

/** The other end is outside the firewall. */
export const ONLINE: Term = { field: 'far.scope', op: 'is', values: ['internet'] };
export const PROVIDER = 'far.provider';

/** Partners come through the firewall too, mostly by a VPN. They are no part of the Internet that people think of. */
const PARTNERS: Term = { field: 'far.class', op: 'is', values: ['extranet'] };

/** A question about the current selection, held to its traffic with the Internet. */
export function online(part: Parameters<typeof chart>[0], about?: string): Question {
	const q = chart(part, about);
	return { ...q, selection: [...(q.selection ?? []), ONLINE] };
}

export function withPartners(): Question {
	const q = online({ kind: 'total' });
	return { ...q, selection: [...(q.selection ?? []), PARTNERS] };
}

/** "43%", or null when one of the two is not known. */
export function partOfAll(some: Answer | undefined, all: Answer | undefined): string | null {
	const [a, b] = [some && whole(some.total), all && whole(all.total)];
	return a == null || !b ? null : percent(Math.min(1, a / b));
}

/** The largest provider and its part of the traffic with the Internet. */
export function largest(a: Answer): { name: string; share: number } | null {
	const total = whole(a.total);
	const row = a.rows.find((r) => r.key[0]?.id !== '0' && !r.key[0]?.rest);
	const own = row && whole(row);
	return total && own && row.key[0] ? { name: row.key[0].name, share: own / total } : null;
}

export interface Shares {
	rows: { id: string; name: string; all: number | null }[];
	cols: { id: string; name: string }[];
	/** 0 to 1 of the Internet traffic of the site. null: not known. */
	value: (number | null)[][];
}

/** Each provider's part of what each site has with the Internet, the busiest site first. */
export function sharesOf(answer: Answer, most: number): Shares {
	const g = grid(answer);
	const all = g.value.map((row) => (row.some((v) => v === null) ? null : sum(row)));
	const kept = g.rows.map((_, i) => i).filter((i) => g.rows[i]?.rest !== true);
	const rows = kept.slice(0, most);
	return {
		rows: rows.map((i) => ({
			id: g.rows[i]?.id ?? '',
			name: g.rows[i]?.name ?? '',
			all: all[i] ?? null
		})),
		cols: g.cols.map((c) => ({ id: c.rest ? REST : c.id, name: c.rest ? 'All others' : c.name })),
		value: rows.map((i) =>
			(g.value[i] ?? []).map((v) => (v === null || !all[i] ? null : v / (all[i] ?? 1)))
		)
	};
}
export const ofShares = (s: Shares): Numbers => ({
	columns: [
		{ name: 'Site' },
		{ name: 'With the Internet', measure: 'bits_per_second' },
		...s.cols.map((c) => ({ name: c.name }))
	],
	rows: s.rows.map((r, i) => ({
		cells: [r.name, r.all, ...(s.value[i] ?? []).map((v) => (v === null ? null : percent(v)))]
	}))
});

export type Circuit = Schema['Circuit'];
export interface Line {
	circuit: Circuit;
	in: Use;
	out: Use;
	/** null: nobody has said how fast it is. */
	rate: { in: number; out: number } | null;
}

/** The circuits to the Internet, at the chosen sites when there are some. */
export function internetLines(all: readonly Circuit[], terms: readonly Term[]): Circuit[] {
	const sites = terms
		.filter((t) => plain(t.field) === 'site' && !/^(far|dst)\./.test(t.field) && t.op !== 'not')
		.flatMap((t) => t.values);
	return all.filter(
		(c) =>
			c.internet &&
			!c.disabled_at &&
			c.interface_id !== null &&
			(sites.length === 0 || sites.includes(c.site?.id ?? ''))
	);
}

/** Under two quarters of an hour, a mean of a quarter would leave nothing to compare. */
const MINUTE = 60;
export const lineStep = (length: number | null): number =>
	length !== null && length < 2 * MEAN * 1000 ? MINUTE : stepFor(length);

/** All of each line, whatever else is chosen: a part of it would make a full line look empty. */
export const ofLines = (circuits: readonly Circuit[], length: number | null): Question => ({
	view: 'interface',
	kind: 'series',
	measure: 'bits_per_second',
	group_by: ['circuit'],
	limit: Math.min(500, Math.max(1, circuits.length)),
	step: lineStep(length),
	time: focus.time,
	selection: [{ field: 'circuit', op: 'is', values: circuits.map((c) => String(c.id)) }]
});

/** The points that lie whole in the period. The first and the last can be the mean of one minute, and that is no mean of 15. */
function uncut(answer: Answer, step: number): (points: Values) => (number | null)[] {
	const [start, from, to] = [answer.start ?? '', answer.info.from, answer.info.to].map(
		Date.parse
	) as [number, number, number];
	return (points) =>
		points.filter((_, i) => {
			const at = start + i * step * 1000;
			return !(at < from) && !(at + step * 1000 > to);
		});
}

/** The fullest first. A circuit without a row had no traffic, or nobody measured it: the coverage says which. */
export function linesOf(answer: Answer, circuits: readonly Circuit[]): Line[] {
	const step = answer.info.step ?? 60;
	const quiet = answer.info.coverage.status === 'complete' ? 0 : null;
	const whole = uncut(answer, step);
	const blank = new Array<number | null>(answer.points ?? 0).fill(quiet);
	const lines = circuits.map((circuit): Line => {
		const row = answer.rows.find((r) => r.key[0]?.id === String(circuit.id));
		const rate =
			circuit.rate_in > 0 && circuit.rate_out > 0
				? { in: circuit.rate_in, out: circuit.rate_out }
				: null;
		return {
			circuit,
			rate,
			in: useOf(whole(row?.points_in ?? blank), step, rate?.in ?? null),
			out: useOf(whole(row?.points_out ?? blank), step, rate?.out ?? null)
		};
	});
	const load = (l: Line): number =>
		l.rate ? Math.max((l.in.p95 ?? 0) / l.rate.in, (l.out.p95 ?? 0) / l.rate.out) : 0;
	return lines.sort((a, b) => load(b) - load(a) || both(p95(b)) - both(p95(a)));
}
const p95 = (l: Line): { in: Value; out: Value } => ({ in: l.in.p95, out: l.out.p95 });

/** The parts of the selection about these fields, at the near end. left: there were others. */
function about(
	fields: readonly string[],
	terms: readonly Term[]
): { terms: Term[]; left: boolean } {
	const kept = terms.filter((t) => fields.includes(t.field.replace(/^near\./, '')));
	return { terms: kept, left: kept.length < terms.length };
}
/** What chooses a published server. Any other part would hide one side of it only. */
export const forServers = (terms: readonly Term[]): ReturnType<typeof about> =>
	about(['site', 'host', 'address'], terms);
/** What chooses a site. With a provider or an application, the Internet would be a part of a part. */
export const forExits = (terms: readonly Term[]): ReturnType<typeof about> =>
	about(['site', 'region', 'site_kind'], terms);

/** What to know about an answer, also about one that is complete. */
export const notesOf = (info: Schema['Info']): string[] => [
	...new Set([...info.coverage.notes, ...missing(info)])
];

type Sides = Schema['InsideOutside'];
export interface SideRow {
	id: string;
	name: string;
	inside: { in: Value; out: Value } | null;
	outside: { in: Value; out: Value } | null;
}
/** Each provider on both sides of the firewall. null: that side does not name it, and it can be among the others there. */
export function sideRows(s: Sides): SideRow[] {
	const rows = new Map<string, SideRow>();
	for (const side of ['inside', 'outside'] as const) {
		const a = s[side];
		if (!a) continue;
		const put = (id: string, name: string, row: Schema['Row']): void => {
			const known = rows.get(id) ?? { id, name, inside: null, outside: null };
			rows.set(id, { ...known, [side]: { in: row.in, out: row.out } });
		};
		for (const r of a.rows) if (r.key[0]) put(r.key[0].id, r.key[0].name, r);
		if (a.rest.count > 0) put(REST, 'All others', a.rest.row);
		put('total', 'Total', a.total);
	}
	const total = rows.get('total');
	rows.delete('total');
	return [...rows.values(), ...(total ? [total] : [])];
}

/** "Microsoft 365 48%, AWS 17%" */
export const providersIn = (e: Schema['SiteExit'], most = 2): string =>
	e.providers
		.slice(0, most)
		.map((p) => `${p.provider.name} ${percent(p.share)}`)
		.join(', ') || 'No provider';

/** In words, for a badge. */
export const STATES: Record<Schema['ServerJoined']['state'], string> = {
	both: 'Reached',
	'outside-only': 'Not reached',
	'inside-only': 'Another way in',
	none: 'No traffic',
	unknown: 'Not known'
};
