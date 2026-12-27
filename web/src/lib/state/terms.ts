/**
 * The selection as the address of a page says it, and back:
 *
 *     ?is=site:101,114&not=app:106&dir=in&t=24h&z=20261226T1400/20261226T1500
 *
 * A term with an address, a host or typed text is private: it would stay in the history of the browser and in the logs of a
 * proxy. The address of the page holds only a key for those, and own.ts keeps them in this tab. To send such a view to
 * someone, there is Share.
 */
import type { Schema } from '../api/client.ts';

export type Term = Schema['Term'];
export type TimeRange = Schema['TimeRange'];
export type Op = NonNullable<Term['op']>;
/** What the page draws. total is in and out added up; the API is asked for both. */
export type Direction = 'both' | 'in' | 'out' | 'total';
export interface Part {
	from: number;
	to: number;
}
/** A term with the words of its chip, where they are known. */
export interface Choice {
	term: Term;
	label?: string;
	restricted?: boolean;
}
export interface View {
	choices: Choice[];
	direction: Direction;
	whole: TimeRange;
	/** The part of the whole period that the charts show. */
	part: Part | null;
	/** The key of the private terms, when this tab does not have them. */
	lost?: string;
	/** The address had more terms than the API takes. The rest is not in `choices`. */
	cut?: true;
}

const OPS: readonly Op[] = ['is', 'not', 'over', 'under'];
const DIRECTIONS: readonly Direction[] = ['both', 'in', 'out', 'total'];
const PRIVATE = new Set(['address', 'host', 'conversation', 'router_app']);
const PRESETS = ['today', 'yesterday', 'today-and-yesterday'] as const;
/** The API takes no more (contract/openapi/query.yaml). */
export const MOST_TERMS = 50;
export const USUAL: TimeRange = { preset: 'today-and-yesterday' };

/** "near.site" is about the field "site". */
export const plain = (field: string): string => field.replace(/^(near|far|src|dst)\./, '');

/** Without an end, a field is about the near one, and a traffic group about the far one (contract/query.md). */
export const endOf = (field: string): string =>
	field.includes('.') ? (field.split('.')[0] ?? '') : field === 'group' ? 'far' : 'near';

/** A chart by site is not asked for the chosen sites alone: it keeps every site and dims the others. */
export const isAbout = (term: Term, field: string): boolean =>
	plain(term.field) === plain(field) && endOf(term.field) === endOf(field);

export const isPrivate = (term: Term): boolean => PRIVATE.has(plain(term.field));

export const sameTerm = (a: Term, b: Term): boolean =>
	a.field === b.field &&
	(a.op ?? 'is') === (b.op ?? 'is') &&
	a.values.join('\n') === b.values.join('\n');

/** Whether a term is a choice of values of this field: the chart about it shows these, and dims the others. */
export const isChosen = (term: Term, field: string): boolean =>
	(term.op ?? 'is') === 'is' && isAbout(term, field);

const SIZES = new Set(['bytes', 'packets', 'seconds']);
/** A size or a duration belongs to a whole conversation: no chart can answer it (contract/query.md). */
export const hasSize = (terms: readonly Term[]): boolean => terms.some((t) => SIZES.has(t.field));

/** The first of each term. */
const distinct = (choices: readonly Choice[]): Choice[] =>
	choices.filter((c, i) => choices.findIndex((d) => sameTerm(c.term, d.term)) === i);

const stamp = (at: number): string => new Date(at).toISOString().slice(0, 16).replace(/[-:]/g, '');
function unstamp(text: string): number | null {
	const m = /^(\d{4})(\d\d)(\d\d)T(\d\d)(\d\d)$/.exec(text);
	const at = m ? Date.parse(`${m[1]}-${m[2]}-${m[3]}T${m[4]}:${m[5]}:00Z`) : NaN;
	return Number.isNaN(at) ? null : at;
}
function readPart(text: string | null): Part | null {
	const [a, b] = (text ?? '').split('/').map(unstamp);
	return a != null && b != null && b > a ? { from: a, to: b } : null;
}

export function exact(part: Part): TimeRange {
	return { from: new Date(part.from).toISOString(), to: new Date(part.to).toISOString() };
}
/** null: it follows the clock, so only an answer knows its times. */
export const partOf = ({ from, to }: TimeRange): Part | null =>
	from && to ? { from: Date.parse(from), to: Date.parse(to) } : null;

function writeTime(t: TimeRange): string {
	if (t.preset) return t.preset;
	if (t.last) return t.last;
	return t.from && t.to ? `${stamp(Date.parse(t.from))}/${stamp(Date.parse(t.to))}` : '';
}
export const sameTime = (a: TimeRange, b: TimeRange): boolean => writeTime(a) === writeTime(b);
export function readTime(text: string | null): TimeRange {
	const preset = PRESETS.find((p) => p === text);
	if (preset) return { preset };
	if (text && /^[1-9]\d{0,3}[mhd]$/.test(text)) return { last: text };
	const part = readPart(text);
	return part ? exact(part) : USUAL;
}

function readTerm(op: Op, text: string): Term | null {
	const at = text.indexOf(':');
	if (at < 1) return null;
	try {
		const values = text
			.slice(at + 1)
			.split(',')
			.map(decodeURIComponent)
			.filter((v) => v !== '');
		return values.length > 0
			? { field: text.slice(0, at), op, values: [...new Set(values)] }
			: null;
	} catch {
		return null; // a % that is not part of a code
	}
}

/** `keep` stores the private terms and gives their key. */
export function write(view: View, keep: (choices: Choice[]) => string): URLSearchParams {
	const out = new URLSearchParams();
	const choices = distinct(view.choices);
	for (const { term } of choices)
		if (!isPrivate(term))
			out.append(
				term.op ?? 'is',
				`${term.field}:${term.values.map((v) => encodeURIComponent(v)).join(',')}`
			);
	const own = choices.filter((c) => isPrivate(c.term));
	if (own.length > 0) out.set('own', keep(own));
	else if (view.lost) out.set('own', view.lost);
	if (view.direction !== 'both') out.set('dir', view.direction);
	const time = writeTime(view.whole);
	if (time !== '' && time !== writeTime(USUAL)) out.set('t', time);
	if (view.part) out.set('z', `${stamp(view.part.from)}/${stamp(view.part.to)}`);
	return out;
}

/** `find` gives the private terms of a key, or null when this tab does not have them. */
export function read(
	from: { entries(): Iterable<[string, string]>; get(name: string): string | null },
	find: (key: string) => Choice[] | null
): View {
	const choices: Choice[] = [];
	for (const [name, text] of from.entries()) {
		const op = OPS.find((o) => o === name);
		const term = op ? readTerm(op, text) : null;
		if (term) choices.push({ term });
	}
	const key = from.get('own');
	const own = key ? find(key) : null;
	const all = distinct([...choices, ...(own ?? [])]);
	return {
		choices: all.slice(0, MOST_TERMS),
		direction: DIRECTIONS.find((d) => d === from.get('dir')) ?? 'both',
		whole: readTime(from.get('t')),
		part: readPart(from.get('z')),
		...(key && !own ? { lost: key } : {}),
		...(all.length > MOST_TERMS ? { cut: true } : {})
	};
}
