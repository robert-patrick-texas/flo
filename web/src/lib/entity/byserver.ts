/** Where a chart can have a row for each enterprise server. flo counts by server beside a few other fields only. */
import type { Schema } from '../api/client.ts';
import { viewFor } from '../api/view.ts';
import { FIELDS, type FieldOf } from '../explore/fields.ts';
import { plain } from '../state/terms.ts';

/** After these fields stands the one of the server at the same end. */
const AFTER: Readonly<Record<string, FieldOf>> = {
	'near.host': { id: 'near.server', name: 'Server' },
	'far.host': { id: 'far.server', name: 'Other end: server' }
};
/** With the servers. flo counts by server beside a few other fields only, so give this list to `offered` first. */
export const WITH_SERVERS: readonly FieldOf[] = FIELDS.flatMap((f) =>
	[f, AFTER[f.id] ?? []].flat()
);
/** For a stack, whose height is the total. A flow can have several tags, so theirs would stand higher (contract/query.md). */
export const STACKED = WITH_SERVERS.filter((f) => f.id !== 'tag');
const BESIDE = ['site', 'app', 'initiator', 'hour', 'weekday'];
const CHOSEN = [...BESIDE, 'server', 'region', 'site_kind'];
type Asks = Pick<Partial<Schema['Query']>, 'group_by' | 'selection' | 'measure'>;
/** Whether the API refuses this question by server. internal/model/check.go has the same rule. */
export function serverRefused({ group_by = [], selection = [], measure }: Asks): boolean {
	const others = group_by.map(plain).filter((f) => f !== 'server');
	if (others.length === group_by.length) return false;
	return (
		group_by.length - others.length > 1 ||
		others.some((f) => !BESIDE.includes(f)) ||
		measure === 'hosts' ||
		viewFor('counted', selection) !== 'counted' ||
		selection.some((t) => !CHOSEN.includes(plain(t.field)))
	);
}
/** The fields of a list that this question can have one more of. */
export const offered = <T extends { id: string }>(list: readonly T[], asks: Asks): T[] =>
	list.filter((f) => !serverRefused({ ...asks, group_by: [f.id, ...(asks.group_by ?? [])] }));
