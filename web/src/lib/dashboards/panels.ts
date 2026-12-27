/** From a stored panel to the question that it asks now, and from its answer to rows. */
import type { Schema } from '../api/client.ts';
import type { Answer, Question } from '../ask/ask.ts';
import { viewFor } from '../api/view.ts';
import { covered } from '../format.ts';
import { periodName } from '../frame/periods.ts';
import { period } from '../time.ts';
import { ranked, slotOf, type Ranked } from '../charts/series.ts';
import { isChosen, plain, sameTerm, type Choice, type Term } from '../state/terms.ts';
import { chipText } from '../state/names.svelte.ts';
import { lookOf, type Look, type Panel } from './looks.ts';

export type Content = Schema['DashboardContent'];
type Focus = Schema['Focus'];

/** Steps of the grid, in pixels, with the gap below a panel. contract/openapi/dashboards.yaml says the 80. */
export const STEP = 80;
export const GAP = 16;
export const COLUMNS = 12;
export const MOST_PANELS = 40;
export const MOST_HEIGHT = 12;

/** The height of a panel, without the gap. */
export const heightOf = (steps: number): number => steps * STEP - GAP;

/** The title and the edges of a panel, and the key below a ranking. */
const EDGES = 62;
const KEY = 28;
/** The sentence above the changes. */
const SURE = 26;
const ROW = 27;
const TOUCH_ROW = 40;
const CHANGE = 62;
const HEAD = 30;
/** How many rows a panel of this height has room for. A taller one asks for more. */
export function rowsIn(l: Look, height: number, finger = false): number {
	const room = height - EDGES;
	const row = finger ? TOUCH_ROW : ROW;
	const n =
		l.id === 'changed'
			? (room - SURE) / CHANGE
			: l.id === 'table'
				? (room - HEAD) / (finger ? TOUCH_ROW : 37) - 1 // one is for what was cut
				: (room - KEY) / row;
	return Math.max(1, Math.min(200, Math.floor(n)));
}

/** Squares tell four kinds apart: three rows, and all the others together. */
const SHARES = 3;
/** Every site has a place on the map, so none may be cut. */
const ALL = 500;
const limitOf = (l: Look, q: Question, height: number, finger: boolean): number | undefined =>
	l.id === 'waffle'
		? SHARES
		: l.id === 'map'
			? ALL
			: l.id === 'bars' || l.id === 'table' || l.id === 'changed'
				? rowsIn(l, height, finger)
				: q.limit;

/**
 * The field of the term that a click makes: contract/query.md takes a term without an end as the near one, and says why it
 * should have none. A group alone is about the far end, so near.group keeps its end. undefined: nobody can narrow to it.
 */
export function pickField(field: string): string | undefined {
	if (field === 'data_center' || field === 'conversation') return undefined;
	return field.startsWith('near.') && field !== 'near.group' ? field.slice(5) : field;
}

/** The selection of a panel now: its own terms always, and those of the page unless it keeps its own focus. */
export function focusOf(p: Panel, now: Focus): Focus {
	const own = p.query ?? (p.ask as Partial<Focus> | undefined);
	const mine = own?.selection ?? [];
	if (p.own_focus)
		return {
			selection: mine,
			direction: own?.direction ?? 'both',
			time: own?.time ?? now.time,
			...(own?.search ? { search: own.search } : {})
		};
	const fields = (p.query?.group_by ?? []).map(pickField).filter((f) => f !== undefined);
	// A chart keeps its rows after a click, and dims those that were not chosen.
	const page = (now.selection ?? []).filter((t) => !fields.some((f) => isChosen(t, f)));
	return {
		selection: [...mine, ...page.filter((t) => !mine.some((m) => sameTerm(m, t)))],
		direction: now.direction ?? 'both',
		time: now.time,
		...(own?.search ? { search: own.search } : {})
	};
}

/**
 * What the panel asks. `typed` are the terms of its search text, as POST /search/parse gives them: they can name a router, and
 * then the panel is about what that router saw.
 */
export function questionOf(
	p: Panel,
	now: Focus,
	{ height = heightOf(p.height), finger = false, typed = [] as readonly Term[] } = {}
): Question | null {
	const l = lookOf(p);
	if (!l?.kind || !p.query) return null;
	const focus = focusOf(p, now);
	const limit = limitOf(l, p.query, height, finger);
	return {
		...p.query,
		...focus,
		view: viewFor(p.query.view, [...(focus.selection ?? []), ...typed]),
		...(limit ? { limit } : {})
	};
}

const spanOf = (t: Focus['time']): string =>
	t.from && t.to ? period(Date.parse(t.from), Date.parse(t.to)) : periodName(t).toLowerCase();
/**
 * Beside the title: what the panel is narrowed to by itself, and its period where that is not the one of the page. `info` is that
 * of its answer: another selection can miss data that the note of the page does not know of.
 */
export function noteOf(p: Panel, info?: Schema['Info']): string | undefined {
	const own = p.query ?? (p.ask as Partial<Focus> | undefined);
	const parts = [
		...(own?.selection ?? []).map((t) => chipText(t).value),
		own?.search ?? '',
		p.own_focus && own?.time ? spanOf(own.time) : '',
		info && info.coverage.status !== 'complete' ? covered(info.coverage) : ''
	].filter(Boolean);
	return parts.length > 0 ? parts.join(', ') : undefined;
}

const JOIN = ', ';
const BETWEEN = '\n';
/** Rows by several fields, such as site and application, as rows by one: the shared charts then draw them. */
export function joined(a: Answer): Answer {
	if (a.columns.length < 2) return a;
	return {
		...a,
		columns: [a.columns.join(BETWEEN)],
		rows: a.rows.map((r) => ({
			...r,
			key: [{ id: r.key.map((k) => k.id).join(BETWEEN), name: r.key.map((k) => k.name).join(JOIN) }]
		}))
	};
}
/** The rows of a ranking by any number of fields. One with an application has its color. */
export function rowsOf(a: Answer): Ranked[] {
	const at = a.columns.indexOf('app');
	return ranked(joined(a)).map((r, i) => {
		const app = a.rows[i]?.key[at];
		return app ? { ...r, slot: slotOf(app) } : r;
	});
}

export interface Pick {
	field: string;
	id: string;
	name?: string;
}
/** A row, a cell or a stream names one value for each field. The parts that nobody can narrow to are left out. */
export function picksOf(
	fields: readonly string[],
	ids: readonly string[],
	names: readonly string[] = []
): Pick[] {
	return fields.flatMap((f, i) => {
		const field = pickField(f);
		const id = ids[i];
		if (!field || id === undefined) return [];
		return [{ field, id, ...(names[i] ? { name: names[i] } : {}) }];
	});
}
/** The names come from the answer: one can have a comma of its own. */
export function rowPicks(a: Answer, id: string): Pick[] {
	const row = a.rows.find((r) => r.key.map((k) => k.id).join(BETWEEN) === id);
	return picksOf(
		a.columns,
		id.split(BETWEEN),
		row?.key.map((k) => k.name)
	);
}

const has = (choices: readonly Choice[], p: Pick): boolean =>
	choices.some(
		(c) => isChosen(c.term, p.field) && c.term.values.length === 1 && c.term.values[0] === p.id
	);

/** A click on something with several fields: exactly these, or none of them when they were chosen already. */
export function toggled(choices: readonly Choice[], picks: readonly Pick[]): Choice[] {
	const rest = choices.filter((c) => !picks.some((p) => isChosen(c.term, p.field)));
	if (picks.every((p) => has(choices, p))) return rest;
	return [
		...rest,
		...picks.map((p): Choice => ({ term: { field: p.field, op: 'is', values: [p.id] } }))
	];
}
/** The rows of a ranking by several fields that are chosen: each part of them is. */
export const pickedRows = (
	rows: readonly Ranked[],
	a: Answer,
	picked: (field: string) => string[]
): string[] => {
	const parts = a.columns.map((f) => picked(pickField(f) ?? ''));
	if (parts.every((p) => p.length === 0)) return [];
	return rows
		.filter((r) =>
			r.id.split(BETWEEN).every((id, i) => (parts[i]?.length ?? 0) === 0 || parts[i]?.includes(id))
		)
		.map((r) => r.id);
};

const ROUTERS = new Set(['router', 'interface', 'circuit', 'role']);
/**
 * A question of any page as the question of a panel that follows its dashboard: without what the page had selected. When that
 * named the router, nothing says any more which interfaces are meant, so it is about counted traffic again.
 */
export function without(q: Question, page: readonly Term[]): Question {
	const selection = (q.selection ?? []).filter((t) => !page.some((p) => sameTerm(p, t)));
	const names = selection.some((t) => t.op !== 'not' && ROUTERS.has(plain(t.field)));
	const lost = q.view === 'interface' && !names && !q.group_by?.includes('data_center');
	return { ...q, selection, view: lost ? 'counted' : q.view };
}

export function freshId(panels: readonly { id: string }[]): string {
	const highest = Math.max(0, ...panels.map((p) => Number(/^p(\d+)$/.exec(p.id)?.[1] ?? 0)));
	return `p${highest + 1}`;
}

/** Whether two selections ask for the same. The order of the terms says nothing. */
export function sameFocus(a: Focus, b: Focus): boolean {
	const text = (f: Focus): string =>
		JSON.stringify([
			(f.selection ?? []).map((t) => [t.field, t.op ?? 'is', ...t.values].join(BETWEEN)).sort(),
			f.search ?? '',
			f.direction ?? 'both',
			f.time.preset ?? f.time.last ?? [Date.parse(f.time.from ?? ''), Date.parse(f.time.to ?? '')]
		]);
	return text(a) === text(b);
}
