/** An enterprise server in words, and as the rows of its form. */
import { ApiProblem, type Schema } from '../api/client.ts';
import { isPlace } from '../charts/known.ts';
import { net } from '../define/ranges.ts';
import { readPorts } from '../define/rules.ts';
import { words } from '../format.ts';
import { when } from '../time.ts';
import type { Tile } from './Tiles.svelte';
import { hasPorts, protocolName } from './words.ts';

export type Server = Schema['EnterpriseServer'];
export type Entry = Schema['ServerEntry'];
type Input = Schema['ServerEntryInput'];
type Ports = NonNullable<Input['ports']>;
/** No server has more addresses (contract/openapi/addresses.yaml). One rule of a firewall can bring hundreds. */
export const MOST_ENTRIES = 5000;

const portsText = (ports: Ports = [], between = ', '): string =>
	ports.map((p) => (p.from === p.to ? String(p.from) : `${p.from}-${p.to}`)).join(between);
/** "TCP 443, 8000-8100", "TCP, all ports" or "all ports". */
export function serviceOf({ protocol, ports }: Pick<Input, 'protocol' | 'ports'>): string {
	if (protocol === 0) return 'all ports';
	const name = protocolName(protocol);
	if (!hasPorts(protocol)) return name;
	return ports?.length ? `${name} ${portsText(ports)}` : `${name}, all ports`;
}
/** "198.51.100.20 443", and only the address where it has all ports. */
export const insideOf = (e: Pick<Input, 'range' | 'ports'>): string =>
	`${e.range} ${portsText(e.ports)}`.trim();
/** "203.0.113.80 443": where the Internet finds an entry behind NAT. */
export const outsideOf = (e: Pick<Input, 'protocol' | 'public_address' | 'public_port'>): string =>
	`${e.public_address ?? ''} ${hasPorts(e.protocol) ? e.public_port || 'all ports' : ''}`.trim();

/** A range is no host, so it has no page. */
export const isRange = (address: string): boolean => /[/-]/.test(address);

/** The figure of Collector health and of Data quality. */
export const countedUpTo = (time: string | null): Tile => ({
	name: 'Servers counted',
	value: time ? when(Date.parse(time)) : 'Not yet',
	note: time ? 'Traffic by server is complete up to then' : undefined
});
/** The same for VPN and partners. Nobody misses it where there is no connection. */
export const tunnelsUpTo = (time: string | null): Tile[] =>
	time
		? [
				{
					name: 'Tunnels counted',
					value: when(Date.parse(time)),
					note: 'VPN and partners are complete up to then'
				}
			]
		: [];

/** What flo knows of an address, in one line. A site that is no place says nothing. */
export const knownOf = (
	e: Partial<Pick<Entry, 'site' | 'organization' | 'label' | 'function' | 'tags' | 'host_name'>>
): string =>
	[
		e.site && isPlace(e.site.id) ? e.site.name : '',
		e.organization?.name,
		e.label?.name,
		e.function,
		...tagsOf(e.tags),
		e.host_name
	]
		.filter(Boolean)
		.join(', ');
const tagsOf = (tags: Entry['tags'] = {}): string[] =>
	Object.entries(tags).map(([k, v]) => (v === '' ? k : `${k}=${v}`));
/** The tags of all its addresses, each one once. */
export const tagsIn = (entries: readonly Entry[]): string[] => [
	...new Set(entries.flatMap((e) => tagsOf(e.tags)))
];

type Counted = Pick<Server, 'counted_since' | 'counting'>;
/** Why it has no amount. Before the first flow comes, nothing is counted and flo does not count. */
export const missing = (s: Counted): string =>
	s.counting ? 'Being counted' : s.counted_since === null ? 'Not counted yet' : 'Not known';
/** Its traffic of the past day. What is not counted yet is not 0. */
export const dayOf = (s: Counted & Pick<Server, 'bytes_day'>): string =>
	s.counted_since === null || s.bytes_day === null ? missing(s) : words(s.bytes_day, 'bytes');

/** A row of the form. */
export interface Line {
	key: number;
	range: string;
	protocol: string;
	ports: string;
	public: Input['public'];
	address: string;
	port: string;
}
let last = 0;
/** A new row, with the ports of another one. Else it begins with all ports: a server that answers on more than one is then whole. */
export const blank = (range = '', like?: Line): Line => ({
	protocol: like?.protocol ?? '0',
	ports: like?.ports ?? '',
	public: like?.public === 'same' ? 'same' : 'no',
	address: '',
	port: '',
	key: ++last,
	range
});
export const lineOf = (e: Input): Line => ({
	key: ++last,
	range: e.range,
	protocol: String(e.protocol),
	ports: portsText(e.ports, ' '),
	public: e.public,
	address: e.public_address ?? '',
	port: e.public_port ? String(e.public_port) : ''
});

/** One that can stand in a row: an address, or a range in one of its forms. */
const fitsRow = (text: string): boolean => net(text.split('-')[0] ?? '') !== null;

/**
 * The rows of a list that somebody pastes: an address on each line, or commas or spaces between them. A line that is more or less than addresses is
 * one row, where Check says so: nothing of the list is lost. No row: the text is no list, and goes into the field as it is.
 */
export function pasted(text: string): string[] {
	const rows = text
		.trim()
		.replace(/[ \t]*-[ \t]*/g, '-')
		.split(/[\r\n,;]+/)
		.flatMap((part) => {
			const words = part.split(/\s+/).filter(Boolean);
			return words.every(fitsRow) ? words : [words.join(' ')];
		});
	const list = /[\r\n]/.test(text.trim())
		? rows.some((r) => r.split(' ').some(fitsRow))
		: rows.every(fitsRow);
	return list && rows.length > 1 ? rows : [];
}

/** The rows as the API takes them. Ports that nobody can read are a mistake of their row, as those that the API finds. */
export function entriesOf(lines: readonly Line[]): Input[] {
	const fields: { field: string; message: string }[] = [];
	const out = lines.map((l, i): Input => {
		const read = (text: string) => readPorts(hasPorts(Number(l.protocol)) ? text : '', 1);
		const [ports, port] = [read(l.ports), read(l.port)];
		if (ports.mistake) fields.push({ field: `entries.${i}.ports`, message: ports.mistake });
		const outside = Number(port.values[0] ?? 0);
		if (l.public === 'other' && (port.mistake || port.values.length > 1 || Number.isNaN(outside)))
			fields.push({
				field: `entries.${i}.public_port`,
				message: 'Give one port, or none for all.'
			});
		return {
			range: l.range.trim(),
			protocol: Number(l.protocol),
			ports: ports.values.map((p) => {
				const [from = 0, to = from] = p.split('-').map(Number);
				return { from, to };
			}),
			public: l.public,
			...(l.public === 'other' ? { public_address: l.address.trim(), public_port: outside } : {})
		};
	});
	if (fields.length > 0)
		throw new ApiProblem({
			code: 'invalid',
			status: 422,
			title: 'A port is wrong.',
			next: '',
			fields
		});
	return out;
}

type Counts = Pick<Schema['EnterpriseServerInput'], 'entries' | 'from' | 'to'>;
/** Whether another traffic belongs to it now, so that flo counts the stored days again. A name or "Public" changes no amount. */
export function countsAgain(was: Counts | undefined, now: Counts): boolean {
	const key = ({ entries, from, to }: Counts): string =>
		JSON.stringify([
			entries.map((e) => [e.range, e.protocol, portsText(e.ports)].join(' ')).sort(),
			from ? Date.parse(from) : 0,
			to ? Date.parse(to) : 0
		]);
	return !was || key(was) !== key(now);
}
