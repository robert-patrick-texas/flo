/** What a chart of Explore can be about. A person regroups any full-size chart by one of these. */
import type { Answer } from '../ask/ask.ts';
import { STARTED } from '../state/names.svelte.ts';

export interface FieldOf {
	/** The field of group_by (contract/query.md). */
	id: string;
	name: string;
	/** No summary has it, so it reaches back only as far as the flow records are kept. */
	records?: true;
}

export const FIELDS: readonly FieldOf[] = [
	{ id: 'app', name: 'Application' },
	{ id: 'near.site', name: 'Site' },
	{ id: 'near.region', name: 'Region' },
	{ id: 'near.organization', name: 'Organization' },
	{ id: 'near.label', name: 'Label' },
	{ id: 'near.range', name: 'Range' },
	{ id: 'near.host', name: 'Host' },
	{ id: 'far.site', name: 'Other end: site' },
	{ id: 'far.organization', name: 'Other end: organization' },
	{ id: 'far.range', name: 'Other end: range' },
	{ id: 'far.host', name: 'Other end: host', records: true },
	{ id: 'far.provider', name: 'Other end: provider' },
	{ id: 'far.as', name: 'Other end: AS number' },
	{ id: 'group', name: 'Traffic group' },
	{ id: 'initiator', name: 'Who started it' },
	{ id: 'service', name: 'Service', records: true },
	{ id: 'protocol', name: 'Protocol', records: true },
	{ id: 'dscp', name: 'DSCP', records: true },
	{ id: 'tag', name: 'Tag', records: true },
	{ id: 'router', name: 'Router', records: true },
	{ id: 'interface', name: 'Interface', records: true },
	{ id: 'circuit', name: 'Circuit', records: true },
	{ id: 'carrier', name: 'Carrier', records: true },
	{ id: 'router_app', name: 'Named by router', records: true }
];

/** Beside a choice that no summary has. */
export const RECORDS = 'From the flow records, as far back as they are kept';

/** These fields of the list, in this order. */
export const some = (...ids: string[]): FieldOf[] =>
	ids.flatMap((id) => FIELDS.find((f) => f.id === id) ?? []);

/** What the address asks for when this list has it, or the usual one. An old link can name what is gone. */
export const oneOf = <T extends { id: string }>(
	list: readonly T[],
	id: string | null,
	usual: string
): T => {
	const found = list.find((f) => f.id === id) ?? list.find((f) => f.id === usual) ?? list[0];
	if (!found) throw new Error('a choice of nothing');
	return found;
};

const isStarter = (id: string): id is keyof typeof STARTED => id in STARTED;
/** The API names who started a conversation by the word of the field. A page says it as its menu does. */
export function worded<A extends Answer>(answer: A): A {
	const at = answer.columns.indexOf('initiator');
	if (at < 0) return answer;
	const rows = answer.rows.map((r) => ({
		...r,
		key: r.key.map((k, i) => (i === at && isStarter(k.id) ? { ...k, name: STARTED[k.id] } : k))
	}));
	return { ...answer, rows };
}
