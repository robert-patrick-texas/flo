/** Choosing in a chart: the same rules for each of them. */

/** Something else is chosen, so this one steps back. */
export const isOff = (picked: readonly string[], id: string): boolean =>
	picked.length > 0 && !picked.includes(id);

/** With Shift, Ctrl or Cmd a click, or Enter, adds to what is chosen. */
export const adds = (e: MouseEvent | KeyboardEvent): boolean =>
	e.shiftKey || e.ctrlKey || e.metaKey;
