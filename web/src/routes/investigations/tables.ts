/** The numbers of an answer that has no chart here, as a table: every route that a pin can ask has another form. */
import { isFields, type Fields } from '#lib/fields.ts';
import type { Schema } from '#lib/api/client.ts';
import { ofCircuits } from '#lib/dashboards/circuits.ts';
import { percent, words, type Measure } from '#lib/format.ts';
import { linkTo } from '#lib/links.ts';
import type { NumberRow, Numbers } from '#lib/table/numbers.ts';
import { at } from '#lib/time.ts';
import { ofPairs, PAIRS, pairs } from '../insight/capacity/use.ts';
import { ofExits, ofServers, ofSides } from '../insight/internet/internet.ts';
import { ofDifferences, ofGateways } from '../insight/path/path.ts';
import * as matrix from '../insight/relationships/matrix.ts';
import {
	contactNumbers,
	fanNumbers,
	newNumbers,
	portNumbers,
	sentNumbers
} from '../insight/security/numbers.ts';
import { contactsOf, newOf } from '../insight/security/security.ts';
import type { Pin } from './pins.ts';

/** The longest list of things in an answer: its rows, whatever they are called. */
function rowsIn(answer: Fields): Fields[] {
	const lists = Object.values(answer).filter(
		(v): v is Fields[] => Array.isArray(v) && v.length > 0 && v.every(isFields)
	);
	return lists.reduce<Fields[]>((a, b) => (b.length > a.length ? b : a), []);
}
const TIME = /^\d{4}-\d\d-\d\dT/;
/** A cell in words, or undefined for what no cell can show, such as a list of points. */
function cell(name: string, v: unknown): string | undefined {
	if (v === undefined) return undefined;
	if (v === null) return 'no data';
	if (typeof v === 'boolean') return v ? 'yes' : 'no';
	if (typeof v === 'string') return TIME.test(v) ? at(v) : v;
	if (typeof v === 'number')
		return name.startsWith('bytes')
			? words(v, 'bytes')
			: v.toLocaleString('en-US', { maximumFractionDigits: 3 });
	if (!isFields(v)) return undefined;
	const text = [v['name'], v['host'], v['address']].find((t) => typeof t === 'string' && t !== '');
	if (typeof text !== 'string') return undefined;
	const port = v['port'];
	return typeof port === 'number' && port > 0 ? `${text}, port ${port}` : text;
}
const headOf = (name: string): string =>
	name.charAt(0).toUpperCase() + name.slice(1).replaceAll('_', ' ');
const hrefOf = (v: unknown): string | undefined =>
	isFields(v) && typeof v['kind'] === 'string' && typeof v['id'] === 'string'
		? linkTo({ kind: v['kind'] as Schema['Ref']['kind'], id: v['id'] })
		: undefined;

/** Lists whose pages have numbers of their own: a pin has the same ones. */
function asOnItsPage(p: Pin, answer: Fields): Numbers | undefined {
	if (p.source === 'getBothSides') return ofSides(answer as Schema['InsideOutside']);
	if (p.source === 'getPathGateways') return ofGateways(answer as Schema['PathGateways']);
	if (p.source === 'query') return pairsIn(answer as Schema['Answer'], p.focus?.selection ?? []);
	const items = answer['items'];
	if (!Array.isArray(items)) return undefined;
	switch (p.source) {
		case 'listCircuitUse':
			return p.visual === PAIRS
				? ofPairs(pairs(items as Schema['CircuitUse'][]))
				: ofCircuits(items as Schema['CircuitUse'][]);
		case 'getSiteExits':
			return ofExits(items as Schema['SiteExit'][]);
		case 'getServersJoined':
			return ofServers(items as Schema['ServerJoined'][]);
		case 'listPathDifferences':
			return ofDifferences(items as Schema['PathDifference'][]);
		case 'listContacts':
			return contactNumbers(contactsOf(items as Schema['Contact'][], p.visual));
		case 'listFanOut':
			return (p.ask['order'] === 'bytes' ? sentNumbers : fanNumbers)(
				items as Schema['HostFanOut'][]
			);
		case 'listNewDestinations':
			return newNumbers(newOf(items as Schema['NewContact'][], p.visual));
		case 'listRarePorts':
			return portNumbers(items as Schema['RarePort'][]);
	}
	return undefined;
}

/** The list "Busiest pairs" beside a matrix. No other question of a chart comes here. */
function pairsIn(a: Schema['Answer'], terms: Schema['Term'][]): Numbers | undefined {
	const kind = matrix.KINDS.find((k) => `src.${k.field}` === a.columns[0]);
	const pairs = kind && matrix.pairsOf(kind, matrix.square(a, 'volume'));
	return pairs && matrix.ofPairs(pairs.filter(matrix.isAbout(kind, terms)), a.measure);
}

/** What these lists show on their own pages. Their rows have more fields. */
const OWN: Partial<Record<Pin['source'], Record<string, string>>> = {
	listConversations: {
		near: 'Here',
		far: 'Other end',
		category: 'Application',
		protocol_name: 'Protocol',
		bytes_in: 'In',
		bytes_out: 'Out',
		start: 'Began',
		end: 'Ended'
	},
	listFlows: {
		start: 'Began',
		src: 'From',
		dst: 'To',
		category: 'Application',
		protocol_name: 'Protocol',
		bytes: 'Bytes',
		packets: 'Packets',
		router: 'Router',
		mark: 'Counts'
	}
};
/** Things first, then words, numbers, and times: the settings database keeps no order of the fields. */
const rank = (v: unknown): number =>
	isFields(v) ? 0 : typeof v === 'number' ? 2 : typeof v === 'string' && TIME.test(v) ? 3 : 1;

/** The rows of any other route as a table, with each field that a cell can show. */
export function tableOf(p: Pin): Numbers {
	const answer = p.answer ?? {};
	return (
		asOnItsPage(p, answer) ?? overTime(p, answer) ?? shares(p, answer) ?? listed(p, wayIn(answer))
	);
}

/** Lists of numbers that begin at one time: a row for each step. */
function overTime(p: Pin, answer: Fields): Numbers | undefined {
	const { start, starts, step } = answer;
	const lines = Object.entries(answer).filter(
		(e): e is [string, (number | null)[]] =>
			Array.isArray(e[1]) &&
			e[1].length > 0 &&
			!e[1].some((v) => v !== null && typeof v !== 'number')
	);
	if (typeof start !== 'string' || typeof step !== 'number' || lines.length === 0) return undefined;
	const measure = (p.ask['measure'] as Measure | undefined) ?? 'bits_per_second';
	const most = Math.max(...lines.map(([, values]) => values.length));
	/** When the clocks change, the steps are not all as long, and the answer has the times. */
	const time = (i: number): number =>
		Array.isArray(starts) ? Date.parse(starts[i] as string) : Date.parse(start) + i * step * 1000;
	return {
		columns: [{ name: 'Time', time: true }, ...lines.map(([n]) => ({ name: headOf(n), measure }))],
		rows: Array.from({ length: most }, (_, i) => ({
			cells: [time(i), ...lines.map(([, values]) => values[i] ?? null)]
		}))
	};
}

/** A grid of shares has too many cells for a table: the worst one of each row says where to look. */
function shares(p: Pin, answer: Fields): Numbers | undefined {
	const known = (v: unknown): number[] => (v as (number | null)[]).filter((x) => x !== null);
	const word = (all: number[], of: (...v: number[]) => number): string =>
		all.length > 0 ? percent(of(...all)) : 'no data';
	if (p.source === 'getLoss')
		return {
			columns: [{ name: 'Router' }, { name: 'Most lost' }],
			rows: (answer as Schema['LossGrid']).routers.map((r) => ({
				cells: [r.router.name, word(known(r.lost), Math.max)],
				href: linkTo(r.router)
			}))
		};
	if (p.source === 'getCoverage')
		return {
			columns: [{ name: 'Site' }, { name: 'Out, least covered' }, { name: 'In, least covered' }],
			rows: (answer as Schema['CoverageGrid']).sites.map((s) => ({
				cells: [s.site.name, word(known(s.out), Math.min), word(known(s.in), Math.min)],
				href: linkTo(s.site)
			}))
		};
	return undefined;
}

/** The hops of both ways of a path in one list. */
function wayIn(answer: Fields): Fields[] {
	const hops = (['out', 'in'] as const).flatMap((way) => {
		const part = answer[way];
		return isFields(part) ? rowsIn(part).map((r) => ({ way: headOf(way), ...r })) : [];
	});
	return hops.length > 0 ? hops : rowsIn(answer);
}

function listed(p: Pin, rows: Fields[]): Numbers {
	const first = (n: string): unknown => rows.map((r) => r[n]).find((v) => v != null);
	const own = OWN[p.source];
	const names = own
		? Object.keys(own)
		: [...new Set(rows.flatMap((r) => Object.keys(r)))]
				.filter((n) => cell(n, first(n)) !== undefined)
				.sort((a, b) => rank(first(a)) - rank(first(b)));
	return {
		columns: names.map((n) => ({ name: own?.[n] ?? headOf(n) })),
		rows: rows.map((r): NumberRow => ({
			cells: names.map((n) => (n in r ? (cell(n, r[n]) ?? '') : '')),
			href: hrefOf(r[names[0] ?? ''])
		}))
	};
}
