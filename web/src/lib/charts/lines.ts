/** Plain lines over time: the grid from 0 up, and lines that stay open where a value is not known. */
import { step } from '../format.ts';
import type { Values } from './series.ts';
import { stretches } from './stack.ts';

type Place = (v: number) => number;

/** The values of the grid, about `n` of them. */
export function gridOf(most: number, n: number): number[] {
	const by = step(most, n);
	return Array.from({ length: Math.floor(most / by) + 1 }, (_, i) => i * by);
}

/** The points from a to b, both included, as "x,y". */
export const pointsOf = (list: Values, a: number, b: number, x: Place, y: Place): string[] =>
	Array.from(
		{ length: b - a + 1 },
		(_, i) => `${x(a + i).toFixed(1)},${y(list[a + i] ?? 0).toFixed(1)}`
	);

/** Each stretch that is known, as a line and as the area below it. */
export const linesOf = (list: Values, x: Place, y: Place) =>
	stretches(list.length, (i) => list[i] != null).map(([a, b]) => {
		const line = pointsOf(list, a, b, x, y).join('L');
		const foot = y(0).toFixed(1);
		return {
			from: a,
			alone: a === b,
			line: `M${line}`,
			area: `M${x(a).toFixed(1)},${foot}L${line}L${x(b).toFixed(1)},${foot}Z`
		};
	});
