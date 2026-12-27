/**
 * The page of a thing has that thing in its selection: every chart of Explore then works on it as it is, and the selection
 * goes along to the next page.
 */
import { subjectOf } from '../explore/subject.ts';
import { read, write, type Choice, type Term } from '../state/terms.ts';

/** A URL that nobody changes: that of the page, or that of a load function. */
type At = Pick<URL, 'pathname'> & { searchParams: Pick<URLSearchParams, 'entries' | 'get'> };
type Keep = (choices: Choice[]) => string;
type Find = (key: string) => Choice[] | null;

const holds = (term: Term, field: string, id: string): boolean =>
	term.field === field &&
	(term.op ?? 'is') === 'is' &&
	term.values.length === 1 &&
	term.values[0] === id;

/** The address of the page `path` about one thing. null: the address that is there says it already. */
export function held(
	url: At,
	path: string,
	field: string,
	id: string,
	keep: Keep,
	find: Find
): string | null {
	const view = read(url.searchParams, find);
	if (url.pathname === path && view.choices.some((c) => holds(c.term, field, id))) return null;
	const term: Choice = { term: { field, op: 'is', values: [id] } };
	const query = write({ ...view, choices: [term, ...view.choices] }, keep);
	// What the page keeps beside the selection, such as "split", stays.
	const own = new Set(['is', 'not', 'over', 'under', 'own', 'dir', 't', 'z']);
	for (const [name, value] of url.searchParams.entries())
		if (!own.has(name)) query.set(name, value);
	return `${path}?${query.toString()}`;
}

/** The protocols that have ports, as in internal/category. The later parts of a cut packet have port 0, and that is one too. */
const WITH_PORTS = new Set(['tcp', 'udp', 'dccp', 'sctp', 'udp-lite']);

/** "tcp/443", as the search box takes it. A protocol without ports has only its name. */
export function serviceOf(protocol: string, port: number): string {
	const name = protocol.toLowerCase();
	return WITH_PORTS.has(name) ? `${name}/${port}` : name;
}

/** The host that a page is about: the one of the selection, or the near one of two. null: none is chosen. */
export function hostIn(terms: readonly Term[]): string | null {
	const subject = subjectOf(terms);
	return subject.kind === 'address'
		? subject.address
		: subject.kind === 'pair'
			? subject.near
			: null;
}
