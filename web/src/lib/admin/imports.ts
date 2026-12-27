/** What can be imported, and the words for the states of an import. */
import type { Schema } from '../api/client.ts';
import type { Tone } from './words.ts';

type Kind = Schema['ImportInput']['kind'];
/** `csv`: the same data comes back from GET /csv, so that people can change it and give it again. */
export const KINDS: readonly { value: Kind; name: string; columns: string; csv: boolean }[] = [
	{
		value: 'sites',
		name: 'Sites',
		columns: 'code, name, region, kind, latitude, longitude',
		csv: true
	},
	{
		value: 'routers',
		name: 'Routers',
		columns: 'name, address, site, location, position, interfaces_from',
		csv: true
	},
	{
		value: 'interfaces',
		name: 'Interfaces and roles',
		columns: 'router, name, index, description, speed, role, class, addresses',
		csv: true
	},
	{
		value: 'circuits',
		name: 'Circuits',
		columns: 'name, router, interface, rate_in, rate_out, carrier, backup, internet',
		csv: true
	},
	{
		value: 'ranges',
		name: 'Address ranges',
		columns: 'prefix, site, scope, class, organization, function, tags, overrule, expires, reason',
		csv: true
	},
	{ value: 'organizations', name: 'Organizations', columns: 'code, name, parent', csv: true },
	{ value: 'labels', name: 'Labels', columns: 'label, range', csv: true },
	{
		value: 'published-servers',
		name: 'Published servers',
		columns:
			'application, protocol, public_address, public_port, server_address, server_port, site',
		csv: true
	},
	{ value: 'hirdir', name: 'Exchange file of hirdir', columns: '', csv: false },
	{ value: 'palo-alto', name: 'Extract of a Palo Alto firewall', columns: '', csv: false }
];
export const kindName = (kind: string): string => KINDS.find((k) => k.value === kind)?.name ?? kind;

export const STATE: Record<Schema['Import']['state'], { name: string; tone: Tone }> = {
	checking: { name: 'Checking', tone: 'neutral' },
	refused: { name: 'Has mistakes', tone: 'error' },
	planned: { name: 'Waits for a yes', tone: 'attention' },
	applied: { name: 'Applied', tone: 'good' },
	'rolled-back': { name: 'Taken back', tone: 'neutral' },
	dropped: { name: 'Dropped', tone: 'neutral' }
};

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
