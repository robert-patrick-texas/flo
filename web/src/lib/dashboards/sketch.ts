/** Where the panels stand, as the grid of the page places them: each one behind the last, in the first row with room. */
import type { Panel } from './looks.ts';
import { COLUMNS } from './panels.ts';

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
	/** The first free row of each column. */
	const free = new Array<number>(COLUMNS).fill(0);
	const boxes: Box[] = [];
	let [row, column] = [0, 0];
	for (const panel of panels) {
		const wide = Math.min(COLUMNS, panel.width);
		while (column + wide > COLUMNS || free.slice(column, column + wide).some((f) => f > row)) {
			if (column + wide >= COLUMNS) {
				column = 0;
				row++;
			} else column++;
		}
		if (row >= MOST_ROWS) break;
		boxes.push({
			x: column * COLUMN + GAP / 2,
			y: row * ROW + GAP / 2,
			w: wide * COLUMN - GAP,
			h: Math.min(panel.height, MOST_ROWS - row) * ROW - GAP,
			panel
		});
		free.fill(row + panel.height, column, column + wide);
		column += wide;
	}
	return { width: COLUMNS * COLUMN, height: MOST_ROWS * ROW, boxes };
}
