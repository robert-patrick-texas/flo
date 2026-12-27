/** From a chart of a page to a pin, from a pin back to its page, and the numbers of an answer that has no chart here. */
import type { Schema } from '#lib/api/client.ts';
import { look, looksFor, type Look, type LookId } from '#lib/dashboards/looks.ts';
import { covered, plural, words } from '#lib/format.ts';
import { selected } from '#lib/frame/states.ts';
import { linkTo } from '#lib/links.ts';
import type { NumberRow, Numbers } from '#lib/table/numbers.ts';
import { at, period } from '#lib/time.ts';

export type Pin = Schema['Pin'];
export type Investigation = Schema['Investigation'];
type Query = Schema['Query'];
type Info = Schema['Info'];

export const MOST_TITLE = 200;
export const MOST_TICKET = 100;
export const MOST_NOTE = 20_000;
export const MOST_PIN_NOTE = 10_000;
export const MOST_PINS = 100;

/** Every site has a place on the map, so its question asks for more rows than any list shows. */
const MAP_ROWS = 100;
/**
 * The looks that can draw the question of a chart, the one that the page most likely used first. A page does not say how it drew
 * its chart: the question does, for what it asks for.
 */
export function looksOf(q: Query): Look[] {
	const looks = looksFor(q);
	const likely: LookId | undefined =
		q.kind === 'ranking' && q.group_by?.[0] === 'near.site' && (q.limit ?? 0) > MAP_ROWS
			? 'map'
			: q.group_by?.[0] === 'far.site_kind'
				? 'waffle'
				: undefined;
	return looks.toSorted((a, b) => Number(b.id === likely) - Number(a.id === likely));
}

/** The times that a chart shows, and not "the last hour": that is another one when the pin is made. */
export const exact = (q: Query, info: Info | undefined): Query =>
	info ? { ...q, time: { from: info.from, to: info.to } } : q;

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
/** null: the picture is a table of its rows. */
export function lookOfPin(p: Pin): Look | null {
	if (!isQuery(p)) return null;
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
	const { selection, search } = p.ask as Partial<Query>;
	const info = infoOf(p);
	return [
		[search, selection?.length || !search ? selected(selection) : ''].filter(Boolean).join('; '),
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

type Fields = Record<string, unknown>;
const isFields = (v: unknown): v is Fields =>
	typeof v === 'object' && v !== null && !Array.isArray(v);
/** The longest list of things in an answer: its rows, whatever they are called. */
function rowsIn(answer: Fields): Fields[] {
	const lists = Object.values(answer).filter(
		(v): v is Fields[] => Array.isArray(v) && v.length > 0 && v.every(isFields)
	);
	return lists.reduce<Fields[]>((a, b) => (b.length > a.length ? b : a), []);
}
const TIME = /^\d{4}-\d\d-\d\dT/;
/** A cell in words, or undefined for what no cell can show, such as a list of points. */
function cell(name: string, v: unknown): string | undefined {
	if (v === undefined) return undefined;
	if (v === null) return 'no data';
	if (typeof v === 'boolean') return v ? 'yes' : 'no';
	if (typeof v === 'string') return TIME.test(v) ? at(v) : v;
	if (typeof v === 'number')
		return name.startsWith('bytes')
			? words(v, 'bytes')
			: v.toLocaleString('en-US', { maximumFractionDigits: 3 });
	if (!isFields(v)) return undefined;
	const text = [v['name'], v['host'], v['address']].find((t) => typeof t === 'string' && t !== '');
	if (typeof text !== 'string') return undefined;
	const port = v['port'];
	return typeof port === 'number' && port > 0 ? `${text}, port ${port}` : text;
}
const headOf = (name: string): string =>
	name.charAt(0).toUpperCase() + name.slice(1).replaceAll('_', ' ');
const hrefOf = (v: unknown): string | undefined =>
	isFields(v) && typeof v['kind'] === 'string' && typeof v['id'] === 'string'
		? linkTo({ kind: v['kind'] as Schema['Ref']['kind'], id: v['id'] })
		: undefined;

/** What a list of conversations shows on its own page. Their fields have more. */
const TALKS: Record<string, string> = {
	near: 'Here',
	far: 'Other end',
	category: 'Application',
	protocol_name: 'Protocol',
	bytes_in: 'In',
	bytes_out: 'Out',
	start: 'Began',
	end: 'Ended'
};
/** Things first, then words, numbers, and times: the settings database keeps no order of the fields. */
const rank = (v: unknown): number =>
	isFields(v) ? 0 : typeof v === 'number' ? 2 : typeof v === 'string' && TIME.test(v) ? 3 : 1;

/** The rows of any other route as a table, with each field that a cell can show. */
export function tableOf(p: Pin): Numbers {
	const rows = rowsIn(p.answer ?? {});
	const first = (n: string): unknown => rows.map((r) => r[n]).find((v) => v != null);
	const talks = p.source === 'listConversations';
	const names = talks
		? Object.keys(TALKS)
		: [...new Set(rows.flatMap((r) => Object.keys(r)))]
				.filter((n) => cell(n, first(n)) !== undefined)
				.sort((a, b) => rank(first(a)) - rank(first(b)));
	return {
		columns: names.map((n) => ({ name: (talks && TALKS[n]) || headOf(n) })),
		rows: rows.map((r): NumberRow => ({
			cells: names.map((n) => (n in r ? (cell(n, r[n]) ?? '') : '')),
			href: hrefOf(r[names[0] ?? ''])
		}))
	};
}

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
