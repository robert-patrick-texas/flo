/** What the selection is about: one address, two, one line, or none of these. Then Explore has a tab for it. */
import type { Schema } from '../api/client.ts';
import { chipText } from '../state/names.svelte.ts';
import { endOf, plain } from '../state/terms.ts';
import { SITES } from './ways.ts';

type Term = Schema['Term'];
export type Subject =
	| { kind: 'none' }
	| { kind: 'address'; address: string }
	| { kind: 'pair'; near: string; far: string }
	| { kind: 'interface' | 'circuit'; id: string };

/** One address. A range has a slash, and a host name has a letter that no address has. */
const isAddress = (text: string): boolean =>
	/^(\d{1,3}(\.\d{1,3}){3}|[0-9a-f:.]*:[0-9a-f:.]*)$/i.test(text);

/** The only value of a term that says what is chosen. */
const only = (t: Term): string | undefined =>
	(t.op ?? 'is') === 'is' && t.values.length === 1 ? t.values[0] : undefined;

function addresses(terms: readonly Term[]): { end: string; address: string }[] {
	return terms.flatMap((t) => {
		const value = only(t);
		if (!['host', 'address'].includes(plain(t.field)) || !value || !isAddress(value)) return [];
		return [{ end: t.field.includes('.') ? (t.field.split('.')[0] ?? '') : '', address: value }];
	});
}

/** The one line that is chosen, whatever else is chosen beside it. */
export function lineIn(
	terms: readonly Term[]
): { kind: 'interface' | 'circuit'; id: string } | null {
	const lines = terms.filter((t) => ['interface', 'circuit'].includes(t.field));
	const id = lines.length === 1 && lines[0] ? only(lines[0]) : undefined;
	return id ? { kind: lines[0]?.field === 'circuit' ? 'circuit' : 'interface', id } : null;
}

export function subjectOf(terms: readonly Term[]): Subject {
	const hosts = addresses(terms);
	const at = (...ends: string[]): string | undefined =>
		hosts.find((h) => ends.includes(h.end))?.address;
	const [near, far] = [at('near', 'src'), at('far', 'dst')];
	if (near && far) return { kind: 'pair', near, far };
	if (hosts.length === 1 && hosts[0]) return { kind: 'address', address: hosts[0].address };
	return lineIn(terms) ?? { kind: 'none' };
}

/** What names a place or a thing, the closest first. The words before the headline come from the first one there is. */
const PLACES = [
	'host',
	'address',
	'server',
	'interface',
	'circuit',
	'router',
	'site',
	'range',
	'region',
	'label',
	'organization',
	'group',
	'provider',
	'site_kind',
	'role',
	'carrier'
];

/** What the traffic is about while no place is chosen. */
export const ALL = 'All sites';
/**
 * "S14 Georgia", "192.0.2.77 and 198.51.100.14", or "All sites". In and out are those of the near end, so what stands at the
 * other one does not own them: "All sites with DC1".
 */
export function scopeOf(terms: readonly Term[]): string {
	const subject = subjectOf(terms);
	if (subject.kind === 'pair') return `${subject.near} and ${subject.far}`;
	const named = (field: string): Term[] =>
		terms.filter((t) => plain(t.field) === field && (t.op ?? 'is') === 'is');
	for (const field of PLACES) {
		const term = named(field).find((t) => endOf(t.field) === 'near');
		if (term) return field === 'role' ? `${chipText(term).value} interfaces` : chipText(term).value;
	}
	const other = PLACES.flatMap(named)[0];
	return other ? `${ALL} with ${chipText(other).value}` : ALL;
}

const OTHERS = [
	'host',
	'address',
	'server',
	'label',
	'organization',
	'range',
	'router',
	'interface',
	'circuit'
];
/**
 * Where the near end is, for "Started at the site". It is a site unless something else is chosen: then "at the site" would
 * say more than anybody knows. An address can be outside, and then "here" would read as your own network. src. and dst. say of no end
 * that it is near.
 */
export function startsAt(terms: readonly Term[]): 'at the site' | 'by this address' | 'here' {
	const near = (fields: string[]): boolean =>
		terms.some(
			(t) => (t.op ?? 'is') === 'is' && endOf(t.field) === 'near' && fields.includes(plain(t.field))
		);
	if (near(SITES) || !near(OTHERS)) return 'at the site';
	return subjectOf(terms).kind === 'address' && near(['host', 'address'])
		? 'by this address'
		: 'here';
}
