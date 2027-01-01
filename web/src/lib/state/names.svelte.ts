/** The names of the things in the selection. The address of a page holds only their IDs. */
import { SvelteMap } from 'svelte/reactivity';
import { answer, api } from '../api/client.ts';
import { words } from '../format.ts';
import { length } from '../time.ts';
import { plain, type Term } from './terms.ts';

const MOST = 2000;
/** A chip names this many values, and gives the number of the others. */
const SHOWN = 2;

/** What a field is called on the page. */
const FIELDS: Record<string, string> = {
	site: 'Site',
	region: 'Region',
	site_kind: 'Kind of site',
	label: 'Label',
	organization: 'Organization',
	range: 'Range',
	scope: 'Scope',
	class: 'Class',
	provider: 'Provider',
	group: 'Traffic',
	as: 'AS',
	host: 'Host',
	server: 'Server',
	address: 'Address',
	port: 'Port',
	app: 'Application',
	tag: 'Tag',
	initiator: 'Started',
	protocol: 'Protocol',
	service: 'Service',
	dscp: 'DSCP',
	router_app: 'Named by router',
	vrf: 'VRF',
	router: 'Router',
	interface: 'Interface',
	role: 'Role',
	circuit: 'Circuit',
	carrier: 'Carrier',
	data_center: 'Data center on the way',
	gateway: 'Gateway',
	conversation: 'Conversation',
	hour: 'Hour',
	weekday: 'Weekday',
	bytes: 'Size',
	packets: 'Packets',
	seconds: 'Duration'
};
const ENDS: Record<string, string> = { near: 'near', far: 'other end', src: 'from', dst: 'to' };

/** Values that mean the same in every network. */
const FIXED: Record<string, string> = {
	'site:1': 'outside',
	'site:2': 'not known',
	'site:3': 'none',
	'app:1': 'Unclassified',
	'label:0': 'none',
	'organization:0': 'none',
	'group:0': 'not grouped',
	'provider:0': 'none',
	'server:0': 'none',
	'role:wan': 'WAN',
	'initiator:near': 'here',
	'initiator:far': 'at the other end',
	'initiator:unknown': 'not known',
	'site_kind:field': 'field site',
	'site_kind:data-center': 'data center',
	// The same as in internal/query/terms.go: names.test.ts compares them.
	'protocol:1': 'ICMP',
	'protocol:2': 'IGMP',
	'protocol:4': 'IPIP',
	'protocol:6': 'TCP',
	'protocol:17': 'UDP',
	'protocol:33': 'DCCP',
	'protocol:41': 'IPv6',
	'protocol:46': 'RSVP',
	'protocol:47': 'GRE',
	'protocol:50': 'ESP',
	'protocol:51': 'AH',
	'protocol:58': 'ICMPv6',
	'protocol:88': 'EIGRP',
	'protocol:89': 'OSPF',
	'protocol:103': 'PIM',
	'protocol:112': 'VRRP',
	'protocol:115': 'L2TP',
	'protocol:132': 'SCTP',
	'protocol:136': 'UDP-Lite'
};

/** Who started the traffic, in the words of the menu and of the figures beside the headline. */
export const STARTED: Record<'near' | 'far' | 'unknown', string> = {
	near: 'Started here',
	far: 'Started at the other end',
	unknown: 'Not known who started'
};

const known = new SvelteMap<string, string>();
// eslint-disable-next-line svelte/prefer-svelte-reactivity -- nothing on a page depends on what was asked
const asked = new Set<string>();

export function learn(field: string, id: string, name: string): void {
	const key = `${plain(field)}:${id}`;
	if (known.get(key) === name) return;
	const oldest = known.keys().next();
	if (known.size >= MOST && !oldest.done) known.delete(oldest.value);
	known.set(key, name);
}

/** The API answers a search with a label such as "Label Contractors": then nobody has to ask for the name. */
export function learnFrom(term: Term, label = ''): void {
	const title = `${FIELDS[term.field] ?? ''} `;
	const [id, ...more] = term.values;
	if (id && more.length === 0 && GET[term.field] && label.startsWith(title))
		learn(term.field, id, label.slice(title.length));
}

type Get = (id: number) => Promise<string | undefined>;
const params = (id: number) => ({ params: { path: { id } } });
const GET: Record<string, Get> = {
	site: async (id) => {
		const s = await answer(api.GET('/sites/{id}', params(id)));
		return s.name && s.name !== s.code ? `${s.code} ${s.name}` : s.code;
	},
	region: async (id) => (await answer(api.GET('/regions/{id}', params(id)))).name,
	label: async (id) => (await answer(api.GET('/labels/{id}', params(id)))).name,
	organization: async (id) => (await answer(api.GET('/organizations/{id}', params(id)))).name,
	group: async (id) => (await answer(api.GET('/groups/{id}', params(id)))).name,
	app: async (id) => (await answer(api.GET('/categories/{id}', params(id)))).name,
	tag: async (id) => (await answer(api.GET('/tags/{id}', params(id)))).name,
	// A flow holds the number of a provider's list, and not its ID.
	provider: async (n) =>
		(await answer(api.GET('/providers'))).items.find((p) => p.number === n)?.name,
	server: async (id) => (await answer(api.GET('/enterprise-servers/{id}', params(id)))).name,
	router: async (id) => (await answer(api.GET('/routers/{id}', params(id)))).name,
	interface: async (id) => {
		const i = await answer(api.GET('/interfaces/{id}', params(id)));
		return `${i.router.name} ${i.name}`;
	},
	circuit: async (id) => (await answer(api.GET('/circuits/{id}', params(id)))).name
};

/** Another person is here, or nobody. */
export function forgetNames(): void {
	known.clear();
	asked.clear();
}

/** Asks for the names that a chip shows and nobody has said yet. Each one is asked once, and again when that failed. */
export function need(terms: readonly Term[]): void {
	for (const term of terms) {
		const field = plain(term.field);
		const get = GET[field];
		if (!get) continue;
		for (const id of term.values.slice(0, SHOWN)) {
			const key = `${field}:${id}`;
			if (FIXED[key] || known.has(key) || asked.has(key) || !/^\d+$/.test(id)) continue;
			asked.add(key);
			get(Number(id)).then(
				(name) => name && learn(field, id, name),
				() => asked.delete(key)
			);
		}
	}
}

/** A name that is not known yet shows as its number. */
export function nameOf(field: string, id: string): string {
	const key = `${plain(field)}:${id}`;
	return FIXED[key] ?? known.get(key) ?? (GET[plain(field)] ? `number ${id}` : id);
}

export interface ChipText {
	kind: string;
	value: string;
}
export function chipText(term: Term): ChipText {
	const field = plain(term.field);
	const end = term.field.includes('.') ? ENDS[term.field.split('.')[0] ?? ''] : undefined;
	const kind = (FIELDS[field] ?? field) + (end ? `, ${end}` : '');
	const op = term.op ?? 'is';
	if (op === 'over' || op === 'under')
		return { kind, value: `${op} ${size(field, term.values[0])}` };
	const names = term.values.slice(0, SHOWN).map((id) => nameOf(term.field, id));
	const more = term.values.length - names.length;
	const list = more > 0 ? `${names.join(', ')} and ${more} more` : names.join(' or ');
	return { kind, value: op === 'not' ? `not ${list}` : list };
}

function size(field: string, value = ''): string {
	const n = Number(value);
	if (field === 'bytes') return words(n, 'bytes');
	return field === 'seconds' ? length(n) : `${words(n, 'packets')} packets`;
}
