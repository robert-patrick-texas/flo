/** The list Host pairs, seen from the hosts that were chosen. */
import type { Schema } from '#lib/api/client.ts';
import { words } from '#lib/format.ts';

type Pair = Schema['HostPair'];
export type Order = NonNullable<Schema['HostPairsQuery']['order']>;

/** A row from the side of one of its two hosts. */
export interface Side {
	here: Schema['PairHost'];
	other: Schema['PairHost'];
	sent: number;
	received: number;
	began: string;
}

/** Where both hosts are chosen, or none, the client is here. */
export function sideOf(p: Pair, chosen: readonly string[]): Side {
	const turned = chosen.includes(p.server.id) && !chosen.includes(p.client.id);
	return turned
		? {
				here: p.server,
				other: p.client,
				sent: p.received,
				received: p.sent,
				began: p.known ? 'The other host' : 'Not known'
			}
		: {
				here: p.client,
				other: p.server,
				sent: p.sent,
				received: p.received,
				began: p.known ? 'This host' : 'Not known'
			};
}

/** Nothing in one direction can be a router that does not send, so it is not called zero. */
export const amount = (bytes: number): string =>
	bytes === 0 ? 'none seen' : words(bytes, 'bytes');

const LISTED: Record<string, string> = { threat: 'Threat range', watched: 'Watched range' };
/** The line below the name of a host: its address where it has a name, and its place. Only an operator gets a listed range. */
export function placeOf(h: Schema['PairHost']): string {
	const listed = LISTED[h.class];
	const place = listed
		? `${listed} ${h.range.name}`
		: h.site.id === '1'
			? h.range.name
			: h.site.name;
	return [h.name === '' || h.name === h.id ? '' : h.id, place].filter(Boolean).join(', ');
}

/** One row for each pair, application and way to begin. */
export const keyOf = (p: Pair): string =>
	[p.client.id, p.server.id, p.application.id, p.known].join(' ');
