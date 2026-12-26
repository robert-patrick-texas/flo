/** The names of the things in the selection. The address of a page holds only their IDs. */
import { SvelteMap } from 'svelte/reactivity';
import { api } from '../api/client.ts';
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
	'initiator:near': 'here',
	'initiator:far': 'at the other end',
	'initiator:unknown': 'not known',
	'protocol:1': 'ICMP',
	'protocol:6': 'TCP',
	'protocol:17': 'UDP',
	'site_kind:field': 'field site',
	'site_kind:data-center': 'data center'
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

type Get = (id: number) => Promise<string | undefined>;
const params = (id: number) => ({ params: { path: { id } } });
const GET: Record<string, Get> = {
	site: async (id) => {
		const s = (await api.GET('/sites/{id}', params(id))).data;
		return s && (s.name && s.name !== s.code ? `${s.code} ${s.name}` : s.code);
	},
	region: async (id) => (await api.GET('/regions/{id}', params(id))).data?.name,
	label: async (id) => (await api.GET('/labels/{id}', params(id))).data?.name,
	organization: async (id) => (await api.GET('/organizations/{id}', params(id))).data?.name,
	group: async (id) => (await api.GET('/groups/{id}', params(id))).data?.name,
	app: async (id) => (await api.GET('/categories/{id}', params(id))).data?.name,
	tag: async (id) => (await api.GET('/tags/{id}', params(id))).data?.name,
	// A flow holds the number of a provider's list, and not its ID.
	provider: async (n) =>
		(await api.GET('/providers')).data?.items.find((p) => p.number === n)?.name,
	router: async (id) => (await api.GET('/routers/{id}', params(id))).data?.name,
	interface: async (id) => {
		const i = (await api.GET('/interfaces/{id}', params(id))).data;
		return i && `${i.router.name} ${i.name}`;
	},
	circuit: async (id) => (await api.GET('/circuits/{id}', params(id))).data?.name
};

/** Asks for the names that a chip shows and nobody has said yet. Each one is asked once. */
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
