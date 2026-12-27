/**
 * The pages of a wall screen, from the panels of a dashboard. The panels keep their order and get new sizes: each page is full,
 * and each panel stays as near to its own shape as that allows (docs/design/components.md, "Wall display").
 *
 * All sizes are in units. A unit is a pixel of the desk, and it grows with the screen, so that everything is as large in the
 * room as the screen is.
 */
import { GAP, heightOf } from '../dashboards/panels.ts';
import { lookOf, type LookId, type Panel } from '../dashboards/looks.ts';

export interface Size {
	w: number;
	h: number;
}
export interface Box extends Size {
	panel: Panel;
	x: number;
	y: number;
}
export interface Page {
	key: string;
	name: string;
	boxes: Box[];
}

/** A screen of 1920 by 1080 shows this many units, each 1.6 pixels: the smallest word is 18 pixels high there. */
const DESK: Size = { w: 1200, h: 675 };
/** How many pixels a unit has. A small window keeps the size of a desk, and has more pages. */
export function unitOf({ w, h }: Size): number {
	const [long, short] = [Math.max(w, h), Math.min(w, h)];
	return Math.max(1, Math.min(long / DESK.w, short / DESK.h));
}
export const upright = ({ w, h }: Size): boolean => h > w;

/** The longest line below a number is "Not counted: those only at the other end". */
const NUMBER: Size = { w: 270, h: 146 };
/** What a panel needs to be read. */
const LEAST: Record<LookId | 'other', Size> = {
	area: { w: 420, h: 300 },
	bars: { w: 330, h: 230 },
	changed: { w: 330, h: 230 },
	table: { w: 400, h: 220 },
	now: NUMBER,
	whole: NUMBER,
	count: NUMBER,
	waffle: { w: 300, h: 190 },
	heatmap: { w: 440, h: 280 },
	sankey: { w: 560, h: 320 },
	map: { w: 420, h: 280 },
	circuits: { w: 330, h: 230 },
	text: { w: 220, h: 100 },
	other: { w: 220, h: 100 }
};
const least = (p: Panel): Size => LEAST[lookOf(p)?.id ?? 'other'];
/** The shape that its maker gave it, on a page 1640 wide. */
const shapeOf = (p: Panel): number => ((p.width / 12) * (1640 + GAP) - GAP) / heightOf(p.height);

/** A diagram with more things than this on one side is a page of its own. */
const CROWDED = 10;
/** The limit of a question that says none (contract/openapi/query.yaml). */
const USUAL = 10;
/** Where a panel goes. On an upright screen all of them share pages: a wide map alone would leave most of it empty. */
export function placeOf(p: Panel, tall: boolean): 'hide' | 'strip' | 'own-page' | 'shared' {
	const wish = p.wall ?? 'auto';
	if (wish === 'hide' || wish === 'strip') return wish;
	if (tall) return p.visual === 'number' && wish === 'auto' ? 'strip' : 'shared';
	if (wish === 'own-page') return wish;
	if (p.visual === 'number') return 'strip';
	if (p.visual === 'map') return 'own-page';
	if (p.visual === 'sankey' || p.visual === 'graph')
		return (p.query?.limit ?? USUAL) > CROWDED ? 'own-page' : 'shared';
	return 'shared';
}

/** A strip that takes more of the height than this is none: the numbers then stand among the other panels. */
const LOW = 0.35;
/** Numbers stand in one row, or in several when it is too short for them. */
function stripOf(panels: readonly Panel[], w: number): { boxes: Box[]; h: number } {
	const most = Math.max(1, Math.min(panels.length, Math.floor((w + GAP) / (NUMBER.w + GAP))));
	const rows = Math.ceil(panels.length / most);
	const each = Math.ceil(panels.length / rows);
	const boxes = panels.map((panel, i): Box => {
		const row = Math.floor(i / each);
		// The last row can have fewer, and is full too.
		const n = row === rows - 1 ? panels.length - row * each : each;
		const width = (w - GAP * (n - 1)) / n;
		return {
			panel,
			x: (i - row * each) * (width + GAP),
			y: row * (NUMBER.h + GAP),
			w: width,
			h: NUMBER.h
		};
	});
	return { boxes, h: panels.length === 0 ? 0 : rows * (NUMBER.h + GAP) };
}

const sum = (list: readonly number[]): number => list.reduce((a, b) => a + b, 0);
/** Every way to cut a list into parts that follow each other. */
function* cuts<T>(list: readonly T[]): Generator<T[][]> {
	for (let bits = 0; bits < 2 ** (list.length - 1); bits++) {
		const parts: T[][] = [[]];
		for (const [i, x] of list.entries()) {
			if (i > 0 && bits & (1 << (i - 1))) parts.push([]);
			parts.at(-1)?.push(x);
		}
		yield parts;
	}
}

interface Laid {
	boxes: Box[];
	/** 0: each panel has its own shape. */
	bent: number;
}
const fits = (boxes: readonly Box[]): boolean =>
	boxes.every((b) => b.w >= least(b.panel).w && b.h >= least(b.panel).h);

/** Rows that fill the width. All of them are then made higher or lower by the same factor, to fill the height. */
function inRows(rows: readonly (readonly Panel[])[], { w, h }: Size): Laid {
	const natural = rows.map((r) => (w - GAP * (r.length - 1)) / sum(r.map(shapeOf)));
	const factor = (h - GAP * (rows.length - 1)) / sum(natural);
	const boxes: Box[] = [];
	let y = 0;
	for (const [i, row] of rows.entries()) {
		let x = 0;
		for (const panel of row) {
			const box = {
				panel,
				x,
				y,
				w: shapeOf(panel) * (natural[i] ?? 0),
				h: (natural[i] ?? 0) * factor
			};
			boxes.push(box);
			x += box.w + GAP;
		}
		y += (natural[i] ?? 0) * factor + GAP;
	}
	return { boxes, bent: Math.log(factor) ** 2 };
}
/** The same with columns: the first one from top to bottom, then the next. */
function inColumns(columns: readonly (readonly Panel[])[], { w, h }: Size): Laid {
	const natural = columns.map(
		(c) => (h - GAP * (c.length - 1)) / sum(c.map((p) => 1 / shapeOf(p)))
	);
	const factor = (w - GAP * (columns.length - 1)) / sum(natural);
	const boxes: Box[] = [];
	let x = 0;
	for (const [i, column] of columns.entries()) {
		let y = 0;
		for (const panel of column) {
			const box = {
				panel,
				x,
				y,
				w: (natural[i] ?? 0) * factor,
				h: (natural[i] ?? 0) / shapeOf(panel)
			};
			boxes.push(box);
			y += box.h + GAP;
		}
		x += (natural[i] ?? 0) * factor + GAP;
	}
	return { boxes, bent: Math.log(factor) ** 2 };
}

/** The best way to put these on one page. null: they don't fit. One alone always does. */
function onOne(panels: readonly Panel[], room: Size): Laid | null {
	let best: Laid | null = null;
	for (const parts of cuts(panels))
		for (const laid of [inRows(parts, room), inColumns(parts, room)])
			if ((panels.length === 1 || fits(laid.boxes)) && (!best || laid.bent < best.bent))
				best = laid;
	return best;
}

/** More on one page is too much to take in from across a room. */
const MOST = 6;
/** What one more page costs, against panels that are bent: a page more is 20 seconds more until something comes back. */
const TURN = 1.2;
/** Cuts a run of panels into pages, so that few pages and good shapes are in balance. */
function shared(panels: readonly Panel[], room: Size): Laid[] {
	const best: { cost: number; pages: Laid[] }[] = [{ cost: 0, pages: [] }];
	for (let end = 1; end <= panels.length; end++) {
		for (let start = Math.max(0, end - MOST); start < end; start++) {
			const before = best[start];
			const laid = onOne(panels.slice(start, end), room);
			if (!before || !laid) continue;
			const cost = before.cost + TURN + laid.bent * (end - start);
			if (cost < (best[end]?.cost ?? Infinity))
				best[end] = { cost, pages: [...before.pages, laid] };
		}
	}
	return best[panels.length]?.pages ?? [];
}

const nameOf = (panels: readonly Panel[]): string =>
	panels.find((p) => p.title !== '')?.title ?? 'Page';

/** All pages in the order of their first panels. `room` is the part of the screen that the panels fill. */
export function pagesOf(panels: readonly Panel[], room: Size): Page[] {
	const tall = upright(room);
	const at = (place: string) => panels.filter((p) => placeOf(p, tall) === place);
	let seen = panels.filter((p) => placeOf(p, tall) !== 'hide');
	let numbers = at('strip');
	if (at('shared').length === 0) {
		// No page has a strip: then the numbers are a page, and it comes first.
		seen = [...numbers, ...at('own-page')];
		numbers = [];
	} else if (stripOf(numbers, room.w).h > room.h * LOW) numbers = [];
	const strip = stripOf(numbers, room.w);
	const below = { w: room.w, h: room.h - strip.h };
	const pages: Page[] = [];
	const add = (boxes: Box[], own: readonly Panel[]): void =>
		void pages.push({ key: own.map((p) => p.id).join(' '), name: nameOf(own), boxes });
	let run: Panel[] = [];
	const flush = (): void => {
		for (const { boxes } of shared(run, below))
			add(
				[...strip.boxes, ...boxes.map((b) => ({ ...b, y: b.y + strip.h }))],
				boxes.map((b) => b.panel)
			);
		run = [];
	};
	for (const p of seen) {
		if (numbers.includes(p)) continue;
		if (placeOf(p, tall) !== 'own-page') {
			run.push(p);
			continue;
		}
		flush();
		add(alone(p, room), [p]);
	}
	flush();
	return pages;
}

/** One panel that fills the window. */
export const alone = (panel: Panel, room: Size): Box[] => [{ panel, x: 0, y: 0, ...room }];

/** The height of one name in a diagram, and of its title with its head. */
const NAME = 34;
const AROUND = 90;
const MOST_NAMES = 20;
/** A large diagram names more things than a small one. */
export function widened({ panel, h }: Box): Panel {
	const q = panel.query;
	if (panel.visual !== 'sankey' || !q) return panel;
	const limit = Math.min(MOST_NAMES, Math.floor((h - AROUND) / NAME));
	return limit > (q.limit ?? USUAL) ? { ...panel, query: { ...q, limit } } : panel;
}

/** Squares and numbers have a size of their own, and do not fill a large place by themselves. They are drawn larger there. */
const DRAWN: Partial<Record<LookId, Size>> = {
	waffle: { w: 330, h: 290 }, // four names of two lines each
	now: NUMBER,
	whole: NUMBER,
	count: NUMBER
};
const TITLE = 36;
export function magnified({ panel, w, h }: Box): number {
	const drawn = DRAWN[lookOf(panel)?.id ?? 'text'];
	return drawn ? Math.max(1, Math.min(3, w / drawn.w, (h - TITLE) / (drawn.h - TITLE))) : 1;
}
