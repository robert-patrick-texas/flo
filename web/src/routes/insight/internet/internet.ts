/** What the page Internet and cloud asks, and what it says of the answers. */
import type { Schema } from '#lib/api/client.ts';
import { chart, type Answer, type Question } from '#lib/ask/ask.ts';
import { UNSEEN } from '#lib/charts/known.ts';
import { grid, REST } from '#lib/charts/series.ts';
import { percent, sum, whole, type Value } from '#lib/format.ts';
import { missing } from '#lib/frame/states.ts';
import { linkTo } from '#lib/links.ts';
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
	/** 0 to 1 of the Internet traffic of the site. null: not known. undefined: none seen. */
	value: (number | null | undefined)[][];
}

/**
 * Each provider's part of what was seen of each site with the Internet, the busiest site first. A provider without a row is not
 * known when a router was silent, and the parts of the others are.
 */
export function sharesOf(answer: Answer, most: number): Shares {
	const g = grid(answer);
	const all = g.rows.map((r) =>
		sum(answer.rows.flatMap((row) => (row.key[0]?.id === r.id ? [whole(row)] : [])))
	);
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
			(g.value[i] ?? []).map((v) =>
				v === undefined ? v : v === null || !all[i] ? null : v / (all[i] ?? 1)
			)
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
		cells: [
			r.name,
			r.all,
			...(s.value[i] ?? []).map((v) => (v === undefined ? UNSEEN : v === null ? null : percent(v)))
		]
	}))
});

export type Circuit = Schema['Circuit'];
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

export const ofExits = (all: readonly Schema['SiteExit'][]): Numbers => ({
	columns: [
		{ name: 'Site' },
		{ name: 'In words' },
		{ name: '95th percentile', measure: 'bits_per_second' },
		{ name: 'Direction' },
		{ name: 'Main circuit', measure: 'bits_per_second' },
		{ name: 'Through' }
	],
	rows: all.map((e) => ({
		href: linkTo(e.site),
		cells: [e.site.name, e.why, e.internet_p95, e.way, e.rate, e.through?.name ?? null]
	}))
});

/** "198.51.100.10 : 443" */
export const placeOf = (address: string, port: number): string =>
	port ? `${address} : ${port}` : address;
export const ofServers = (all: readonly Schema['ServerJoined'][]): Numbers => ({
	columns: [
		{ name: 'Server' },
		{ name: 'Public address' },
		{ name: 'Server address' },
		{ name: 'Outside', measure: 'bytes' },
		{ name: 'Inside', measure: 'bytes' },
		{ name: 'Clients outside', measure: 'hosts' },
		{ name: 'Clients inside', measure: 'hosts' },
		{ name: 'What happened' }
	],
	rows: all.map((s) => ({
		cells: [
			s.server.name,
			placeOf(s.server.public_address, s.server.public_port),
			placeOf(s.server.server_address, s.server.server_port),
			s.outside_bytes,
			s.inside_bytes,
			s.outside_clients,
			s.inside_clients,
			s.detail
		]
	}))
});

export const ofSides = (s: Sides): Numbers => ({
	columns: [
		{ name: 'Provider' },
		...['In, inside', 'In, outside', 'Out, inside', 'Out, outside'].map((name) => ({
			name,
			measure: 'bits_per_second' as const
		}))
	],
	rows: sideRows(s).map((r) => ({
		cells: [r.name, r.inside?.in, r.outside?.in, r.inside?.out, r.outside?.out].map(
			(v) => v ?? null
		)
	}))
});

/** Why a site is in the list that has a line of its own to the Internet. */
export const ownLine = (e: Pick<Schema['SiteExit'], 'own_line' | 'through'>): string =>
	({
		none: '',
		part: `The site has a line of its own, but most of this traffic crosses ${e.through?.name ?? 'a data center'}.`,
		'not-known': 'The site has a line of its own, and flo cannot tell whether this traffic uses it.'
	})[e.own_line];
