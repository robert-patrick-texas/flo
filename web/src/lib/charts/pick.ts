/** Choosing in a chart: the same rules for each of them. */

/** Something else is chosen, so this one steps back. */
export const isOff = (picked: readonly string[], id: string): boolean =>
	picked.length > 0 && !picked.includes(id);

/**
 * Whether a press begins a drag: only that of the main button does. The element then has the pointer until it is let go, also
 * past the edge.
 */
export function grabs(e: PointerEvent): boolean {
	if (e.button !== 0) return false;
	(e.currentTarget as Element).setPointerCapture(e.pointerId);
	return true;
}

/** The data-key under the pointer, in this chart alone: a drag can end over another one. */
export function keyUnder(e: PointerEvent): string | undefined {
	const chart = e.currentTarget as Element;
	return (
		document
			.elementsFromPoint(e.clientX, e.clientY)
			.find((el) => chart.contains(el) && el.hasAttribute('data-key'))
			?.getAttribute('data-key') ?? undefined
	);
}

/** With Shift, Ctrl or Cmd a click, or Enter, adds to what is chosen. */
export const adds = (e: MouseEvent | KeyboardEvent): boolean =>
	e.shiftKey || e.ctrlKey || e.metaKey;

const STEPS: Record<string, readonly [number, number]> = {
	ArrowLeft: [0, -1],
	ArrowRight: [0, 1],
	ArrowUp: [-1, 0],
	ArrowDown: [1, 0]
};
/** The next link or button of a table in the direction of an arrow key. Cells without one are passed over. */
export function nextCell(from: Element, key: string): HTMLElement | null {
	const [down, right] = STEPS[key] ?? [0, 0];
	let cell = from.closest<HTMLTableCellElement>('td, th');
	while (cell && (down || right)) {
		const line = cell.parentElement;
		const row =
			down > 0 ? line?.nextElementSibling : down < 0 ? line?.previousElementSibling : line;
		cell = (row as HTMLTableRowElement | null | undefined)?.cells[cell.cellIndex + right] ?? null;
		const goal = cell?.querySelector<HTMLElement>('a, button');
		if (goal) return goal;
	}
	return null;
}
