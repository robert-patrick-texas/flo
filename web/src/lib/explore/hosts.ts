/**
 * Hosts by how many others they sent to. While nothing chooses the near end, a flow stands at the end with the higher rank
 * (contract/query.md). A server of a data center is then the far end for every field site, and its row leaves those out. So each
 * kind of site is asked by itself, as the alert does (ends in internal/alerts/hosts.go).
 */
import type { Schema } from '../api/client.ts';
import type { Answer, Question } from '../ask/ask.ts';
import { both } from '../format.ts';
import type { Term } from '../state/terms.ts';
import { distinct } from './distinct.ts';

/** Site 2 is an enterprise address whose site is not known. Hosts outside are left out: this is about those of the enterprise. */
const ENDS: readonly Term[] = [
	{ field: 'near.site_kind', op: 'is', values: ['field'] },
	{ field: 'near.site_kind', op: 'is', values: ['data-center', 'gateway'] },
	{ field: 'near.site', op: 'is', values: ['2'] }
];
/** Terms of these choose the near end, and so does each one that names near or far. */
const PLACES = ['site', 'region', 'site_kind', 'host', 'address', 'label', 'organization', 'range'];
const chooses = (t: Term): boolean =>
	(t.op ?? 'is') === 'is' && (PLACES.includes(t.field) || /^(near|far)\./.test(t.field));

/**
 * How a ranking by a number of hosts can be right: as one question, as one for each kind of site, or not at all. Between two sites
 * of one kind a flow is out of its sender, so what came in is never whole. And only a host or a site has one kind.
 */
export function wayOf(
	q: Pick<Question, 'measure' | 'view' | 'group_by' | 'direction' | 'selection'>
) {
	if (q.measure !== 'hosts' || q.view !== 'counted' || q.selection?.some(chooses)) return 'one';
	const single = ['near.host', 'near.site'].includes(q.group_by?.[0] ?? '');
	return single && q.direction === 'out' ? 'each' : 'none';
}

/** The question as it is, or one for each kind of site. */
export const byEnd = (q: Question): Question[] =>
	wayOf(q) === 'each'
		? ENDS.map((end) => ({ ...q, selection: [...(q.selection ?? []), end] }))
		: [q];

/** The rows of all, the most first. It is as complete as the least complete one. */
export function joined(answers: readonly Answer[], limit: number): Answer {
	const [first] = answers;
	if (!first) throw new Error('no answer');
	if (answers.length === 1) return first;
	const all = answers.flatMap((a) => a.rows).sort((a, b) => both(b) - both(a));
	/** A host whose site changed in the period can be in two answers. Their hosts can be the same ones, so they do not add up. */
	const rows = distinct(all, (r) => r.key[0]?.id ?? '');
	const covers = answers.map((a) => a.info.coverage);
	const least = covers.find((c) => c.status !== 'complete') ?? first.info.coverage;
	const silent = new Map(covers.flatMap((c) => c.silent).map((s) => [s.router.id, s]));
	const coverage: Schema['Coverage'] = {
		...least,
		silent: [...silent.values()],
		notes: [...new Set(covers.flatMap((c) => c.notes))]
	};
	const count = answers.reduce((n, a) => n + a.rest.count, rows.length - limit);
	return {
		...first,
		rows: rows.slice(0, limit),
		// Different hosts are never added up.
		rest: { count: Math.max(0, count), row: { ...first.rest.row, in: null, out: null } },
		info: { ...first.info, coverage }
	};
}
