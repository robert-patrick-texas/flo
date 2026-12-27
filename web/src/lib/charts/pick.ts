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
