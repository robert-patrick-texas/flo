/** Where the other end of the traffic is, in four kinds of place. */
import type { Schema } from '../api/client.ts';
import type { Answer } from '../ask/ask.ts';
import { sum, whole } from '../format.ts';
import { endOf, PROVIDER, SITE } from './networks.ts';

type Place = 'center' | 'cloud' | 'internet' | 'site' | 'nowhere';
export interface PlaceOf {
	id: Place;
	name: string;
	/** null: a part of it is not known. */
	value: number | null;
}
const NAMES: readonly [Place, string][] = [
	['center', 'Data centers'],
	['cloud', 'Cloud and SaaS'],
	['internet', 'Other Internet'],
	['site', 'Field sites'],
	['nowhere', 'No known place']
];

/** From the ranking of all networks (networks.ts). `kinds` has the kind of each site by its ID. */
export function placesOf(
	networks: Answer,
	kinds: ReadonlyMap<string, Schema['Site']['kind']>
): PlaceOf[] {
	const place = (key: string): Place => {
		const { field, id } = endOf(key);
		if (field === PROVIDER) return id === '0' ? 'internet' : 'cloud';
		const kind = kinds.get(id);
		if (!kind) return 'nowhere';
		return kind === 'field' ? 'site' : 'center';
	};
	const rows = networks.rows.map((r) => ({
		at: place(r.key[0]?.id ?? ''),
		value: whole(r, networks.measure)
	}));
	// What the limit cut off has no place that anybody could name.
	rows.push({ at: 'nowhere', value: whole(networks.rest.row, networks.measure) });
	return NAMES.map(([id, name]) => ({
		id,
		name,
		value: sum(rows.filter((r) => r.at === id).map((r) => r.value))
	}));
}

/** The part of a site whose other end is at that site too. null: there is none, or it is not known. */
export function stayed(networks: Answer, site: string): number | null {
	const row = networks.rows.find((r) => r.key[0]?.id === `${SITE}:${site}`);
	return row ? whole(row, networks.measure) : null;
}
