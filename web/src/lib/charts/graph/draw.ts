/** From the graph of the API to what ECharts draws. */
import type { Schema } from '../../api/client.ts';
import { words } from '../../format.ts';
import { slotOf } from '../series.ts';
import type { Spot } from './place.ts';

type Graph = Schema['Graph'];
type Node = Schema['GraphNode'];
type Link = Schema['GraphLink'];

/** The colors of the theme, by the names of charts.css and the themes. */
export type Color = (name: string) => string;

/** A shape for each role, because color never stands alone. */
export const SHAPES: Record<Node['role'], { symbol: string; sign: string; word: string }> = {
	client: { symbol: 'circle', sign: '●', word: 'client' },
	server: { symbol: 'rect', sign: '■', word: 'server' },
	both: { symbol: 'diamond', sign: '◆', word: 'both' },
	unknown: { symbol: 'emptyCircle', sign: '○', word: 'not known' },
	rest: { symbol: 'roundRect', sign: '…', word: 'more of them' }
};

/** The name of a host by its ID. */
export const nameIn =
	(g: Graph) =>
	(id: string): string =>
		g.nodes.find((n) => n.id === id)?.name ?? id;

/** The first word of a host name says the machine. */
export const shorter = (name: string): string =>
	/[a-z]/i.test(name) && !name.includes(':') ? (name.split('.')[0] ?? name) : name;

/** Whether the host is one that a click can open. */
export const canOpen = (n: Node): boolean => !n.open && n.role !== 'rest';

export function wordsOf(n: Node): string {
	const where = n.site ? `, ${n.site.name}` : '';
	if (n.role === 'rest') return `${n.name} share ${words(n.bytes, 'bytes')}`;
	return `${n.name}${where}: ${words(n.bytes, 'bytes')}${n.open ? ' in all' : ''}, ${SHAPES[n.role].word}`;
}

export function linkWords(l: Link, nameOf: (id: string) => string): string {
	const started =
		l.initiator === 'unknown'
			? 'who started it is not known'
			: `${nameOf(l.initiator === 'from' ? l.from : l.to)} started it`;
	return [
		`${nameOf(l.from)} and ${nameOf(l.to)}: ${words(l.sent, 'bytes')} sent, ${words(l.received, 'bytes')} received`,
		...(l.category ? [`mostly ${l.category.name}`, started] : [])
	].join(', ');
}

/** The applications of the links, the largest first, with the color of each. Those without a color of their own are one. */
export function appsOf(graph: Graph): { slot: number; name: string }[] {
	const found = new Map<number, { slot: number; name: string; bytes: number }>();
	for (const l of graph.links) {
		if (!l.category) continue;
		const slot = slotOf({ id: l.category.id, slot: l.slot ?? 0 });
		const was = found.get(slot);
		const name = was && was.name !== l.category.name ? 'Other' : l.category.name;
		found.set(slot, { slot, name, bytes: (was?.bytes ?? 0) + l.bytes });
	}
	return [...found.values()].sort((a, b) => b.bytes - a.bytes);
}

/** The area of a mark, and not its width, goes with the amount. */
const scale = (v: number, top: number, least: number, most: number): number =>
	least + (most - least) * Math.sqrt(top > 0 ? v / top : 0);

export function optionOf(
	graph: Graph,
	spots: ReadonlyMap<string, Spot>,
	color: Color,
	still: boolean,
	/** The rings are then twice as high as wide, so that no name lies on the next one. */
	narrow = false
) {
	const top = Math.max(0, ...graph.links.map((l) => l.bytes));
	const middle = [...spots.values()].reduce((a, s) => a + s.x, 0) / Math.max(1, spots.size);
	const data = graph.nodes.map((n) => {
		const { x, y } = spots.get(n.id) ?? { x: 0, y: 0 };
		const { symbol } = SHAPES[n.role];
		return {
			id: n.id,
			name: n.id,
			x,
			y: narrow ? 2 * y : y,
			symbol,
			symbolSize: n.open ? 26 : scale(n.bytes, top, 9, 24),
			itemStyle: {
				color: color(n.open ? '--ink' : '--flow-in'),
				borderColor: color(n.open ? '--ink' : symbol === 'emptyCircle' ? '--flow-in' : '--surface'),
				borderWidth: symbol === 'emptyCircle' ? 2 : 1
			},
			label: {
				formatter: shorter(n.name),
				position: n.open ? 'bottom' : x < middle ? 'left' : 'right',
				fontWeight: n.open ? 700 : 400
			}
		};
	});
	const links = graph.links.map((l) => ({
		source: l.from,
		target: l.to,
		symbol:
			l.initiator === 'from'
				? ['none', 'arrow']
				: l.initiator === 'to'
					? ['arrow', 'none']
					: 'none',
		symbolSize: 8,
		lineStyle: {
			width: scale(l.bytes, top, 1, 12),
			color: color(`--app-${slotOf({ id: l.category?.id ?? '', slot: l.slot ?? 0 })}`),
			opacity: 0.5,
			...(l.category ? {} : { type: 'dashed' })
		}
	}));
	return {
		animationDurationUpdate: still ? 0 : 420,
		animationDuration: still ? 0 : 420,
		series: [
			{
				type: 'graph',
				layout: 'none',
				preserveAspect: 'contain',
				roam: true,
				scaleLimit: { min: 0.5, max: 8 },
				left: narrow ? 92 : 110,
				right: narrow ? 92 : 110,
				top: 36,
				bottom: 44,
				data,
				links,
				label: {
					show: true,
					color: color('--ink'),
					fontFamily: color('--font-body'),
					fontSize: 12,
					textBorderColor: color('--surface'),
					textBorderWidth: 3
				},
				labelLayout: { hideOverlap: true },
				emphasis: { focus: 'adjacency', lineStyle: { opacity: 0.9 } },
				blur: {
					itemStyle: { opacity: 0.25 },
					lineStyle: { opacity: 0.08 },
					label: { opacity: 0.25 }
				}
			}
		]
	};
}
