/** What the page Security says about its answers. */
import type { Schema } from '#lib/api/client.ts';
import type { Tone } from '#lib/admin/words.ts';
import { count, plural } from '#lib/format.ts';
import type { Numbers } from '#lib/table/numbers.ts';

export type Contact = Schema['Contact'];
export type Verdict = Contact['verdict'];
export type Fan = Schema['HostFanOut'];

interface Kind {
	id: Verdict | 'watched';
	name: string;
	next: string;
	tone: Tone;
	has: (c: Contact) => boolean;
}
const threat = (c: Contact): boolean => c.watch.class === 'threat';
const verdict = (id: Verdict, name: string, next: string, tone: Tone): Kind => ({
	id,
	name,
	next,
	tone,
	has: (c) => threat(c) && c.verdict === id
});

/**
 * In the order in which a person has to look at them. The verdicts are about threats, which should be stopped. A watched range is
 * allowed, so its contacts are no fault, and stand apart.
 */
export const KINDS: readonly Kind[] = [
	verdict('through', 'Got through', 'Act on these first', 'error'),
	verdict('tried', 'Tried, and was stopped', 'Look at the host', 'attention'),
	verdict('not-known', 'Not known', 'Each says why', 'neutral'),
	verdict('blocked', 'Stopped on its way in', 'The firewall did its work', 'good'),
	{
		id: 'watched',
		name: 'With a watched range',
		next: 'Allowed, and of interest',
		tone: 'neutral',
		has: (c) => !threat(c)
	}
];
/** The words for the verdict of a contact, of a watched range too. */
export const of = (c: Contact): Kind => KINDS.find((k) => k.id === c.verdict) as Kind;

/** A host and an address with traffic both ways are two rows, and one contact. */
const pairOf = (c: Contact): string => `${c.host.address} ${c.far.address}`;
export const pairs = (rows: readonly Contact[]): number => new Set(rows.map(pairOf)).size;

/** The most rows that the API gives. */
const MOST = 1000;

/** What to say of each kind, for one and for more. */
const SAY: Record<Kind['id'], readonly [string, string]> = {
	through: [
		'contact with a threat got through the firewall',
		'contacts with a threat got through the firewall'
	],
	tried: [
		'contact with a threat from inside, stopped at the firewall',
		'contacts with a threat from inside, stopped at the firewall'
	],
	'not-known': [
		'contact with a threat, and flo cannot tell whether it got through',
		'contacts with a threat, and flo cannot tell whether they got through'
	],
	blocked: [
		'contact with a threat, stopped by the firewall',
		'contacts with a threat, all stopped by the firewall'
	],
	watched: ['contact with a watched range', 'contacts with a watched range']
};

/** The answer first: the worst that happened, or that nothing did. "Nothing" only when nothing is missing. */
export function headline({ items, ranges, info }: Schema['Contacts']): string {
	if (ranges === 0) return 'No range is watched yet';
	const worst = KINDS.find((k) => items.some(k.has));
	if (worst) {
		const n = pairs(items.filter(worst.has));
		return `${items.length >= MOST ? 'At least ' : ''}${count(n)} ${SAY[worst.id][n === 1 ? 0 : 1]}`;
	}
	if (info.coverage.status === 'complete') return 'No contact with a watched or threat range';
	return info.coverage.status === 'none'
		? 'Nothing is known of this period'
		: 'No contact is known, and data is missing';
}

/**
 * What answers say about themselves, once each: that a list is cut, or what it could not compare with. The notice about missing data
 * shows it only for an answer that is not complete.
 */
export function notesOf(infos: readonly (Schema['Info'] | undefined)[]): string[] {
	const [first, ...others] = infos;
	const said = first && first.coverage.status !== 'complete' ? first.coverage.notes : [];
	const all = [first, ...others].flatMap((i) => i?.coverage.notes ?? []);
	return [...new Set(all)].filter((n) => !said.includes(n));
}

/** How many times the usual value something is: "12 times". */
export function times(now: number, usual: number | null): string {
	if (usual === null) return 'not known';
	if (usual === 0) return now === 0 ? 'as usual' : 'usually none';
	const n = now / usual;
	return n >= 10 ? `${count(n)} times` : `${n.toFixed(1)} times`;
}

/** The sentence over the patterns. */
export function patterns({ items, info }: Schema['FanOuts']): string {
	const first = items[0];
	if (first) return `${nameOf(first.host)} contacted ${plural(first.hosts, 'host')} in one hour`;
	return info.coverage.status === 'complete'
		? 'No host began a conversation'
		: 'No conversation is known, and data is missing';
}

export const nameOf = (end: Schema['FlowEnd']): string => end.name.split('.')[0] || end.address;

/** A place on a scale that counts in tens, from 0 at 1 to 1 at the highest. What is under 1 stands at 1. */
export const place = (value: number, most: number): number =>
	most <= 1 ? 0 : Math.log10(Math.max(1, value)) / Math.log10(most);

/** The next power of ten: the end of such a scale. */
export const top = (most: number): number =>
	10 ** Math.max(1, Math.ceil(Math.log10(Math.max(1, most))));
export const tens = (most: number): number[] =>
	Array.from({ length: Math.round(Math.log10(most)) + 1 }, (_, i) => 10 ** i);

const NO_END = 'No end';
/** The day on which a range is no longer watched, and whether that is soon. Days are those of UTC, as in the API. */
export function ending(expires: string | null, now: number): { text: string; tone?: Tone } {
	if (expires === null) return { text: NO_END };
	const left = Math.floor((Date.parse(`${expires}T00:00:00Z`) - now) / 86_400_000) + 1;
	if (left < 0) return { text: `Ended ${expires}`, tone: 'attention' };
	return left <= 14 ? { text: `${expires}, soon`, tone: 'attention' } : { text: expires };
}

/** The search backward in a few words. */
export function searched(s: Schema['BackwardSearch'] | undefined): string {
	switch (s?.state) {
		case 'waiting':
			return 'The search waits for its turn.';
		case 'running':
			return `Searching: ${Math.floor(s.progress * 100)}% of the stored days.`;
		case 'failed':
			return `The search failed. ${s.summary ?? ''}`.trim();
		case 'done':
			return s.summary ?? 'The search is done.';
	}
	return 'Not searched.';
}

export const fanNumbers = (rows: readonly Fan[]): Numbers => ({
	columns: [
		{ name: 'Host' },
		{ name: 'Hosts contacted in its busiest hour', measure: 'hosts' },
		{ name: 'Usual for that hour', measure: 'hosts' }
	],
	rows: rows.map((f) => ({ cells: [nameOf(f.host), f.hosts, f.usual] }))
});
