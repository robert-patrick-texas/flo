/** The outside of each VPN and partner beside its inside, in words. */
import type { Schema } from '#lib/api/client.ts';
import { evenly, PLAIN, type Series, type Values } from '#lib/charts/series.ts';
import { endOf, KINDS, type Connection } from '#lib/admin/connections.ts';
import { percent, plural, words } from '#lib/format.ts';
import type { Numbers } from '#lib/table/numbers.ts';

export type Compared = Schema['ConnectionCompared'];
export type Answer = Schema['ConnectionsCompared'];
type Ways = Schema['BothWays'];
/** One row: what flo measured, and what an admin typed. That can be missing for a moment after a change. */
export interface Row {
	id: number;
	now: Compared;
	typed: Connection | undefined;
}

const KNOWN = ['fits', 'less', 'more'];
/** Whether somebody should look at it. Time that is not counted yet needs only patience. */
export const needsLook = (c: Compared): boolean =>
	(c.fit !== 'fits' && c.fit !== 'not-counted') || c.findings.length > 0;
export const FITS: Record<Compared['fit'], string> = {
	fits: 'They fit',
	less: 'They do not fit',
	more: 'They do not fit',
	'not-apart': 'Outside not known',
	'not-measured': 'Not measured',
	'not-counted': 'Not counted yet'
};

/** The rows in groups by kind. In each group those to look at come first, as the server gives them. */
export function rowsOf(a: Answer, typed: readonly Connection[]): Row[] {
	const place = (kind: string): number => KINDS.findIndex((k) => k.value === kind);
	return a.items
		.map((now) => ({
			id: Number(now.connection.id),
			now,
			typed: typed.find((c) => String(c.id) === now.connection.id)
		}))
		.toSorted((x, y) => place(x.now.kind) - place(y.now.kind));
}

/** Bits a second, in and out together. null: not known. */
export function rateOf(w: Ways, info: Pick<Schema['Info'], 'from' | 'to'>): number | null {
	const seconds = (Date.parse(info.to) - Date.parse(info.from)) / 1000;
	return w.in === null || w.out === null || seconds <= 0 ? null : ((w.in + w.out) * 8) / seconds;
}

export function headline(a: Answer): string {
	if (a.total === 0) return 'No VPN and no partner yet';
	if (a.look > 0)
		return a.total === 1
			? 'The connection needs a look'
			: `${a.look} of ${plural(a.total, 'connection')} ${a.look === 1 ? 'needs' : 'need'} a look`;
	if (a.items.every((c) => c.fit === 'not-counted')) return 'flo is counting the tunnels';
	return a.total === 1 ? 'The connection fits' : `All ${a.total} connections fit`;
}

/** "61% in, 58% out", and one number where the two are the same. null: not known. */
export function shareWords(t: Schema['TunnelCompared']): string | null {
	if (t.share_in === null && t.share_out === null) return null;
	const [a, b] = [t.share_in, t.share_out].map((s) => (s === null ? '0%' : percent(s)));
	return a === b ? (a ?? null) : `${a} in, ${b} out`;
}

/** The place of a tunnel, with what it is for. */
export const nameOf = (t: Schema['Tunnel']): string =>
	t.use === 'any' ? endOf(t) : `${t.use === 'main' ? 'Main' : 'Backup'}, ${endOf(t)}`;

/** The filter of Explore and of the applications for what comes out inside. */
export const insideTerm = (c: Connection): Schema['Term'] =>
	c.site_id != null
		? { field: 'near.site', values: [String(c.site_id)] }
		: {
				field: c.kind === 'partner' ? 'far.address' : 'near.address',
				values: [...(c.ranges ?? [])]
			};

export interface Line {
	name: string;
	/** Of charts.css. null: the inside, which is no tunnel. */
	slot: number | null;
	values: Values;
}
/** Blue, green and purple come first: they are the furthest apart. */
const SLOTS = [1, 2, 3, 5, 6, 4, 7, 8];
const added = (w: Schema['WaysOverTime'] | undefined, dir: Dir): (number | null)[] =>
	(w?.in ?? []).map((v, i) => {
		const out = w?.out[i] ?? null;
		if (dir === 'in') return v;
		if (dir === 'out') return out;
		return v === null || out === null ? null : v + out;
	});
export type Dir = 'both' | 'in' | 'out';
/** The inside, and the outside of each tunnel with a color of its own. */
export function linesOf(row: Row, dir: Dir): Line[] {
	return [
		{ name: 'Inside', slot: null, values: added(row.now.points, dir) },
		...row.now.tunnels.map((t, i) => {
			const typed = row.typed?.tunnels.find((x) => x.id === t.tunnel);
			return {
				name: `Outside: ${typed ? nameOf(typed) : `Tunnel ${i + 1}`}`,
				slot: SLOTS[i % SLOTS.length] ?? 1,
				values: added(t.points, dir)
			};
		})
	];
}

/** The times of the points, for the frame of a time chart. */
export function timesFor(a: Answer, lines: readonly Line[]): Series {
	const values = lines[0]?.values ?? [];
	const total = {
		key: 'total',
		name: 'Inside',
		short: 'Inside',
		slot: PLAIN,
		in: values,
		out: values,
		mean: { in: null, out: null }
	};
	return {
		...evenly(a.start ?? a.info.from, a.step ?? 300, a.info),
		n: values.length,
		measure: 'bits_per_second',
		dirs: ['in'],
		bands: [total],
		total,
		covered: values.map((v) => (v === null ? null : 1)),
		peak: null
	};
}

/** What the lines say at one moment. */
export const momentWords = (lines: readonly Line[], at: number): string =>
	lines
		.map((l) => {
			const v = l.values[at] ?? null;
			return `${l.name} ${v === null ? 'not known' : words(v)}`;
		})
		.join(', ');

/** The numbers behind the page. */
export const numbersOf = (rows: readonly Row[]): Numbers => ({
	columns: [
		{ name: 'Connection' },
		{ name: 'Kind' },
		...['Outside in', 'Outside out', 'Inside in', 'Inside out'].map((name) => ({
			name,
			measure: 'bytes' as const
		})),
		{ name: 'Outside against inside' },
		{ name: 'Addresses' }
	],
	rows: rows.map(({ now }) => ({
		cells: [
			now.connection.name,
			KINDS.find((k) => k.value === now.kind)?.name ?? now.kind,
			now.outside.in,
			now.outside.out,
			now.inside.in,
			now.inside.out,
			[now.text, ...now.findings.map((f) => f.text)].join(' '),
			now.addresses
		]
	}))
});
export const isKnown = (c: Compared): boolean => KNOWN.includes(c.fit);
