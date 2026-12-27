/** One interface or one circuit: what it is, and how fast. */
import { answer, api, type Schema } from '../api/client.ts';
import { createQuery } from '@tanstack/svelte-query';

export interface Line {
	/** "s01-wan-r01 Te0/0/0" */
	name: string;
	router: Schema['Ref'] | undefined;
	site: Schema['Ref'] | undefined;
	interface?: Schema['Interface'];
	circuit?: Schema['Circuit'];
	/** bit/s, each way. null: nobody has said how fast it is. */
	rate: { in: number; out: number } | null;
	/** What the rate is: of the circuit, or only of the port. */
	of: 'circuit' | 'port';
}

/** Near and far do not follow a line or a router (contract/query.md), so "here" is the site of its router, as people read it. */
export const atSite = (site: Schema['Ref']): { also: Schema['Term']; note: string } => ({
	also: { field: 'near.site', op: 'is', values: [site.id] },
	note: `Traffic with an end at ${site.name}`
});

/** The rate of a circuit is what was bought. The speed of its port can be ten times that, and then says little. */
export function lineOf(i: Schema['Interface'] | undefined, c: Schema['Circuit'] | undefined): Line {
	const router = i?.router ?? c?.router;
	const name = i ? `${i.router.name} ${i.name}` : (c?.name ?? '');
	const base = {
		name,
		router,
		site: i?.site ?? c?.site,
		...(i ? { interface: i } : {}),
		...(c ? { circuit: c } : {})
	};
	if (c && c.rate_in > 0 && c.rate_out > 0)
		return { ...base, rate: { in: c.rate_in, out: c.rate_out }, of: 'circuit' };
	return { ...base, rate: i?.speed ? { in: i.speed, out: i.speed } : null, of: 'port' };
}

async function load(kind: 'interface' | 'circuit', id: number, signal: AbortSignal): Promise<Line> {
	const one = (n: number) => ({ params: { path: { id: n } }, signal });
	if (kind === 'circuit') {
		const c = await answer(api.GET('/circuits/{id}', one(id)));
		const on = c.interface_id;
		return lineOf(on ? await answer(api.GET('/interfaces/{id}', one(on))) : undefined, c);
	}
	const i = await answer(api.GET('/interfaces/{id}', one(id)));
	const on = Number(i.circuit?.id ?? 0);
	return lineOf(i, on ? await answer(api.GET('/circuits/{id}', one(on))) : undefined);
}

/** What an interface faces, as people say it. */
export const ROLES: Record<Schema['InterfaceRole'], string> = {
	'not-set': 'not set',
	hosts: 'faces hosts',
	cloud: 'to a cloud',
	firewall: 'to a firewall',
	wan: 'to other sites',
	router: 'to another router here',
	outside: 'outside the firewall',
	unused: 'not in use',
	tunnel: 'tunnel'
};

export const useLine = (kind: () => 'interface' | 'circuit', id: () => string) =>
	createQuery(() => ({
		queryKey: ['line', kind(), id()],
		queryFn: ({ signal }: { signal: AbortSignal }) => load(kind(), Number(id()), signal)
	}));
