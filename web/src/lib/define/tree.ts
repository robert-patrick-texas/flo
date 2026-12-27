/** Organizations in the order of their tree: each parent, then its members. */
interface Node {
	id: number;
	code: string;
	parent_id?: number | null;
}

/** One whose parent is not in the list stands at the top, and so does a circle: nothing goes missing. */
export function tree<T extends Node>(all: readonly T[]): { of: T; depth: number }[] {
	const ids = new Set(all.map((o) => o.id));
	const sorted = [...all].sort((a, b) => (a.code < b.code ? -1 : a.code > b.code ? 1 : 0));
	const under = new Map<number, T[]>();
	for (const o of sorted) {
		const parent = o.parent_id && ids.has(o.parent_id) ? o.parent_id : 0;
		under.set(parent, [...(under.get(parent) ?? []), o]);
	}
	const out: { of: T; depth: number }[] = [];
	const seen = new Set<number>();
	const walk = (list: readonly T[], depth: number): void => {
		for (const o of list) {
			if (seen.has(o.id)) continue;
			seen.add(o.id);
			out.push({ of: o, depth });
			walk(under.get(o.id) ?? [], depth + 1);
		}
	};
	walk(under.get(0) ?? [], 0);
	walk(sorted, 0);
	return out;
}

/** What cannot be the parent of one: itself, and everything below it. */
export function below(all: readonly Node[], id: number): Set<number> {
	const out = new Set([id]);
	for (let size = 0; size !== out.size;) {
		size = out.size;
		for (const o of all) if (o.parent_id && out.has(o.parent_id)) out.add(o.id);
	}
	return out;
}

interface Holder {
	id: number;
	includes: { groups?: number[] };
	excludes: { groups?: number[] };
}
/** The groups that hold a group, through any number of others. None of them can go into it. */
export function holders(all: readonly Holder[], id: number): Set<number> {
	const out = new Set([id]);
	for (let size = 0; size !== out.size;) {
		size = out.size;
		for (const g of all)
			if ([...(g.includes.groups ?? []), ...(g.excludes.groups ?? [])].some((x) => out.has(x)))
				out.add(g.id);
	}
	return out;
}
