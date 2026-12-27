/** A change on a newer version: what this person changed, and all else as the other person left it. */
const isList = (x: unknown): x is readonly unknown[] => Array.isArray(x);
const isObject = (x: unknown): x is Record<string, unknown> =>
	typeof x === 'object' && x !== null && !isList(x);
const text = (x: unknown): string => JSON.stringify(x) ?? '';

/**
 * `began` is the version that the change began with. In a list, such as ranges or rules, what came is added and what went is
 * taken away. Anything else that this person changed is as this person wrote it.
 */
export function rebase<T>(began: T, mine: T, newest: T): T;
export function rebase(began: unknown, mine: unknown, newest: unknown): unknown {
	if (text(began) === text(mine)) return newest;
	const all = [began, mine, newest];
	if (all.some(isList)) {
		const [was, is, now] = all.map(
			(list) => new Map((isList(list) ? list : []).map((x) => [text(x), x]))
		) as [Map<string, unknown>, Map<string, unknown>, Map<string, unknown>];
		for (const key of was.keys()) if (!is.has(key)) now.delete(key);
		for (const [key, x] of is) if (!was.has(key)) now.set(key, x);
		return [...now.values()];
	}
	if (!isObject(began) || !isObject(mine) || !isObject(newest)) return mine;
	const keys = new Set([...Object.keys(newest), ...Object.keys(mine)]);
	return Object.fromEntries(
		[...keys]
			.map((k) => [k, rebase(began[k], mine[k], newest[k])] as const)
			.filter(([, v]) => v !== undefined)
	);
}
