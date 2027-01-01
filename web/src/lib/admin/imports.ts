/** What can be imported, and the words for the states of an import. */
import type { Schema } from '../api/client.ts';
import type { Tone } from './words.ts';

type Kind = Schema['ImportInput']['kind'];
/** With columns it is a CSV file, and GET /csv gives the same data back, so that people can change it and give it again. */
export const KINDS: readonly { value: Kind; name: string; columns: string }[] = [
	{
		value: 'sites',
		name: 'Sites',
		columns: 'code, name, region, kind, latitude, longitude, behind'
	},
	{
		value: 'routers',
		name: 'Routers',
		columns: 'name, address, site, location, position, interfaces_from'
	},
	{
		value: 'interfaces',
		name: 'Interfaces and roles',
		columns: 'router, name, index, description, speed, role, class, addresses, measured, only_sites'
	},
	{
		value: 'circuits',
		name: 'Circuits',
		columns: 'name, router, interface, rate_in, rate_out, carrier, backup, internet'
	},
	{
		value: 'ranges',
		name: 'Address ranges',
		columns: 'prefix, site, scope, class, organization, function, tags, overrule, expires, reason'
	},
	{ value: 'organizations', name: 'Organizations', columns: 'code, name, parent' },
	{ value: 'labels', name: 'Labels', columns: 'label, range' },
	{
		value: 'published-servers',
		name: 'Public addresses of servers',
		columns: 'application, protocol, public_address, public_port, server_address, server_port, site'
	},
	{
		value: 'servers',
		name: 'Servers',
		columns: 'server, address, protocol, ports, public, public_address, public_port'
	},
	{
		value: 'connections',
		name: 'VPN and partners',
		columns: 'name, kind, outside, other_end, ends_at, use, site, ranges, hides, ports'
	},
	{ value: 'hosts', name: 'Host names', columns: 'address, name' },
	{ value: 'hirdir', name: 'Exchange file of hirdir', columns: '' },
	{ value: 'palo-alto', name: 'Extract of a Palo Alto firewall', columns: '' }
];
export const kindName = (kind: string): string => KINDS.find((k) => k.value === kind)?.name ?? kind;

const STATE: Record<Schema['Import']['state'], { name: string; tone: Tone }> = {
	checking: { name: 'Checking', tone: 'neutral' },
	refused: { name: 'Has mistakes', tone: 'error' },
	planned: { name: 'Planned', tone: 'neutral' },
	applied: { name: 'Applied', tone: 'good' },
	'rolled-back': { name: 'Taken back', tone: 'neutral' },
	dropped: { name: 'Dropped', tone: 'neutral' }
};

type Made = Pick<Schema['Import'], 'kind' | 'state' | 'needs_approval'>;
/**
 * A plan of a file can be only a look at what it would do: then nobody has to answer. The plan of a source always waits, because
 * flo applies nothing more of that source until someone has looked at it.
 */
export const waits = (x: Made): boolean =>
	x.state === 'planned' && (!!x.needs_approval || x.kind === 'source');
export const stateOf = (x: Made): { name: string; tone: Tone } =>
	waits(x) ? { name: 'Waits for a yes', tone: 'attention' } : STATE[x.state];

/** The fields that a change touches: "site: S01, was S02". */
export function changed(
	before: Record<string, unknown> | undefined,
	after: Record<string, unknown> | undefined
): string[] {
	const text = (v: unknown): string =>
		v === null || v === undefined || v === ''
			? 'nothing'
			: typeof v === 'object'
				? JSON.stringify(v)
				: String(v as string);
	const names = [...new Set([...Object.keys(before ?? {}), ...Object.keys(after ?? {})])];
	return names.flatMap((name) => {
		const [a, b] = [text(before?.[name]), text(after?.[name])];
		if (a === b) return [];
		if (!before) return [`${name}: ${b}`];
		if (!after) return [`${name}: was ${a}`];
		return [`${name}: ${b}, was ${a}`];
	});
}
