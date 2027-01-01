/** From a chart of a page to a pin, and from a pin back to its page. */
import type { Schema } from '#lib/api/client.ts';
import { look, looksFor, type Look, type LookId } from '#lib/dashboards/looks.ts';
import { covered, plural } from '#lib/format.ts';
import { aboutOf, selected } from '#lib/frame/states.ts';
import { period } from '#lib/time.ts';
import { PAIRS } from '../insight/relationships/matrix.ts';

export type Pin = Schema['Pin'];
export type Investigation = Schema['Investigation'];
type Query = Schema['Query'];
type Info = Schema['Info'];

export const MOST_TITLE = 200;
export const MOST_TICKET = 100;
export const MOST_NOTE = 20_000;
export const MOST_PIN_NOTE = 10_000;
export const MOST_PINS = 100;

/** Every site has a place on the map, so its question asks for more rows than any list does. */
const MAP_ROWS = 500;
/**
 * The looks that can draw the question of a chart, the one that the page most likely used first. A page does not say how it drew
 * its chart: the question does, for what it asks for.
 */
export function looksOf(q: Query): Look[] {
	const looks = looksFor(q);
	const likely: LookId | undefined =
		q.kind === 'ranking' && q.group_by?.[0] === 'near.site' && (q.limit ?? 0) >= MAP_ROWS
			? 'map'
			: q.group_by?.[0] === 'far.site_kind'
				? 'waffle'
				: undefined;
	return looks.toSorted((a, b) => Number(b.id === likely) - Number(a.id === likely));
}

/**
 * The times that a chart shows, and not "the last hour": that is another one when the pin is made. Two fixed times stay as they
 * were asked: an answer can begin a little earlier, and a longer question can get coarser steps.
 */
export const exact = (q: Query, info: Info | undefined): Query =>
	info && !(q.time.from && q.time.to) ? { ...q, time: { from: info.from, to: info.to } } : q;

/**
 * The pin that a question on the page belongs to. Its chart can be pinned again, to another investigation, and must then open the
 * page that it came from, and not the page of this investigation.
 */
export const pinOf = new WeakMap<object, Pin>();

const TOTAL = 'total';
/** A page with its choices of how to draw. The selection is not in it: it can hold an address. */
export function pageOf(path: string, options: Record<string, string>, total: boolean): string {
	const text = new URLSearchParams({ ...options, ...(total ? { [TOTAL]: '1' } : {}) }).toString();
	const page = text ? `${path}?${text}` : path;
	return page.length > MOST_TITLE ? path.slice(0, MOST_TITLE) : page;
}
export function partsOf(page: string): {
	path: string;
	options: Record<string, string>;
	total: boolean;
} {
	const [path = '', text = ''] = page.split('?', 2);
	const { [TOTAL]: total, ...options } = Object.fromEntries(new URLSearchParams(text));
	return { path, options, total: total !== undefined };
}

/** What a pin looks at. The page may have had more selected than its chart asked for. */
export function focusOf(p: Pin): Schema['Focus'] {
	const ask = p.ask as Partial<Schema['Focus']> & { from?: string; to?: string };
	const own = p.focus ?? ask;
	return {
		selection: own.selection ?? [],
		direction: own.direction ?? 'both',
		time: ask.time ?? {
			...(ask.from ? { from: ask.from } : {}),
			...(ask.to ? { to: ask.to } : {})
		},
		...(own.search ? { search: own.search } : {})
	};
}

export const isQuery = (p: Pin): boolean => p.source === 'query';
/** null: the picture is a table of its rows, or of the pairs in a matrix. */
export function lookOfPin(p: Pin): Look | null {
	if (!isQuery(p) || p.visual === PAIRS) return null;
	const fits = looksFor(p.ask as unknown as Query);
	return fits.find((l) => l.id === p.visual) ?? fits[0] ?? look('table');
}

export const answerOf = (p: Pin): Schema['Answer'] => p.answer as unknown as Schema['Answer'];
export const infoOf = (p: Pin): Info | undefined => (p.answer as { info?: Info } | undefined)?.info;

/** "Dec 26, 10:00 to 11:00 EST" */
export function periodOf(p: Pin): string {
	const { time } = focusOf(p);
	const [from, to] = [infoOf(p)?.from ?? time.from, infoOf(p)?.to ?? time.to];
	return from && to ? period(Date.parse(from), Date.parse(to)) : '';
}
/** What a printed chart must say to be read alone: which traffic, when, and how complete. */
export function captionOf(p: Pin): string {
	const { search } = p.ask as Partial<Query>;
	const terms = aboutOf(p.ask);
	const info = infoOf(p);
	return [
		[search, terms.length > 0 || !search ? selected(terms) : ''].filter(Boolean).join('; '),
		periodOf(p),
		info ? covered(info.coverage) : ''
	]
		.filter(Boolean)
		.join('  ·  ');
}

/** "3 charts, 1 without its detail" */
export function chartsOf(x: Investigation): string {
	const n = x.expired_pins ?? 0;
	const all = plural(x.pins.length, 'chart');
	return n > 0 ? `${all}, ${n === x.pins.length ? 'all' : n} without detail` : all;
}

/** The order after a pin went up or down by one. */
export function moved<T>(all: readonly T[], from: number, by: 1 | -1): T[] {
	const to = from + by;
	const one = all[from];
	if (one === undefined || to < 0 || to >= all.length) return [...all];
	return all.toSpliced(from, 1).toSpliced(to, 0, one);
}
export const changeOf = ({ id, title, note }: Pin): Schema['PinChange'] => ({
	id,
	title,
	...(note ? { note } : {})
});

/** The charts of an investigation as a small drawing: the first ones, two in a row. */
export const sketchOf = (pins: readonly Pin[]): Schema['Panel'][] =>
	pins.slice(0, 4).map((p, i, all) => {
		const l = lookOfPin(p);
		return {
			id: p.id,
			title: p.title,
			visual: l?.visual ?? 'table',
			width: all.length === 1 || (i === all.length - 1 && i % 2 === 0) ? 12 : 6,
			height: all.length > 2 ? 4 : 8,
			...(isQuery(p) ? { query: p.ask as unknown as Query } : {})
		};
	});
