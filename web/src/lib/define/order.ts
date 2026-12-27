/** Moving one of a list up or down. */
export function moved(ids: readonly number[], id: number, by: 1 | -1): number[] {
	const at = ids.indexOf(id);
	const to = at + by;
	if (at < 0 || to < 0 || to >= ids.length) return [...ids];
	return ids.toSpliced(at, 1).toSpliced(to, 0, id);
}
/** The new order of what there is now: without what is gone, and with what is new at its end. */
export const kept = (order: readonly number[], now: readonly number[]): number[] => [
	...order.filter((id) => now.includes(id)),
	...now.filter((id) => !order.includes(id))
];
/** By the order of the IDs. One that is not in it, because it is new, comes last. */
export const inOrder = <T extends { id: number }>(
	all: readonly T[],
	ids: readonly number[]
): T[] => {
	const place = (t: T): number => (ids.includes(t.id) ? ids.indexOf(t.id) : ids.length);
	return [...all].sort((a, b) => place(a) - place(b));
};
