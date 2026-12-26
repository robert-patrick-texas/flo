/** The layout of a Sankey: every column fills the whole height, so that both edges line up. */
import { slotOf, short, type Grid, idOf } from './series.ts';

export interface Item {
	/** The column and the ID of the value: "1:106". */
	id: string;
	/** The value of the field. "rest" for what was cut. */
	key: string;
	name: string;
	short: string;
	slot?: number;
}
export interface Stream {
	from: string;
	to: string;
	value: number;
	slot: number;
}
export interface Flows {
	cols: Item[][];
	links: Stream[];
}
export interface Node extends Item {
	col: number;
	value: number;
	x: number;
	y: number;
	h: number;
}
export interface Link extends Stream {
	d: string;
}

/**
 * Two tables that share their middle: near end by application, and application by other end. One of them is enough for
 * two columns. A part that is not known is left out of the picture, and the coverage of the answer says so.
 */
export function flowsOf(tables: readonly Grid[], appAt: number): Flows {
	const cols: Item[][] = [];
	const links: Stream[] = [];
	const item = (col: number, k: Grid['rows'][number]): Item => ({
		id: `${col}:${idOf(k)}`,
		key: idOf(k),
		name: k.name,
		short: short(k.name),
		...(col === appAt ? { slot: slotOf(k) } : {})
	});
	tables.forEach((t, at) => {
		for (const [col, keys] of [
			[at, t.rows],
			[at + 1, t.cols]
		] as const) {
			const have = (cols[col] ??= []);
			for (const k of keys) if (!have.some((i) => i.key === idOf(k))) have.push(item(col, k));
		}
		t.value.forEach((row, r) =>
			row.forEach((v, c) => {
				const [a, b] = [t.rows[r], t.cols[c]];
				if (!v || !a || !b) return;
				const app = at === appAt ? a : b;
				links.push({
					from: `${at}:${idOf(a)}`,
					to: `${at + 1}:${idOf(b)}`,
					value: v,
					slot: slotOf(app)
				});
			})
		);
	});
	const used = new Set(links.flatMap((l) => [l.from, l.to]));
	return { cols: cols.map((c) => c.filter((i) => used.has(i.id))), links };
}

export interface Place {
	/** The left edge of each column. */
	x: readonly number[];
	bar: number;
	top: number;
	height: number;
	/** The least distance of two names. */
	least: number;
}

export function layout(flows: Flows, p: Place): { nodes: Node[]; links: Link[] } {
	const into = new Map<string, number>();
	const outOf = new Map<string, number>();
	for (const l of flows.links) {
		outOf.set(l.from, (outOf.get(l.from) ?? 0) + l.value);
		into.set(l.to, (into.get(l.to) ?? 0) + l.value);
	}
	const value = (id: string): number => Math.max(into.get(id) ?? 0, outOf.get(id) ?? 0);
	const sum = (c: readonly Item[]): number => c.reduce((a, n) => a + value(n.id), 0);
	const total = Math.max(1e-9, ...flows.cols.map(sum));
	const most = Math.max(1, ...flows.cols.map((c) => c.length));
	const scale = Math.max(0, p.height - (most - 1) * p.least) / total;
	const nodes = flows.cols.flatMap((c, col) => {
		const gap = c.length > 1 ? (p.height - sum(c) * scale) / (c.length - 1) : 0;
		let y = p.top;
		return c.map((n): Node => {
			const v = value(n.id);
			const node = { ...n, col, value: v, x: p.x[col] ?? 0, y, h: v * scale };
			y += v * scale + gap;
			return node;
		});
	});
	const at = new Map(nodes.map((n, i) => [n.id, { n, i, out: n.y, in: n.y }]));
	const place = (id: string): number => at.get(id)?.i ?? 0;
	const links = [...flows.links]
		.sort((a, b) => place(a.from) - place(b.from) || place(a.to) - place(b.to))
		.flatMap((l): Link[] => {
			const a = at.get(l.from);
			const b = at.get(l.to);
			if (!a || !b) return [];
			const w = l.value * scale;
			const [y0, y1] = [a.out, b.in];
			const [x0, x1] = [a.n.x + p.bar, b.n.x];
			const m = (x0 + x1) / 2;
			a.out += w;
			b.in += w;
			const f = (v: number): string => v.toFixed(1);
			return [
				{
					...l,
					d: `M${f(x0)},${f(y0)}C${f(m)},${f(y0)} ${f(m)},${f(y1)} ${f(x1)},${f(y1)}V${f(y1 + w)}C${f(m)},${f(y1 + w)} ${f(m)},${f(y0 + w)} ${f(x0)},${f(y0 + w)}Z`
				}
			];
		});
	return { nodes, links };
}
