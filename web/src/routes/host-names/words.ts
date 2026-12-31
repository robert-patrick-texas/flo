/** The words of the page Host names: where a name comes from, and what to do while there is none. */
import { systemName } from '#lib/admin/sources.ts';
import type { Schema } from '#lib/api/client.ts';

/** The system, and for a name that somebody gave in flo who that was. */
export const from = (r: Pick<Schema['HostName'], 'source' | 'updated_by'>): string =>
	r.source === 'flo' && r.updated_by ? `flo, ${r.updated_by}` : systemName(r.source);

/** The option that lets flo ask name servers. */
export const LOOKUPS = 'worker.reverse_dns';

export const SHOW = [
	{ value: 'all', name: 'All' },
	{ value: 'given', name: 'Given' },
	{ value: 'looked-up', name: 'Looked up' }
] as const;
interface Asked {
	find: string;
	show: (typeof SHOW)[number]['value'];
	role: Schema['AccountRole'];
	/** Whether flo asks name servers. undefined: only an admin can learn it. */
	lookups: boolean | undefined;
}
/** Why the list is empty, and what this person can do about it. */
export function nothing({ find, show, role, lookups }: Asked): string {
	if (find) return `No name fits "${find}".`;
	const add = {
		'read-only': 'Operators and admins can add one.',
		operator: 'Add one.',
		admin: 'Add one, or import a file.'
	}[role];
	const look =
		lookups === undefined
			? role === 'admin'
				? ''
				: 'An admin decides whether flo asks your name servers.'
			: lookups
				? 'flo asks your name servers about hosts with traffic, every ten minutes.'
				: `flo asks no name server. To change that, turn on ${LOOKUPS} with "flo config edit" on the server.`;
	const says = {
		all: ['No host has a name yet.', add, look],
		given: ['No given name yet.', add],
		'looked-up': ['No looked-up name yet.', look]
	}[show];
	return says.filter(Boolean).join(' ');
}
