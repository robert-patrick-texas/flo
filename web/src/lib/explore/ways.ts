/** The ways to the outside: by which gateway traffic leaves and comes back (contract/query.md, "The gateway"). */
import type { Schema } from '../api/client.ts';
import type { Answer, Question } from '../ask/ask.ts';
import type { Cell } from '../csv.ts';
import { both, count, type Value } from '../format.ts';
import type { Numbers } from '../table/numbers.ts';
import { endOf, exact, hasSize, partOf, plain, USUAL, type TimeRange } from '../state/terms.ts';
import { lengthOf } from './compare.ts';

type Term = Schema['Term'];
type Row = Schema['Row'];

/** The gateway that stands for what no router at a firewall saw. */
export const UNSEEN = '0';
/** Two routers cut one transfer at other moments. So a part below this says nothing. */
export const SMALL = 0.01;

const OUTSIDE: Term = { field: 'far.scope', op: 'is', values: ['internet'] };
const ENDS = new Set(
	'site region site_kind host address server label organization range group provider as scope class port'.split(
		' '
	)
);
/** Without an end, these fit either one: contract/query.md, "Near, far, in and out". */
const NARROW = ['scope', 'class', 'provider', 'as', 'port'];
/** The value of each field that only the outside has. */
const PLACES: Record<string, string> = {
	scope: 'internet',
	class: 'internet',
	site: '1',
	site_kind: 'outside'
};
/** The fields of an end that can be outside or inside. */
const EITHER = ['host', 'address', 'range', 'organization', 'label', 'group'];
/** Who started a conversation is said by its near or its far end. */
const OTHER_END: Record<string, string> = { near: 'far', far: 'near' };
const LINES = ['router', 'interface', 'circuit', 'carrier', 'role'];

/** What one router saw has no gateway of its own, and a size belongs to a conversation. */
export const hasWays = (terms: readonly Term[]): boolean =>
	!hasSize(terms) && !terms.some((t) => LINES.includes(t.field));

/** Whether a term chooses single addresses. */
const isAddress = (t: Term): boolean =>
	(t.op ?? 'is') === 'is' &&
	['host', 'address'].includes(plain(t.field)) &&
	!t.values.some((v) => v.includes('/'));
/**
 * No summary knows the gateway, so these questions read each flow record. A week of all traffic keeps the database busy for a minute, near its limits.
 * So nothing longer than the usual period is asked before a person wants it. Single addresses are a small part of the records.
 */
export const isLong = (s: readonly Term[], time: TimeRange): boolean =>
	lengthOf(time) > lengthOf(USUAL) && !s.some(isAddress);
/** A long period with its times of now. One that follows the clock would be read again each minute. */
export function still(time: TimeRange): TimeRange {
	const now = Date.now();
	return partOf(time) ? time : exact({ from: now - lengthOf(time), to: now });
}

/** The same traffic, seen from the other end. */
export const turned = (t: Term): Term => {
	const field = plain(t.field);
	if (field === 'initiator') return { ...t, values: t.values.map((v) => OTHER_END[v] ?? v) };
	if (!ENDS.has(field) || NARROW.includes(t.field) || /^(src|dst)\./.test(t.field)) return t;
	return { ...t, field: `${endOf(t.field) === 'far' ? 'near' : 'far'}.${field}` };
};

/** Whether a term is about the outside alone. An address list, 0 aside, has nothing else. */
const isOutside = (t: Term): boolean =>
	(t.op ?? 'is') === 'is' &&
	!/^(src|dst)\./.test(t.field) &&
	(['provider', 'as'].includes(plain(t.field))
		? !t.values.includes('0')
		: PLACES[plain(t.field)] === t.values.join());

/** Whether a term says by itself which end it is about: the same page. Beside a site the others only narrow. */
const hasEnd = (t: Term): boolean =>
	t.field.includes('.') || ['site', 'site_kind'].includes(t.field);

/** What makes the near end of a selection one outside, such as this address. */
function nearOutside(terms: readonly Term[], outside?: string): Term | undefined {
	const own =
		terms.find(
			(t) => ['host', 'address'].includes(plain(t.field)) && t.values.includes(outside ?? '')
		) ?? terms.find((t) => isOutside(t) && hasEnd(t) && endOf(t.field) === 'near');
	return own && endOf(own.field) === 'near' ? own : undefined;
}

/** A place without an end is the near end, whatever else is chosen (contract/query.md). */
export const SITES = ['site', 'region', 'site_kind'];
/**
 * Whether the in and out of a page are those of something outside. With a site chosen beside it they are those of the site, unless
 * that is the outside itself.
 */
export const ownsPage = (terms: readonly Term[], outside?: string): boolean =>
	nearOutside(terms, outside) !== undefined &&
	!terms.some((t) => (t.op ?? 'is') === 'is' && SITES.includes(t.field) && !isOutside(t));

/** The selection seen from inside. Where its near end is outside, both ends change places. */
export function fromInside(terms: readonly Term[], outside?: string): Term[] {
	const own = nearOutside(terms, outside);
	if (!own) return [...terms, OUTSIDE];
	const sided = (t: Term): boolean =>
		t === own || t.field.includes('.') || ['group', 'initiator'].includes(t.field);
	return [...terms.map((t) => (sided(t) ? turned(t) : t)), OUTSIDE];
}

/** Whether a selection names something outside, or an other end that can be there. Only the answer says of an address or a range where it is. */
export const hasOutside = (terms: readonly Term[]): boolean =>
	terms.some(
		(t) =>
			isOutside(t) ||
			((t.op ?? 'is') === 'is' && endOf(t.field) === 'far' && EITHER.includes(plain(t.field)))
	);

export const ask = (
	selection: Term[],
	time: Question['time'],
	part: Partial<Question>
): Question => ({
	view: 'counted',
	kind: 'ranking',
	measure: 'bytes',
	limit: 500,
	selection,
	time,
	...part
});
export const byGateway = (s: Term[], time: Question['time']): Question =>
	ask(s, time, { group_by: ['gateway'], limit: 100 });
export const bySite = (s: Term[], time: Question['time']): Question =>
	ask(s, time, { group_by: ['near.site', 'gateway'] });
/** flo counts the hosts at the far end. So this asks from the outside, and in and out change places. */
export const byHosts = (s: Term[], time: Question['time']): Question =>
	ask(s.map(turned), time, { group_by: ['gateway'], limit: 100, measure: 'hosts' });
export interface Gate {
	id: string;
	name: string;
	detail: string;
	seen: readonly string[];
	out: Value;
	in: Value;
	/** undefined: the answer is not here yet. null: it leaves this gateway out. */
	sites: Value;
	hosts: Value;
	/** The answer leaves some sites out, so there are at least so many. */
	more: boolean;
}
/** The gateways, the busiest first. */
export function gatesOf(gateways: Answer, sites?: Answer, hosts?: Answer): Gate[] {
	return gateways.rows.flatMap((r) => {
		const key = r.key[0];
		if (!key || key.id === UNSEEN) return [];
		/** From its rows. An answer has the largest rows only, so a gateway without one can still have some. */
		const own = (a: Answer | undefined, at: number, sum: (rows: Row[]) => number): Value => {
			const rows = a?.rows.filter((x) => x.key[at]?.id === key.id);
			return rows && (rows.length === 0 && a?.rest.count ? null : sum(rows));
		};
		return {
			id: key.id,
			name: key.name,
			detail: key.detail ?? '',
			seen: key.seen_as ?? [],
			out: r.out,
			in: r.in,
			sites: own(sites, 1, (rows) => rows.length),
			hosts: own(hosts, 0, ([r]) => Math.max(r?.in ?? 0, r?.out ?? 0)),
			more: (sites?.rest.count ?? 0) > 0
		};
	});
}
/** What no router at a firewall saw, where it is more than two routers can differ by. */
export function unseen(a: Answer): { out: number; in: number } | null {
	const row = a.rows.find((r) => r.key[0]?.id === UNSEEN);
	const part = (d: 'in' | 'out'): number => {
		const [some, all] = [row?.[d] ?? 0, a.total[d] ?? 0];
		return some >= all * SMALL ? some : 0;
	};
	const left = { out: part('out'), in: part('in') };
	return both(left) > 0 ? left : null;
}

/** The number of sites, or how many there are at least. */
export const sitesOf = ({ sites, more }: Gate): Cell =>
	more && sites ? `at least ${count(sites)}` : sites;

export const ofGates = (gates: readonly Gate[]): Numbers => ({
	columns: [
		{ name: 'Gateway' },
		{ name: 'Out', measure: 'bytes' },
		{ name: 'In', measure: 'bytes' },
		{ name: 'Sites', measure: 'hosts' },
		{ name: 'Hosts', measure: 'hosts' },
		{ name: 'Seen outside as' }
	],
	rows: gates.map((g) => ({
		cells: [
			g.name,
			g.out ?? null,
			g.in ?? null,
			sitesOf(g) ?? null,
			g.hosts ?? null,
			g.seen.join(', ')
		]
	}))
});
