/** The space that the flows take, as Collector health shows it. To reach the limit is no fault: flo holds what its disk allows (D-43). */
import type { Schema } from '../api/client.ts';
import { plural } from '../format.ts';
import { when } from '../time.ts';
import type { Tile } from './Tiles.svelte';
import { spaceFor, size } from './words.ts';

type Collector = Schema['Collector'];

/** "812 of 900 GB", and "900 MB of 1.2 TB". */
export function sizeOf(used: number, all: number): string {
	const [a, b] = [size(used), size(all)];
	const unit = b.slice(b.indexOf(' '));
	return `${a.endsWith(unit) ? a.slice(0, -unit.length) : a} of ${b}`;
}

export function diskTiles(c: Collector): Tile[] {
	const known = (bytes: number | null): string => (bytes === null ? 'Not known' : size(bytes));
	const { limit_by: by, limit_used: used, limit_bytes: all, record_days: days } = c;
	return [
		by === null || used === null || all === null
			? { name: 'Limit of the disk', value: 'Not known', note: 'flod has not measured it yet' }
			: {
					name: 'Limit of the disk',
					value: sizeOf(used, all),
					note: `${by === 'max_size' ? 'the data of flo' : 'all on that disk'}, by retention.${by}`
				},
		{
			name: 'Flow records',
			value: known(c.record_bytes),
			note: days === null ? undefined : `${days} of ${plural(c.record_days_wanted, 'day')}`
		},
		{
			name: 'Summaries',
			value: known(c.summary_bytes),
			// It stays true for months. While the limit still presses, a warning says so.
			note:
				c.shortened.length > 0
					? `${plural(c.shortened.length, 'summary', 'summaries')} shortened`
					: undefined
		},
		...pairTile(c),
		spaceFor(c.disk_days_left)
	];
}

/** Host pairs have a limit of their own. No tile: they are turned off, or there is none yet. */
function pairTile(c: Collector): Tile[] {
	if (c.pairs_counted === null && !c.pair_bytes) return [];
	return [
		{
			name: 'Host pairs',
			value: c.pair_bytes === null ? 'Not known' : size(c.pair_bytes),
			note: [
				c.pair_days === null ? '' : plural(c.pair_days, 'day'),
				c.pairs_counted === null
					? 'still being counted'
					: `counted up to ${when(Date.parse(c.pairs_counted))}`
			]
				.filter(Boolean)
				.join(', ')
		}
	];
}

/** Where the limit is in the graph of the disk, in percent. undefined: nobody knows it, or it is about the data of flo, and not about the disk. */
export function limitLine(c: Collector): number | undefined {
	if (c.limit_by === null || c.limit_by === 'max_size' || !c.limit_bytes || !c.disk_bytes)
		return undefined;
	return (100 * c.limit_bytes) / c.disk_bytes;
}
