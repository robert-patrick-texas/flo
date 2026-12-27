/** What the page Security says about its answers. */
import type { Schema } from '#lib/api/client.ts';
import type { Tone } from '#lib/admin/words.ts';
import { count, plural } from '#lib/format.ts';
import type { Numbers } from '#lib/table/numbers.ts';

export type Contact = Schema['Contact'];
export type Verdict = Contact['verdict'];
export type Fan = Schema['HostFanOut'];

/** In the order in which a person has to look at them. */
export const VERDICTS: readonly { id: Verdict; name: string; next: string; tone: Tone }[] = [
	{ id: 'through', name: 'Got through', next: 'Act on these first', tone: 'error' },
	{ id: 'tried', name: 'Tried, and was stopped', next: 'Look at the host', tone: 'attention' },
	{ id: 'not-known', name: 'Not known', next: 'A router was missing', tone: 'neutral' },
	{ id: 'blocked', name: 'Stopped on its way in', next: 'The firewall did its work', tone: 'good' }
];

/** A host and an address with traffic both ways are two rows, and one contact. */
const pairOf = (c: Contact): string => `${c.host.address} ${c.far.address}`;
export const pairs = (rows: readonly Contact[]): number => new Set(rows.map(pairOf)).size;
export const having = (rows: readonly Contact[], verdict: Verdict): Contact[] =>
	rows.filter((c) => c.verdict === verdict);

/** The most rows that the API gives. */
const MOST = 1000;

/** The answer first: the worst that happened, or that nothing did. "Nothing" only when nothing is missing. */
export function headline({ items, info }: Schema['Contacts']): string {
	const least = items.length >= MOST ? 'At least ' : '';
	const said = (n: number, one: string, many: string): string =>
		`${least}${count(n)} ${n === 1 ? one : many}`;
	const through = pairs(having(items, 'through'));
	if (through > 0)
		return said(through, 'contact got through the firewall', 'contacts got through the firewall');
	const tried = pairs(having(items, 'tried'));
	if (tried > 0)
		return said(
			tried,
			'contact from inside was stopped at the firewall',
			'contacts from inside were stopped at the firewall'
		);
	const open = pairs(having(items, 'not-known'));
	if (open > 0)
		return said(
			open,
			'contact, and flo cannot tell whether it got through',
			'contacts, and flo cannot tell whether they got through'
		);
	if (items.length > 0)
		return said(
			pairs(items),
			'contact, stopped by the firewall',
			'contacts, all stopped by the firewall'
		);
	if (info.coverage.status === 'complete') return 'No contact with a watched or threat range';
	return info.coverage.status === 'none'
		? 'Nothing is known of this period'
		: 'No contact is known, and data is missing';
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
