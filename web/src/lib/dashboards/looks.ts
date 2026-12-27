/**
 * The ways to draw a panel, and what each of them needs from its question. The editor offers only those that fit, and the
 * page draws no other: a panel from a file can ask for one that flo cannot draw yet.
 */
import type { Schema } from '../api/client.ts';
import { chipText } from '../state/names.svelte.ts';

export type Panel = Schema['Panel'];
type Query = Schema['Query'];
type Measure = Schema['Measure'];

export type LookId =
	| 'area'
	| 'bars'
	| 'changed'
	| 'table'
	| 'now'
	| 'whole'
	| 'count'
	| 'waffle'
	| 'heatmap'
	| 'sankey'
	| 'map'
	| 'circuits'
	| 'text';

export interface Look {
	id: LookId;
	name: string;
	visual: Panel['visual'];
	/** Missing: it asks no question about flows. */
	kind?: Query['kind'];
	/** How many fields it is grouped by. */
	least: number;
	most: number;
	/** What it begins with. */
	fields: readonly string[];
	/** Width and height of a new one. */
	size: readonly [number, number];
	/** Different hosts have no sum, so only these can count them. */
	hosts?: true;
	/** It is about this field and no other. */
	only?: string;
}

// prettier-ignore
export const LOOKS: readonly Look[] = [
	{ id: 'area', name: 'Over time', visual: 'area', kind: 'series', least: 0, most: 1, fields: ['app'], size: [12, 6] },
	{ id: 'bars', name: 'Ranking', visual: 'bars', kind: 'ranking', least: 1, most: 2, fields: ['near.site'], size: [6, 5], hosts: true },
	{ id: 'changed', name: 'What changed', visual: 'table', kind: 'ranking', least: 1, most: 2, fields: ['app'], size: [4, 6] },
	{ id: 'table', name: 'Table', visual: 'table', kind: 'ranking', least: 1, most: 3, fields: ['near.site', 'app'], size: [6, 5], hosts: true },
	{ id: 'now', name: 'Number: now', visual: 'number', kind: 'series', least: 0, most: 0, fields: [], size: [3, 2] },
	{ id: 'whole', name: 'Number: the whole period', visual: 'number', kind: 'total', least: 0, most: 0, fields: [], size: [3, 2] },
	{ id: 'count', name: 'Number: how many', visual: 'number', kind: 'ranking', least: 1, most: 1, fields: ['near.host'], size: [3, 2], only: 'near.host' },
	{ id: 'waffle', name: 'Shares', visual: 'waffle', kind: 'ranking', least: 1, most: 1, fields: ['far.site_kind'], size: [5, 4] },
	{ id: 'heatmap', name: 'Heatmap', visual: 'heatmap', kind: 'cross', least: 2, most: 2, fields: ['near.site', 'app'], size: [7, 6] },
	{ id: 'sankey', name: 'Who talks to what', visual: 'sankey', kind: 'cross', least: 2, most: 3, fields: ['near.site', 'app', 'far.site'], size: [12, 6] },
	{ id: 'map', name: 'Map of the sites', visual: 'map', kind: 'ranking', least: 1, most: 1, fields: ['near.site'], size: [7, 7], only: 'near.site' },
	{ id: 'circuits', name: 'Circuits and their rate', visual: 'bars', least: 0, most: 0, fields: [], size: [6, 5] },
	{ id: 'text', name: 'Text', visual: 'text', least: 0, most: 0, fields: [], size: [4, 2] }
];

export const look = (id: LookId): Look => LOOKS.find((l) => l.id === id) as Look;

const BY_CHANGE = new Set<Query['order']>(['change', 'grew', 'change_percent']);

/** How a panel is drawn. undefined: flo cannot draw it. */
export function lookOf(p: Panel): Look | undefined {
	if (p.visual === 'text') return look('text');
	if (p.source === 'listCircuitUse') return look('circuits');
	const q = p.query;
	if ((p.source ?? 'query') !== 'query' || !q) return undefined;
	const n = q.group_by?.length ?? 0;
	// A line is an area chart with one band, and a matrix is a heatmap with figures.
	const visual = { line: 'area', matrix: 'heatmap' }[p.visual as string] ?? p.visual;
	return LOOKS.filter(
		(l) => l.visual === visual && l.kind === q.kind && n >= l.least && n <= l.most
	)
		.filter((l) => (q.group_by ?? []).every((f) => takes(l, f)))
		.find((l) => l.id !== 'changed' || (BY_CHANGE.has(q.order) && q.compare !== undefined));
}

/** What a chart can be grouped by, in the words of the editor. */
export const FIELDS: readonly (readonly [string, string])[] = [
	['app', 'Application'],
	['near.site', 'Site'],
	['far.site', 'Site at the other end'],
	['near.region', 'Region'],
	['near.host', 'Host'],
	['far.host', 'Host at the other end'],
	['near.organization', 'Organization'],
	['far.organization', 'Organization at the other end'],
	['near.label', 'Label'],
	['far.label', 'Label at the other end'],
	['group', 'Traffic group'],
	['far.provider', 'Provider'],
	['far.as', 'Network on the Internet'],
	['far.site_kind', 'Kind of place at the other end'],
	['initiator', 'Who started it'],
	['service', 'Service'],
	['protocol', 'Protocol'],
	['dscp', 'DSCP'],
	['router', 'Router'],
	['hour', 'Hour'],
	['weekday', 'Weekday']
];
export const fieldName = (field: string): string =>
	FIELDS.find(([f]) => f === field)?.[1] ?? chipText({ field, values: [] }).kind;

export const MEASURES: readonly (readonly [Measure, string])[] = [
	['bits_per_second', 'Rate'],
	['bytes', 'Amount'],
	['packets_per_second', 'Packets a second'],
	['packets', 'Packets'],
	['flows', 'Flows'],
	['hosts', 'Different hosts']
];
/** An hour of the day comes several times in a period, so a point in time has no rate for it. */
const isClock = (field: string): boolean => field === 'hour' || field === 'weekday';

/** A flow can have several tags, so they add up to more than there is: they are no shares and no bands. */
const takes = (l: Look, field: string): boolean =>
	l.only
		? field === l.only || `near.${field}` === l.only
		: (l.kind !== 'series' || !isClock(field)) &&
			(field !== 'tag' || (l.kind !== 'series' && l.id !== 'waffle'));
export const fieldsFor = (l: Look): readonly (readonly [string, string])[] =>
	FIELDS.filter(([f]) => takes(l, f));
export const measuresFor = (l: Look): readonly (readonly [Measure, string])[] =>
	l.id === 'count' ? [] : MEASURES.filter(([m]) => l.hosts || m !== 'hosts');

/** The looks that can draw this question as it is, for "Add to dashboard". */
export function looksFor(q: Query): Look[] {
	const n = q.group_by?.length ?? 0;
	return (
		LOOKS.filter(
			(l) =>
				l.kind === q.kind &&
				n >= l.least &&
				n <= l.most &&
				(q.group_by ?? []).every((f) => takes(l, f))
		)
			// Over time, in and out of different hosts stand apart. Shares and streams would add them up.
			.filter((l) => q.measure !== 'hosts' || l.hosts || l.kind === 'series' || l.id === 'count')
			.filter((l) => l.id !== 'changed' || q.compare !== undefined)
			.filter((l) => l.id !== 'count' || q.measure === 'hosts')
			// A ranking with a period before it is about what changed.
			.sort((a, b) => Number(b.id === 'changed') - Number(a.id === 'changed'))
	);
}

/** The question of a chart for a panel with this look, and nothing else of it changes. */
export const kept = (l: Look, q: Query): Query =>
	l.id === 'changed' && !BY_CHANGE.has(q.order) ? { ...q, order: 'change' } : q;

/** The question of a panel for another look. The fields stay as far as they fit, and so does its own selection. */
export function questionFor(l: Look, was: Query | undefined): Query | undefined {
	if (!l.kind) return undefined;
	const same = l.id === 'count' ? [] : (was?.group_by ?? []).filter((f) => takes(l, f));
	const fields = [...same, ...l.fields.filter((f) => !same.includes(f))].slice(
		0,
		Math.min(l.most, Math.max(l.least, same.length, was ? 0 : l.fields.length))
	);
	const measure = measuresFor(l).some(([m]) => m === was?.measure)
		? was?.measure
		: 'bits_per_second';
	const clocks = fields.some(isClock);
	return {
		view: was?.view ?? 'counted',
		kind: l.kind,
		time: was?.time ?? { last: '24h' },
		...(was?.selection ? { selection: was.selection } : {}),
		...(was?.search ? { search: was.search } : {}),
		...(was?.direction ? { direction: was.direction } : {}),
		measure: l.id === 'count' ? 'hosts' : (measure ?? 'bits_per_second'),
		...(fields.length > 0 ? { group_by: fields } : {}),
		...(l.kind === 'series' && l.most > 0 ? { limit: 8 } : {}),
		...(l.id === 'count' ? { limit: 1 } : {}),
		...(l.kind === 'cross'
			? { limit: clocks ? 24 : (was?.kind === 'cross' && was.limit) || 8 }
			: {}),
		...(l.id === 'bars' && !clocks && measure !== 'hosts' ? { trend: true } : {}),
		...(l.id === 'changed'
			? { order: 'change', compare: was?.compare ?? { with: 'day-before' } }
			: {}),
		...(l.id === 'changed' && was?.minimum ? { minimum: was.minimum } : {}),
		...(l.id === 'whole' && was?.compare ? { compare: was.compare } : {})
	};
}

/** The same panel in another look. */
export function withLook(p: Panel, l: Look): Panel {
	const query = questionFor(l, p.query);
	return {
		id: p.id,
		title: p.title,
		visual: l.visual,
		width: p.width,
		height: p.height,
		...(p.wall ? { wall: p.wall } : {}),
		...(p.own_focus && query ? { own_focus: true } : {}),
		...(query ? { query } : {}),
		...(l.id === 'circuits'
			? { source: 'listCircuitUse' as const, ask: { time: { last: '24h' } } }
			: {}),
		...(l.id === 'text' ? { text: p.text ?? '' } : {})
	};
}
