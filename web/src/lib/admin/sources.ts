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
	},
	{
		value: 'palo-alto',
		name: 'Palo Alto firewall',
		help: 'NAT rules, from the file of "flo firewall extract".'
	}
] as const;
/** As the ranking writes a source: csv, infoblox. */
export const sourceName = (kind: string): string =>
	kind === 'csv'
		? 'CSV files and edits in flo'
		: (SOURCES.find((s) => s.value === kind)?.name ??
			{
				netbox: 'NetBox',
				nautobot: 'Nautobot',
				snmp: 'SNMP, asked by flo',
				arin: 'ARIN',
				ripe: 'RIPE'
			}[kind] ??
			kind);
