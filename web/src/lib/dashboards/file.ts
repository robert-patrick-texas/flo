/** A dashboard as a file, and a file or an earlier version as a dashboard. What does not fit is refused here, with the reason. */
import type { Schema } from '../api/client.ts';
import { MOST_HEIGHT, MOST_PANELS, COLUMNS, type Content } from './panels.ts';
import type { Panel } from './looks.ts';

export type Input = Schema['DashboardInput'];
/** The API takes no larger body. */
export const MOST_BYTES = 1_000_000;
const KIND = 'flo-dashboard';
const VISUALS: readonly Panel['visual'][] = [
	'line',
	'area',
	'bars',
	'table',
	'number',
	'heatmap',
	'waffle',
	'sankey',
	'matrix',
	'graph',
	'scatter',
	'map',
	'slider',
	'text'
];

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
	if (!VISUALS.includes(visual as Panel['visual'])) wrong('is of a kind that flo does not know');
	const inside = (n: unknown, most: number): boolean =>
		Number.isInteger(n) && (n as number) >= 1 && (n as number) <= most;
	if (!inside(width, COLUMNS) || !inside(height, MOST_HEIGHT))
		wrong('has a size that does not fit');
	for (const part of ['query', 'ask'] as const) {
		const body = v[part];
		if (body === undefined) continue;
		if (!isObject(body) || !isFocus(body)) wrong('has a question that flo cannot read');
	}
	const q = v['query'] as Loose | undefined;
	if (q && (typeof q['kind'] !== 'string' || !isTexts(q['group_by'])))
		wrong('has a question that flo cannot read');
	return v as unknown as Panel;
}
const isTexts = (v: unknown): boolean =>
	v === undefined || (Array.isArray(v) && v.every((x) => typeof x === 'string'));
const isTerm = (v: unknown): boolean =>
	isObject(v) &&
	typeof v['field'] === 'string' &&
	Array.isArray(v['values']) &&
	isTexts(v['values']);
function isFocus(v: Loose): boolean {
	const terms = v['selection'];
	return (
		isObject(v['time']) && (terms === undefined || (Array.isArray(terms) && terms.every(isTerm)))
	);
}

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
