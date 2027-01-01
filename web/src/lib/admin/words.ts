/** The words of the pages Data quality and Admin for what the API gives as a fixed word, a time or an amount. */
import type { Schema } from '../api/client.ts';
import { count, percent, plural, words } from '../format.ts';
import { nameOf } from '../state/names.svelte.ts';
import { fromInput, length } from '../time.ts';

export type Tone = 'good' | 'attention' | 'error' | 'neutral';
export interface Choice {
	value: string;
	name: string;
}

/** "40 s ago". A clock that is a little ahead gives "0 s ago". */
export const ago = (time: string | null | undefined, now: number, never = 'Never'): string =>
	time ? `${length((now - Date.parse(time)) / 1000)} ago` : never;

/** What an <input type="datetime-local"> holds, as the API takes it. undefined: it is empty. */
export function moment(text: string): string | undefined {
	const time = fromInput(text);
	return time === null ? undefined : new Date(time).toISOString();
}

/**
 * A share of the counted traffic. When nothing was counted the API gives 0 for each of them, and null for the coverage: then
 * nobody knows the share.
 */
export const shareIn = (q: Pick<Schema['Quality'], 'coverage'>, share: number | null): string =>
	q.coverage === null || share === null ? 'Not known' : percent(share);

/** The days until flo begins to remove data before its time. 0: the limit is reached, and that is no fault. Perhaps flo can remove nothing: a warning says so. */
export function spaceFor(days: number | null): { name: string; value: string; note: string } {
	const name = 'Space for';
	if (days === null)
		return {
			name,
			value: 'Not known',
			note: 'Known after a day of growth'
		};
	if (days <= 0) return { name, value: 'No more days', note: 'The limit of the disk is reached' };
	const whole = Math.floor(days);
	return {
		name,
		value: whole < 1 ? 'Less than a day' : plural(whole, 'day'),
		note: 'Then flo removes the oldest data early'
	};
}

/** "GRE", or "protocol 253" where nobody knows a name. */
export function protocolName(protocol: number): string {
	const name = nameOf('protocol', String(protocol));
	return name === String(protocol) ? `protocol ${name}` : name;
}
/** The IP protocols that the form of a server offers. Each ICMP exists in one IP version only. */
export const SERVER_PROTOCOLS: readonly Choice[] = [1, 6, 17, 50, 58, 132].map((n) => ({
	value: String(n),
	name: protocolName(n) + (n === 1 ? ' (IPv4)' : n === 58 ? ' (IPv6)' : '')
}));
/** How many of the newest published versions "Go back" can use: versionsWhole in internal/settings/publish.go. */
export const VERSIONS_WHOLE = 50;
/** The API takes no port of a server with any other protocol. */
export const hasPorts = (protocol: number): boolean => [6, 17, 132].includes(protocol);

export const FORMATS: Record<Schema['Sender']['format'], string> = {
	'netflow-v9': 'NetFlow 9',
	ipfix: 'IPFIX',
	'netflow-v5': 'NetFlow 5, not read by flo',
	other: 'Not a flow format that flo knows'
};

export const FAULTS: Record<Schema['RouterFault']['fault'], { name: string; tone: Tone }> = {
	silent: { name: 'Silent', tone: 'error' },
	losing: { name: 'Losing records', tone: 'error' },
	sampled: { name: 'Sampled', tone: 'error' },
	'egress-metering': { name: 'Measured when leaving too', tone: 'error' },
	'arrival-not-metered': { name: 'Not measured where it counts', tone: 'error' },
	'arrival-metered-too': { name: 'Measured on arrival too', tone: 'attention' },
	'leaving-not-metered': { name: 'Not measured when leaving', tone: 'error' },
	copies: { name: 'Packets came twice', tone: 'attention' },
	'missing-field': { name: 'Needed field missing', tone: 'attention' },
	clock: { name: 'Wrong clock', tone: 'attention' },
	'bad-times': { name: 'Wrong flow times', tone: 'attention' },
	'no-addresses': { name: 'Interface without address', tone: 'attention' }
};

export const UNKNOWN: Record<Schema['UnknownTraffic']['kind'], string> = {
	'no-range': 'In no known range',
	'wrong-site': 'At another site than its range says',
	'nat-gap': 'Inside address at the Internet edge',
	spoofed: 'Address that cannot be real',
	'from-firewall': 'From a firewall, not counted',
	'around-firewall': 'Around its firewall, not counted'
};

export const IMPORTS: Record<Schema['ImportHealth']['state'], { name: string; tone: Tone }> = {
	good: { name: 'Good', tone: 'good' },
	late: { name: 'Late', tone: 'attention' },
	failed: { name: 'Failed', tone: 'error' },
	waiting: { name: 'Waits for a yes', tone: 'attention' }
};

export const STATES: Record<Schema['RouterHealth']['state'], { name: string; tone: Tone }> = {
	silent: { name: 'Silent', tone: 'error' },
	never: { name: 'Never sent', tone: 'attention' },
	unknown: { name: 'Not known', tone: 'attention' },
	reporting: { name: 'Sending', tone: 'good' }
};

/** Whether anybody measured what a router sends. One that never sent has no rate, and flo may not know. */
export const measured = ({ state }: Schema['RouterHealth']): boolean =>
	state === 'reporting' || state === 'silent';

type Role = Schema['InterfaceRole'];
/** The far side, and what flo does with the traffic that arrives (docs/design/data-model.md). */
export const ROLES: Record<Role, { name: string; does: string }> = {
	'not-set': { name: 'Not set', does: 'Kept, in no total' },
	hosts: { name: 'Users and servers', does: 'Counted' },
	cloud: { name: 'Cloud network', does: 'Counted' },
	firewall: {
		name: 'Internet firewall, from inside',
		does: 'Counted from outside, and from sites behind it'
	},
	wan: { name: 'WAN', does: 'Kept, in no total' },
	router: { name: 'Another router', does: 'Kept, in no total' },
	tunnel: { name: 'Far end of a tunnel', does: 'Kept, in no total' },
	outside: { name: 'Internet, outside the firewall', does: 'In outside totals only' },
	unused: { name: 'Nothing', does: 'Kept, in no total' }
};
export const roleChoices: readonly Choice[] = Object.entries(ROLES).map(([value, r]) => ({
	value,
	name: value === 'not-set' ? r.name : `${r.name}. ${r.does}`
}));

export const POSITIONS: readonly Choice[] = [
	{ value: '', name: 'Not said' },
	{ value: 'site-core', name: 'Site core' },
	{ value: 'site-edge', name: 'Site edge' },
	{ value: 'hub', name: 'Hub' },
	{ value: 'cloud-edge', name: 'Cloud edge' },
	{ value: 'inside', name: 'Inside the Internet firewall' },
	{ value: 'internet-edge', name: 'Internet edge' }
];

/** Who names the interfaces of a router (D-49). */
export const NAMERS: readonly Choice[] = [
	{ value: 'vakr', name: 'vakr' },
	{ value: 'snmp', name: 'SNMP, asked by flo' },
	{ value: 'router', name: 'The router itself, with its flows' },
	{ value: 'csv', name: 'A CSV file' }
];

export const SITE_KINDS: readonly Choice[] = [
	{ value: 'field', name: 'Field site' },
	{ value: 'data-center', name: 'Data center or cloud' },
	{ value: 'gateway', name: 'Data center with Internet access' }
];

export const KEEPERS: readonly Choice[] = [
	{ value: 'on', name: 'In use' },
	{ value: 'disabled', name: 'Disabled' },
	{ value: 'all', name: 'All' }
];

/** A large B is a byte, eight times as much: that is no rate of a circuit, and it is refused. */
const RATE = /^\s*(\d+(?:\.\d+)?)\s*([kmgtKMGT]?)(?:bps|[bB]it\/s|b\/s)?\s*$/;
const PER: Record<string, number> = { '': 1, k: 1e3, m: 1e6, g: 1e9, t: 1e12 };

/** "100M" and "1.5 Gbps" in bits a second, or null when it is no rate. */
export function rateOf(text: string): number | null {
	const [, n, unit] = RATE.exec(text) ?? [];
	return n === undefined ? null : Math.round(Number(n) * (PER[(unit ?? '').toLowerCase()] ?? 1));
}

/** What a rate is in a form: "1G", and all its figures when it is not round. */
export function rateText(rate: number): string {
	const unit = (['t', 'g', 'm', 'k'] as const).find((u) => rate >= (PER[u] ?? 1));
	if (!unit) return String(rate);
	return `${rate / (PER[unit] ?? 1)}${unit.toUpperCase()}`;
}

/** How much traffic a change touches. What is not known is not 0. */
export function touches(e: Pick<Schema['Effect'], 'bytes_day' | 'share_day'>): string {
	// The API works it out for address ranges only. When the flow database is away it says so among the warnings.
	if (e.bytes_day === null) return 'How much traffic it touches is not known.';
	if (e.bytes_day === 0) return 'It touches no traffic of the past day.';
	const share = e.share_day === null ? '' : `, ${percent(e.share_day)} of all counted traffic`;
	return `It touches ${words(e.bytes_day, 'bytes')} of the past day${share}.`;
}

/** "8,120 a second", or "0.4 packets a second". A little is not 0. */
export const perSecond = (n: number | null | undefined, what = ''): string =>
	n == null
		? 'no data'
		: `${n > 0 && n < 0.1 ? 'under 0.1' : n > 0 && n < 10 ? n.toFixed(1) : count(n)} ${what}a second`;

const SIZES = ['bytes', 'KB', 'MB', 'GB', 'TB'];
/** Memory and disk count in 1,024, and have the units of the options: "128 MB". */
export function size(bytes: number): string {
	let v = bytes;
	let k = 0;
	while (v >= 1024 && k < SIZES.length - 1) {
		v /= 1024;
		k++;
	}
	return `${k === 0 || v >= 100 ? Math.round(v) : Number(v.toFixed(1))} ${SIZES[k] ?? ''}`;
}

/** "210 ms", "4.1 s". The collector gives 0 for a minute in which it stored nothing: then nobody measured it. */
export const milliseconds = (ms: number): string =>
	ms <= 0
		? 'Not measured'
		: ms < 1000
			? `${Math.round(ms)} ms`
			: ms < 120_000
				? `${(ms / 1000).toFixed(1)} s`
				: length(ms / 1000);

/** One "name=value" for each line of a field. A line without "=" is a mistake, and its number is given. */
export function pairs(text: string): { map: Record<string, string>; bad: number | null } {
	const map: Record<string, string> = {};
	for (const [i, line] of text.split('\n').entries()) {
		if (line.trim() === '') continue;
		const at = line.indexOf('=');
		if (at < 1) return { map, bad: i + 1 };
		map[line.slice(0, at).trim()] = line.slice(at + 1).trim();
	}
	return { map, bad: null };
}
export const lines = (map: Record<string, unknown> | undefined): string =>
	Object.entries(map ?? {})
		.map(([k, v]) => `${k}=${String(v)}`)
		.join('\n');

/** The entries of a field with one on each line, or with commas. */
export const listOf = (text: string): string[] =>
	text
		.split(/[\n,;]/)
		.map((t) => t.trim())
		.filter(Boolean);

/** The kinds of things that can be disabled, as the API writes them. */
export const KINDS_OFF: readonly Choice[] = [
	{ value: 'label', name: 'Labels' },
	{ value: 'group', name: 'Groups' },
	{ value: 'category', name: 'Applications' },
	{ value: 'tag', name: 'Tags' },
	{ value: 'organization', name: 'Organizations' },
	{ value: 'dashboard', name: 'Dashboards' },
	{ value: 'region', name: 'Regions' },
	{ value: 'site', name: 'Sites' },
	{ value: 'location', name: 'Locations' },
	{ value: 'router', name: 'Routers' },
	{ value: 'circuit', name: 'Circuits' },
	{ value: 'snmp_credential', name: 'SNMP credentials' },
	{ value: 'source', name: 'Sources' },
	{ value: 'watch', name: 'Watched and threat ranges' },
	{ value: 'alert_rule', name: 'Alert rules' },
	{ value: 'account', name: 'Users' }
];
/** And the other things that stand in the audit. */
export const KINDS_AUDIT: readonly Choice[] = [
	...KINDS_OFF,
	{ value: 'interface', name: 'Interfaces' },
	{ value: 'range', name: 'Address ranges' },
	{ value: 'server', name: 'Servers' },
	{ value: 'published-server', name: 'Public addresses of servers' },
	{ value: 'host-name', name: 'Host names' },
	{ value: 'provider', name: 'Provider lists' },
	{ value: 'as-file', name: 'AS data' },
	{ value: 'conflict', name: 'Conflicts' },
	{ value: 'ranking', name: 'Ranking of the sources' },
	{ value: 'sender', name: 'Senders' },
	{ value: 'flows', name: 'Stored flows' },
	{ value: 'investigation', name: 'Investigations' },
	{ value: 'export', name: 'Exports' },
	{ value: 'csv', name: 'Saved files' },
	{ value: 'settings', name: 'Settings' },
	{ value: 'tool-links', name: 'Links to other tools' },
	{ value: 'check-limit', name: 'Limits of checks' },
	{ value: 'alert', name: 'Alerts, marked as seen' },
	{ value: 'alert-channels', name: 'Where alerts go' },
	{ value: 'demo', name: 'Demo network' },
	{ value: 'token', name: 'Tokens' },
	{ value: 'job', name: 'Jobs' },
	{ value: 'audit', name: 'The audit' }
];

const FIELDS = ['site', 'organization', 'scope', 'class', 'function'];
/** "CSV and edits in flo", and where sources share a range: "CSV and edits in flo; site: Infoblox". The one that says most stands first. */
export function whoSays(sources: Readonly<Record<string, string>>): string {
	const by = new Map<string, string[]>();
	for (const field of [...new Set([...FIELDS, ...Object.keys(sources).sort()])]) {
		const source = sources[field];
		if (source) by.set(source, [...(by.get(source) ?? []), field]);
	}
	const [most, ...others] = [...by].sort((a, b) => b[1].length - a[1].length);
	return [most?.[0] ?? '', ...others.map(([source, of]) => `${of.join(', ')}: ${source}`)].join(
		'; '
	);
}
