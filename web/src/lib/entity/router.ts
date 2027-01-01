/** What the page of a router says of its health and of its events. The page of an admin has the same words. */
import type { Tile } from '../admin/Tiles.svelte';
import { measured, perSecond, STATES } from '../admin/words.ts';
import type { Schema } from '../api/client.ts';
import { percent } from '../format.ts';
import type { Col } from '../table/DataTable.svelte';
import { at, length } from '../time.ts';

export function tilesOf(h: Schema['RouterHealth']): Tile[] {
	// The API gives 0 for what nobody measured. A router that is silent now lost nothing that anybody knows of.
	const heard = measured(h);
	const sends = h.state === 'reporting';
	const rate = (n: number): string => (heard ? perSecond(n) : 'Not known');
	const off = Math.abs(h.clock_ms);
	return [
		{
			name: 'State',
			value: STATES[h.state].name,
			note: h.faults[0] ?? (h.last ? `last packet ${at(h.last)}` : ''),
			tone: sends && h.faults.length > 0 ? 'attention' : STATES[h.state].tone
		},
		{ name: 'Records now', value: rate(h.records_per_second) },
		{ name: 'Average, past day', value: rate(h.average) },
		{ name: 'Highest 10 seconds', value: rate(h.peak), note: at(h.peak_at, '') },
		{
			name: 'Lost in the past hour',
			value: sends ? percent(h.lost) : 'Not known',
			tone: sends && h.lost > 0 ? 'error' : undefined
		},
		{
			name: 'Clock',
			value: !heard
				? 'Not known'
				: off < 1000
					? 'Right'
					: `${length(off / 1000)} ${h.clock_ms > 0 ? 'behind' : 'ahead'}`,
			note: heard && !sends ? 'when it last sent' : undefined,
			tone: heard && off > 5000 ? 'attention' : undefined
		}
	];
}

type Event = Schema['RouterEvent'];
const EVENTS: Record<Event['kind'], string> = {
	'template-changed': 'Template changed',
	restarted: 'Restarted',
	silent: 'Went silent',
	back: 'Sends again',
	sampled: 'Began to sample',
	'egress-metering': 'Measured when leaving too',
	clock: 'Clock changed',
	'unknown-interface': 'Unknown interface',
	'domain-gone': 'A part of it is silent',
	'sent-twice': 'Sent twice',
	'wrong-setting': 'Setting to change'
};
/** For rows of numbered(): two events can be the same in every field, such as one for each part of a router that restarts. */
export const eventCols: Col<Event & { n: number }>[] = [
	{ id: 'at', name: 'When', text: (e) => at(e.at), sort: (e) => e.at },
	{ id: 'kind', name: 'What', text: (e) => EVENTS[e.kind], sort: (e) => EVENTS[e.kind] },
	{ id: 'detail', name: 'Detail', text: (e) => e.detail }
];
