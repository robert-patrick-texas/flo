/** The places on the map of sites: circles, names that hide nothing, and the next site for an arrow key. */
import type { Schema } from '../api/client.ts';
import { project } from './albers.ts';

export interface MapSite {
	id: string;
	name: string;
	detail?: string;
	kind: 'field' | 'data-center' | 'gateway';
	/** It has a line to the Internet of its own. */
	internet?: boolean;
	longitude?: number | null | undefined;
	latitude?: number | null | undefined;
	/** null: not known. undefined: none seen (known.ts). */
	value: number | null | undefined;
}
/** The sites of the API as the map draws them. */
export const mapSites = (
	sites: readonly Pick<
		Schema['Site'],
		'id' | 'code' | 'name' | 'kind' | 'longitude' | 'latitude'
	>[],
	value: (id: number) => number | null | undefined
): MapSite[] =>
	sites.map((s) => ({
		id: String(s.id),
		name: s.code,
		detail: s.name,
		kind: s.kind,
		internet: s.kind === 'gateway',
		longitude: s.longitude,
		latitude: s.latitude,
		value: value(s.id)
	}));
export interface Spot extends MapSite {
	x: number;
	y: number;
	r: number;
}
type Box = readonly [number, number, number, number];
export interface Label {
	id: string;
	name: string;
	x: number;
	y: number;
	anchor: 'start' | 'end' | 'middle';
	strong: boolean;
}

/** A site without data has a hatched circle, and room for the hatch. */
const NO_DATA = 5;
/** The area of a circle is its traffic. `k` is the size of things on the map: 1 on a desk, more on a phone. */
export function spotsOf(sites: readonly MapSite[], k: number): { on: Spot[]; off: MapSite[] } {
	const top = Math.max(1e-9, ...sites.filter((s) => s.kind === 'field').map((s) => s.value ?? 0));
	const on: Spot[] = [];
	const off: MapSite[] = [];
	for (const s of sites) {
		const at = s.longitude != null && s.latitude != null ? project(s.longitude, s.latitude) : null;
		if (!at) {
			off.push(s);
			continue;
		}
		const field = s.value === null ? NO_DATA : 2.6 + 10.5 * Math.sqrt((s.value ?? 0) / top);
		const r = s.kind === 'field' ? field : 9;
		on.push({ ...s, ...at, r: r * (k > 1 ? 1.15 : k) });
	}
	// The largest first, so that a small one is drawn over it and can be clicked.
	on.sort((a, b) => b.r - a.r);
	return { on, off };
}

const hits = (a: Box, b: Box): boolean => a[0] < b[2] && a[2] > b[0] && a[1] < b[3] && a[3] > b[1];
const around = (s: Spot): Box => [s.x - s.r, s.y - s.r, s.x + s.r, s.y + s.r];

/** Names for data centers first, then for the largest sites, each on the side where it hides nothing. */
export function labelsOf(
	spots: readonly Spot[],
	most: number,
	k: number,
	picked: readonly string[],
	frame: Box,
	/** The site that the keyboard is on. Its name comes before all others. */
	here: string | null = null
): Label[] {
	const taken: Box[] = [];
	const out: Label[] = [];
	const centers = spots.filter((s) => s.kind !== 'field');
	const fields = spots.filter((s) => s.kind === 'field');
	const chosen = spots.filter((s) => picked.includes(s.id));
	const on = spots.filter((s) => s.id === here);
	const large = fields.filter((s) => s.r > (fields[0]?.r ?? 0) * 0.45);

	function put(s: Spot, must: boolean): boolean {
		const wide = (s.name.length * 7.6 + 4) * k;
		const half = 8 * k;
		const by = s.r + 4 * k;
		const sides: [number, number, Label['anchor']][] = [
			[s.x + by, s.y, 'start'],
			[s.x - by, s.y, 'end'],
			[s.x, s.y + by + half, 'middle'],
			[s.x, s.y - by - half, 'middle']
		];
		let best: { cost: number; box: Box; label: Label } | null = null;
		for (const [x, y, anchor] of sides) {
			const x0 = anchor === 'start' ? x : anchor === 'end' ? x - wide : x - wide / 2;
			const box: Box = [x0, y - half, x0 + wide, y + half];
			if (box[0] < frame[0] || box[2] > frame[2] || box[1] < frame[1] || box[3] > frame[3])
				continue;
			if (taken.some((t) => hits(t, box))) continue;
			const cost = spots.reduce((a, o) => (o !== s && hits(around(o), box) ? a + o.r : a), 0);
			const label = {
				id: s.id,
				name: s.name,
				x,
				y,
				anchor,
				strong: s.kind !== 'field' || s.id === here
			};
			if (!best || cost < best.cost - 0.5) best = { cost, box, label };
		}
		if (!best || (!must && best.cost > 0)) return false;
		taken.push(best.box);
		out.push(best.label);
		return true;
	}
	for (const s of new Set([...on, ...centers, ...chosen])) put(s, true);
	let count = 0;
	if (chosen.length === 0)
		for (const s of large) if (s.id !== here && count < most && put(s, false)) count++;
	return out;
}

const WAYS: Record<string, readonly [number, number]> = {
	ArrowRight: [1, 0],
	ArrowLeft: [-1, 0],
	ArrowDown: [0, 1],
	ArrowUp: [0, -1]
};
/** The nearest site in the direction of an arrow key. What lies to the side counts as farther. */
export function next(spots: readonly Spot[], from: Spot, key: string): Spot | null {
	const way = WAYS[key];
	if (!way) return null;
	let best: Spot | null = null;
	let least = Infinity;
	for (const s of spots) {
		const dx = s.x - from.x;
		const dy = s.y - from.y;
		const along = dx * way[0] + dy * way[1];
		const beside = Math.abs(dx * way[1]) + Math.abs(dy * way[0]);
		if (s.id === from.id || along <= 0 || beside > along * 2) continue;
		if (along + beside * 2 < least) [best, least] = [s, along + beside * 2];
	}
	return best;
}

export interface Curve {
	key: string;
	on: boolean;
	wide: number;
	d: string;
}
/** Lines that bend to one side, so that there and back do not lie on each other. The width is the traffic. */
export function curves(
	lines: readonly { from: string; to: string; value: number }[],
	spots: readonly Spot[],
	picked: readonly string[],
	k: number
): Curve[] {
	const at = new Map(spots.map((s) => [s.id, s]));
	const top = Math.max(1e-9, ...lines.map((l) => l.value));
	const bend = 0.12;
	return lines.flatMap((l) => {
		const a = at.get(l.from);
		const b = at.get(l.to);
		if (!a || !b) return [];
		const mx = (a.x + b.x) / 2 + (b.y - a.y) * bend;
		const my = (a.y + b.y) / 2 - (b.x - a.x) * bend;
		const f = (x: number, y: number): string => `${x.toFixed(1)},${y.toFixed(1)}`;
		return [
			{
				key: `${l.from}-${l.to}`,
				on: picked.includes(l.from) || picked.includes(l.to),
				wide: (0.5 + 3.4 * (l.value / top)) * Math.min(1, k),
				d: `M${f(a.x, a.y)}Q${f(mx, my)} ${f(b.x, b.y)}`
			}
		];
	});
}
