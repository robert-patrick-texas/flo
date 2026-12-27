/** A dashboard as a file, and a file or an earlier version as a dashboard. What does not fit is refused here, with the reason. */
import type { Schema } from '../api/client.ts';
import { MOST_HEIGHT, MOST_PANELS, COLUMNS, type Content } from './panels.ts';
import type { Panel } from './looks.ts';
import type { Term, TimeRange } from '../state/terms.ts';

export type Input = Schema['DashboardInput'];
/** The API takes no larger body. */
export const MOST_BYTES = 1_000_000;
const KIND = 'flo-dashboard';
/** The longest name of a dashboard, and the longest title of a panel. */
export const MOST_NAME = 120;
const COPY = ' (copy)';
export const copyName = (name: string): string => name.slice(0, MOST_NAME - COPY.length) + COPY;

type Query = Schema['Query'];
/** Every word that the contract allows. The type check fails when one of them is missing here. */
type Words<T extends string | undefined> = Record<NonNullable<T>, true>;
const VISUALS: Words<Panel['visual']> = {
	line: true,
	area: true,
	bars: true,
	table: true,
	number: true,
	heatmap: true,
	waffle: true,
	sankey: true,
	matrix: true,
	graph: true,
	scatter: true,
	map: true,
	slider: true,
	text: true
};
const KINDS: Words<Query['kind']> = { total: true, series: true, ranking: true, cross: true };
const VIEWS: Words<Query['view']> = { counted: true, interface: true, outside: true };
const MEASURES: Words<Query['measure']> = {
	bits_per_second: true,
	bytes: true,
	packets_per_second: true,
	packets: true,
	flows: true,
	hosts: true
};
const ORDERS: Words<Query['order']> = {
	both: true,
	in: true,
	out: true,
	change: true,
	grew: true,
	change_percent: true,
	name: true
};
const DIRECTIONS: Words<Query['direction']> = { both: true, in: true, out: true };
const OPS: Words<Term['op']> = { is: true, not: true, over: true, under: true };
const PRESETS: Words<TimeRange['preset']> = {
	today: true,
	yesterday: true,
	'today-and-yesterday': true
};
const WITH: Words<Schema['Compare']['with']> = {
	previous: true,
	'day-before': true,
	'week-before': true,
	period: true
};

type Loose = Record<string, unknown>;
const isObject = (v: unknown): v is Loose =>
	typeof v === 'object' && v !== null && !Array.isArray(v);

export class NotADashboard extends Error {}

function panelOf(v: unknown, at: number): Panel {
	const wrong = (what: string): never => {
		throw new NotADashboard(`Panel ${at + 1} ${what}.`);
	};
	if (!isObject(v)) return wrong('is not a panel');
	const { id, title, visual, width, height } = v;
	if (typeof id !== 'string' || id === '') wrong('has no ID');
	if (typeof title !== 'string') wrong('has no title');
	if (!oneOf(VISUALS)(visual)) wrong('is of a kind that flo does not know');
	const inside = (n: unknown, most: number): boolean =>
		Number.isInteger(n) && (n as number) >= 1 && (n as number) <= most;
	if (!inside(width, COLUMNS) || !inside(height, MOST_HEIGHT))
		wrong('has a size that does not fit');
	for (const part of ['query', 'ask'] as const) {
		const body = v[part];
		if (body === undefined) continue;
		if (!isObject(body) || !isFocus(body)) wrong('has a question that flo cannot read');
	}
	if (isObject(v['query']) && !isQuery(v['query'])) wrong('has a question that flo cannot read');
	if (!or(v['text'], isText)) wrong('has a text that flo cannot read');
	return v as unknown as Panel;
}
const isTexts = (v: unknown): v is string[] =>
	Array.isArray(v) && v.every((x) => typeof x === 'string');
/** Whether a part is missing, or as it has to be. */
const or = (v: unknown, fits: (v: unknown) => boolean): boolean => v === undefined || fits(v);
const oneOf =
	(words: object) =>
	(v: unknown): boolean =>
		typeof v === 'string' && Object.hasOwn(words, v);
const isText = (v: unknown): boolean => typeof v === 'string';
const isNumber = (v: unknown): boolean => typeof v === 'number' && v >= 0;
const isDate = (v: unknown): v is string => typeof v === 'string' && !Number.isNaN(Date.parse(v));

const LAST = /^[1-9]\d{0,3}[mhd]$/;
/** One of the three ways to say a period, and one that the page can read. */
function isTime(v: unknown): boolean {
	if (!isObject(v)) return false;
	const { last, preset, from, to } = v;
	if (last !== undefined) return typeof last === 'string' && LAST.test(last);
	if (preset !== undefined) return oneOf(PRESETS)(preset);
	return isDate(from) && isDate(to) && Date.parse(from) < Date.parse(to);
}
const isTerm = (v: unknown): boolean =>
	isObject(v) &&
	isText(v['field']) &&
	or(v['op'], oneOf(OPS)) &&
	isTexts(v['values']) &&
	v['values'].length > 0;
const isFocus = (v: Loose): boolean =>
	isTime(v['time']) &&
	or(v['selection'], (terms) => Array.isArray(terms) && terms.every(isTerm)) &&
	or(v['search'], isText) &&
	or(v['direction'], oneOf(DIRECTIONS));
const isCompare = (v: unknown): boolean =>
	isObject(v) && oneOf(WITH)(v['with']) && (v['with'] !== 'period' || isTime(v['period']));
const isQuery = (v: Loose): boolean =>
	oneOf(KINDS)(v['kind']) &&
	or(v['view'], oneOf(VIEWS)) &&
	or(v['measure'], oneOf(MEASURES)) &&
	or(v['order'], oneOf(ORDERS)) &&
	or(v['group_by'], isTexts) &&
	or(v['compare'], isCompare) &&
	[v['limit'], v['step'], v['minimum']].every((n) => or(n, isNumber));

/** What the page can draw, from anything that was stored or sent. The API checks each value once more when it is saved. */
export function contentOf(v: unknown): Content {
	if (!isObject(v) || !isObject(v['focus']) || !Array.isArray(v['panels']))
		throw new NotADashboard('It has no panels.');
	if (!isFocus(v['focus'])) throw new NotADashboard('Its selection cannot be read.');
	if (v['panels'].length > MOST_PANELS)
		throw new NotADashboard(`It has more than ${MOST_PANELS} panels.`);
	const panels = v['panels'].map(panelOf);
	if (new Set(panels.map((p) => p.id)).size < panels.length)
		throw new NotADashboard('Two of its panels have the same ID.');
	return { focus: v['focus'] as Content['focus'], panels };
}

/** The content of an earlier version, as GET /history gives it. */
export function inputOf(v: unknown): Input {
	if (!isObject(v) || typeof v['name'] !== 'string') throw new NotADashboard('It has no name.');
	return {
		name: v['name'],
		shared: v['shared'] === true,
		enabled: v['enabled'] !== false,
		content: contentOf(v['content'])
	};
}

export const toFile = (name: string, content: Content): string =>
	JSON.stringify({ kind: KIND, format: 1, name, content }, null, 2) + '\n';

export function fromFile(text: string): { name: string; content: Content } {
	if (text.length > MOST_BYTES) throw new NotADashboard('It is larger than 1 MB.');
	let v: unknown;
	try {
		v = JSON.parse(text);
	} catch {
		throw new NotADashboard('It is not JSON.');
	}
	if (!isObject(v) || v['kind'] !== KIND)
		throw new NotADashboard('It was not saved by "Save as a file" of a dashboard.');
	if (v['format'] !== 1) throw new NotADashboard('A newer flo wrote it.');
	return { name: typeof v['name'] === 'string' ? v['name'] : '', content: contentOf(v['content']) };
}

const BY_NUMBER =
	/^((near|far|src|dst)\.)?(site|region|label|organization|range|provider|group|app|tag|router|interface|circuit)$/;
/** Whether it names things by their number. In another flo the same number is another thing. */
export const hasNumbers = (c: Content): boolean =>
	[c.focus, ...c.panels.map((p) => p.query ?? (p.ask as Partial<Content['focus']> | undefined))]
		.flatMap((f) => f?.selection ?? [])
		.some((t) => BY_NUMBER.test(t.field));
