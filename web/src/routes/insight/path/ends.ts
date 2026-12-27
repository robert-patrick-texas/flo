/** The two ends of a path, as the selection names them. */
import { plain, type Term } from '#lib/state/terms.ts';

export interface Ends {
	near: Term;
	far: Term;
	/** The rest of the selection, which narrows the traffic between them. */
	rest: Term[];
}

const PLACES = new Set(['site', 'host', 'address']);
/** A path shows every router, so it cannot be held to one. A size belongs to one conversation. */
const UNFIT = new Set([
	'router',
	'interface',
	'circuit',
	'carrier',
	'role',
	'bytes',
	'packets',
	'seconds'
]);

const isEnd = (t: Term): boolean =>
	(t.op ?? 'is') === 'is' && PLACES.has(plain(t.field)) && !/^(src|dst)\./.test(t.field);
const isFar = (t: Term): boolean => t.field.startsWith('far.');
const one = (t: Term, value: string | undefined): Term => ({
	...t,
	values: value === undefined ? [] : [value]
});

/** What a path can take of the selection, and whether something had to be left out. */
export const fit = (terms: readonly Term[]): Term[] =>
	terms.filter((t) => !UNFIT.has(plain(t.field)));

/**
 * Two terms that name one end each, or one term with two values: whoever chooses two sites on this page asks for the way
 * between them. null: the selection does not name two ends.
 */
export function endsOf(terms: readonly Term[]): Ends | null {
	const ends = terms.filter(isEnd);
	const [a, b] = ends;
	if (a && !b && a.values.length === 2)
		return {
			near: one(a, a.values[0]),
			far: one(a, a.values[1]),
			rest: terms.filter((t) => t !== a)
		};
	if (!a || !b || ends.length !== 2 || a.values.length !== 1 || b.values.length !== 1) return null;
	const [near, far] = isFar(a) && !isFar(b) ? [b, a] : [a, b];
	if (isFar(near)) return null;
	return { near, far, rest: terms.filter((t) => t !== a && t !== b) };
}

/** An end in the form of the API: a host, or site/ID. */
export const wire = (t: Term): string =>
	plain(t.field) === 'site' ? `site/${t.values[0] ?? ''}` : (t.values[0] ?? '');
