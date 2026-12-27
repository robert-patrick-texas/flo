/** Where the panels stand, as the grid of the page places them: each one behind the last, in the first row with room. */
import type { Panel } from './looks.ts';
import { COLUMNS } from './panels.ts';

export interface Place {
	column: number;
	row: number;
	panel: Panel;
}
export function placesOf(panels: readonly Panel[]): Place[] {
	/** The first free row of each column. */
	const free = new Array<number>(COLUMNS).fill(0);
	let [row, column] = [0, 0];
	return panels.map((panel) => {
		const { width, height } = panel;
		while (column + width > COLUMNS || free.slice(column, column + width).some((f) => f > row)) {
			column++;
			if (column + width > COLUMNS) {
				column = 0;
				row++;
			}
		}
		const place = { column, row, panel };
		free.fill(row + height, column, column + width);
		column += width;
		return place;
	});
}

export interface Box {
	x: number;
	y: number;
	w: number;
	h: number;
	panel: Panel;
}
const COLUMN = 20;
const ROW = 13;
const GAP = 4;
/** What is below this is not in the drawing. */
const MOST_ROWS = 9;

export function sketchOf(panels: readonly Panel[]): {
	width: number;
	height: number;
	boxes: Box[];
} {
	const boxes = placesOf(panels)
		.filter((p) => p.row < MOST_ROWS)
		.map(({ column, row, panel }) => ({
			x: column * COLUMN + GAP / 2,
			y: row * ROW + GAP / 2,
			w: panel.width * COLUMN - GAP,
			h: Math.min(panel.height, MOST_ROWS - row) * ROW - GAP,
			panel
		}));
	return { width: COLUMNS * COLUMN, height: MOST_ROWS * ROW, boxes };
}
