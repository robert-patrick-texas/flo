/** What a chart of Explore can be about. A person regroups any full-size chart by one of these. */
import type { Schema } from '../api/client.ts';
import { viewFor } from '../api/view.ts';
import type { Answer } from '../ask/ask.ts';
import { STARTED } from '../state/names.svelte.ts';

export interface FieldOf {
	/** The field of group_by (contract/query.md). */
	id: string;
	name: string;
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
	{ id: 'far.host', name: 'Other end: host' },
	{ id: 'far.provider', name: 'Other end: provider' },
	{ id: 'far.as', name: 'Other end: AS number' },
	{ id: 'group', name: 'Traffic group' },
	{ id: 'initiator', name: 'Who started it' },
	{ id: 'service', name: 'Service' },
	{ id: 'protocol', name: 'Protocol' },
	{ id: 'dscp', name: 'DSCP' },
	{ id: 'tag', name: 'Tag' },
	{ id: 'router', name: 'Router' },
	{ id: 'interface', name: 'Interface' },
	{ id: 'circuit', name: 'Circuit' },
	{ id: 'carrier', name: 'Carrier' },
	{ id: 'router_app', name: 'Named by router' }
];

/**
 * Only the records of a chosen router fill these. The router that counts the traffic into a site stands in a data center, so
 * a ranking of all circuits by counted traffic leaves most of it out. internal/cli/top.go has the same rule.
 */
const OF_ROUTERS = ['interface', 'circuit', 'carrier'];
/** What a chart by these fields cannot say, or must say, while the selection names no router. */
export function limitOf(
	fields: readonly string[],
	terms: readonly Schema['Term'][]
): 'refused' | 'noted' | null {
	if (viewFor('counted', terms) !== 'counted') return null;
	if (fields.some((f) => OF_ROUTERS.includes(f))) return 'refused';
	return fields.includes('router') ? 'noted' : null;
}

/** For a stack, whose height is the total. A flow can have several tags, so theirs would stand higher (contract/query.md). */
export const STACKED = FIELDS.filter((f) => f.id !== 'tag');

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

/** The usual names of the markings (RFC 2474, 2597 and 3246). */
const DSCP: Record<string, string> = {
	'0': '0, best effort',
	'8': '8, CS1',
	'10': '10, AF11',
	'16': '16, CS2',
	'18': '18, AF21',
	'24': '24, CS3',
	'26': '26, AF31',
	'32': '32, CS4',
	'34': '34, AF41',
	'40': '40, CS5',
	'46': '46, EF',
	'48': '48, CS6',
	'56': '56, CS7'
};
const WORDS: Record<string, Record<string, string>> = { initiator: STARTED, dscp: DSCP };

/** Some values come as the word or the number of the field. A page says them as people do. */
export function worded<A extends Answer>(answer: A): A {
	const words = answer.columns.map((c) => WORDS[c]);
	if (!words.some(Boolean)) return answer;
	const rows = answer.rows.map((r) => ({
		...r,
		key: r.key.map((k, i) => {
			const name = k.rest ? undefined : words[i]?.[k.id];
			return name ? { ...k, name } : k;
		})
	}));
	return { ...answer, rows };
}
