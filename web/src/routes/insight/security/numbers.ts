/** The lists of the page Security as rows of plain numbers, for the table and the file. */
import type { Schema } from '#lib/api/client.ts';
import type { Cell } from '#lib/csv.ts';
import { percent } from '#lib/format.ts';
import type { Column, Numbers } from '#lib/table/numbers.ts';
import { of, type Contact, type Fan } from './security.ts';

type End = Schema['FlowEnd'];
/** Each end has two columns: a name alone does not say which address it had. */
const heads = (name: string): Column[] => [{ name }, { name: `${name}, address` }];
const cells = (e: End): Cell[] => [e.name, e.address];
const at = (time: string): number => Date.parse(time);

export const contactNumbers = (rows: readonly Contact[]): Numbers => ({
	columns: [
		{ name: 'The firewall' },
		{ name: 'Why' },
		...heads('Host'),
		{ name: 'Direction' },
		{ name: 'Address in the range' },
		{ name: 'Range' },
		{ name: 'Kind of range' },
		{ name: 'Reason' },
		{ name: 'Amount', measure: 'bytes' },
		{ name: 'Flows', measure: 'flows' },
		{ name: 'First', time: true },
		{ name: 'Last', time: true }
	],
	rows: rows.map((c) => ({
		cells: [
			of(c).name,
			c.why,
			...cells(c.host),
			c.direction === 'out' ? 'sent to' : 'received from',
			c.far.address,
			c.watch.prefix,
			c.watch.class,
			c.watch.reason,
			c.bytes,
			c.flows,
			at(c.first),
			at(c.last)
		]
	}))
});

export const fanNumbers = (rows: readonly Fan[]): Numbers => ({
	columns: [
		...heads('Host'),
		{ name: 'Hosts contacted in its busiest hour', measure: 'hosts' },
		{ name: 'Usual for that hour', measure: 'hosts' },
		{ name: 'Ports', measure: 'hosts' },
		{ name: 'Answered' },
		{ name: 'Hour', time: true }
	],
	rows: rows.map((f) => ({
		cells: [
			...cells(f.host),
			f.hosts,
			f.usual,
			f.ports,
			f.answered === null ? null : percent(f.answered),
			at(f.at)
		]
	}))
});

export const sentNumbers = (rows: readonly Fan[]): Numbers => ({
	columns: [
		...heads('Host'),
		{ name: 'Sent in its most unusual hour', measure: 'bytes' },
		{ name: 'Usual for that hour', measure: 'bytes' },
		{ name: 'Hour', time: true }
	],
	rows: rows.map((f) => ({ cells: [...cells(f.host), f.bytes, f.usual_bytes, at(f.at)] }))
});

export const newNumbers = (rows: readonly Schema['NewContact'][]): Numbers => ({
	columns: [
		...heads('Host'),
		{ name: 'New host' },
		{ name: 'New to it' },
		{ name: 'Most with' },
		{ name: 'Application' },
		{ name: 'Sent', measure: 'bytes' },
		{ name: 'First', time: true }
	],
	rows: rows.map((r) => ({
		cells: [
			...cells(r.host),
			r.new_host ? 'yes' : 'no',
			r.network.name,
			r.far.address,
			r.category.name,
			r.bytes,
			at(r.first)
		]
	}))
});

export const portNumbers = (rows: readonly Schema['RarePort'][]): Numbers => ({
	columns: [
		{ name: 'Port' },
		{ name: 'Hosts', measure: 'hosts' },
		...heads('Most from'),
		...heads('To'),
		{ name: 'Amount', measure: 'bytes' }
	],
	rows: rows.map((r) => ({
		cells: [serviceOf(r), r.hosts, ...cells(r.client), ...cells(r.server), r.bytes]
	}))
});
/** "tcp/4444" */
export const serviceOf = (r: Schema['RarePort']): string =>
	`${r.protocol_name.toLowerCase()}/${r.port}`;
