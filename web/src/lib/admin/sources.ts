import { lines, pairs, type Choice } from './words.ts';

/** The kinds of sources that flo reads by itself (docs/design/addresses.md). */
export const SOURCES = [
	{ value: 'infoblox', name: 'Infoblox', help: 'Ranges with their sites and owners.' },
	{ value: 'hirdir', name: 'hirdir', help: 'Regions, sites, locations, routers and circuits.' },
	{ value: 'vakr', name: 'vakr', help: 'Interfaces, their addresses and their counters.' },
	{
		value: 'provider',
		name: 'List of a cloud provider',
		help: 'The address ranges that a provider publishes.'
	},
	{
		value: 'as-data',
		name: 'AS numbers',
		help: 'Which network an outside address belongs to. A CSV file.'
	}
] as const;
/** As the ranking writes a source: csv, infoblox. */
export const sourceName = (kind: string): string =>
	kind === 'csv'
		? 'CSV files and edits in flo'
		: (SOURCES.find((s) => s.value === kind)?.name ??
			{
				'palo-alto': 'Palo Alto firewall',
				netbox: 'NetBox',
				nautobot: 'Nautobot',
				snmp: 'SNMP, asked by flo',
				arin: 'ARIN',
				ripe: 'RIPE'
			}[kind] ??
			kind);

/** The system that a server or the name of a host comes from, as `source` says it. An unknown one keeps its own word. */
const SYSTEMS: Record<string, string> = {
	flo: 'flo',
	csv: 'CSV',
	'palo-alto': 'Palo Alto',
	hirdir: 'hirdir',
	infoblox: 'Infoblox',
	dns: 'Name server'
};
export const systemName = (source: string): string => SYSTEMS[source] ?? source;

/** The lists of the providers that flo can read. */
export const LISTS: readonly Choice[] = [
	{ value: '', name: 'Choose a list' },
	{ value: 'microsoft-365', name: 'Microsoft 365' },
	{ value: 'azure', name: 'Microsoft Azure, from its file' },
	{ value: 'aws', name: 'AWS' },
	{ value: 'google', name: 'Google' },
	{ value: 'cloudflare', name: 'Cloudflare' },
	{ value: 'plain', name: 'A plain list, one range on each line' }
];

type Options = Record<string, unknown>;
/** The options of a source as the fields of its form. */
export interface OptionFields {
	/** The network view of Infoblox. */
	view: string;
	/** Which attribute of Infoblox holds what: one "site=Site code" on each line. */
	fields: string;
	/** The list of a provider. */
	list: string;
}
const text = (v: unknown): string => (typeof v === 'string' ? v : '');

export const fieldsOf = (options: Options | undefined): OptionFields => ({
	view: text(options?.view),
	fields: lines((options?.fields ?? undefined) as Options | undefined),
	list: text(options?.list)
});

/**
 * The options to send. The form knows the ones of its kind. What nobody touched, and what the form does not know, goes back
 * as it came: a number stays a number.
 */
export function optionsOf(kind: string, now: OptionFields, stored: Options = {}): Options {
	const was = fieldsOf(stored);
	const out: Options = { ...stored };
	const set = (name: keyof OptionFields, value: unknown): void => {
		if (now[name] === was[name]) return;
		// JSON leaves out what is undefined.
		out[name] = now[name].trim() === '' ? undefined : value;
	};
	if (kind === 'infoblox') {
		set('view', now.view.trim());
		set('fields', pairs(now.fields).map);
	}
	if (kind === 'provider') set('list', now.list);
	return out;
}
