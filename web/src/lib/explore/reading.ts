/** Reading a time chart at one place, with the pointer or with the arrows: the same for each chart of Explore. */

/** Where the points of a chart stand: from the left edge to the right one, and how many there are. */
export interface Places {
	x0: number;
	x1: number;
	n: number;
}
const inside = (i: number, n: number): number => Math.max(0, Math.min(n - 1, i));

/** The point under the pointer. */
export function under(e: PointerEvent, { x0, x1, n }: Places): number {
	const box = (e.currentTarget as Element).getBoundingClientRect();
	return inside(Math.round(((e.clientX - box.left - x0) / (x1 - x0)) * (n - 1)), n);
}

/** The point that a key leads to. null: Escape ends the reading. undefined: the key is not for the chart. */
export function reached(e: KeyboardEvent, at: number | null, n: number): number | null | undefined {
	const by = { ArrowLeft: -1, ArrowRight: 1, Home: -n, End: n }[e.key];
	if (by === undefined && (e.key !== 'Escape' || at === null)) return undefined;
	e.preventDefault();
	return by === undefined ? null : inside((at ?? n - 1) + by, n);
}
