/** Circuits against their rate: the words, the order and the numbers of the page Capacity. What nobody measured is never said to be low. */
import type { Schema } from '#lib/api/client.ts';
import { FULL, load, NEARLY } from '#lib/charts/circuit.ts';
import type { Band, Series, Values } from '#lib/charts/series.ts';
import { insideOf, PLAIN } from '#lib/charts/series.ts';
import { over80 } from '#lib/dashboards/circuits.ts';
import { percent, plural } from '#lib/format.ts';
import type { Numbers } from '#lib/table/numbers.ts';
import type { SortValue } from '#lib/table/sort.ts';
import { DAY, length } from '#lib/time.ts';

export type Use = Schema['CircuitUse'];
export type Way = Schema['UseOneWay'];
export type Forecast = Schema['CircuitForecast'];
export type Dir = 'in' | 'out';
export const DIRS = ['in', 'out'] as const;

/** A share of the rate, or null where one of the two is not known. */
export const shareOf = (value: number | null, w: Way): number | null =>
	value === null || w.rate <= 0 ? null : value / w.rate;

/** The larger one of the two ways, and which it is. Null when neither is known. */
export function worst(u: Use, of: (w: Way) => number | null): { share: number; dir: Dir } | null {
	const known = DIRS.flatMap((dir) => {
		const share = of(u[dir]);
		return share === null ? [] : [{ share, dir }];
	});
	return known.sort((a, b) => b.share - a.share)[0] ?? null;
}
export const fullness = (u: Use) => worst(u, (w) => shareOf(w.p95, w));
export const inBusiness = (u: Use) => worst(u, (w) => shareOf(w.business_p95, w));
/** The way that was over 80% for longer. "none": neither was. Null: not known. */
function longest(u: Use): { minutes: number; dir: Dir } | 'none' | null {
	const over = over80(u);
	return over && (over.sort((a, b) => b.minutes - a.minutes)[0] ?? 'none');
}

/** Days of the API have no time and no zone. */
const DATE = new Intl.DateTimeFormat('en-US', {
	timeZone: 'UTC',
	month: 'short',
	day: 'numeric',
	year: 'numeric'
});
export const moment = (date: string): number => Date.parse(`${date}T00:00:00Z`);
/** "Aug 1, 2027" */
export const dateWords = (date: string): string => DATE.format(moment(date));

/** "+4.0%", "about the same", or "not known". */
export function growthWords(u: Pick<Use, 'grows' | 'steady'>): string {
	if (u.grows === null) return 'not known';
	if (u.steady) return 'about the same';
	return `${u.grows < 0 ? '−' : '+'}${percent(Math.abs(u.grows))}`;
}

/** "42 minutes in". "none" only where all of the period was seen. */
export function overWords(u: Use): string {
	const most = longest(u);
	if (!most) return 'not known';
	if (most !== 'none') return `${length(most.minutes * 60)} ${most.dir}`;
	return u.coverage.status === 'complete' ? 'none' : 'none seen';
}

/** No more than the usual ups and downs is no growth, so it does not stand above a circuit that grows. */
const growth = (u: Use): number | null => (u.grows !== null && u.steady ? 0 : u.grows);

export const ORDERS: Record<string, (u: Use) => SortValue> = {
	name: (u) => u.circuit.name,
	site: (u) => u.site.name,
	in: (u) => shareOf(u.in.p95, u.in),
	out: (u) => shareOf(u.out.p95, u.out),
	business: (u) => inBusiness(u)?.share,
	over: (u) => {
		const most = longest(u);
		return most === 'none' ? 0 : most?.minutes;
	},
	grows: growth,
	full: (u) => u.full_on
};

/** The answer that the page begins with. */
export function headline(all: readonly Use[], complete: boolean): string {
	if (all.length === 0) return 'no circuit';
	const known = all.flatMap((u) => {
		const f = fullness(u);
		return f ? [{ name: u.circuit.name, share: f.share }] : [];
	});
	if (known.length === 0) return 'nobody knows how full the circuits are';
	const hot = known.filter((k) => load(k.share) !== 'fine').sort((a, b) => b.share - a.share);
	const [one, two] = hot;
	if (!one) {
		return complete && known.length === all.length
			? 'no circuit is nearly full'
			: 'no circuit is seen nearly full';
	}
	if (hot.length === 1) return `${one.name} is ${percent(one.share)} full`;
	if (hot.length === 2 && two) return `${one.name} and ${two.name} are nearly full`;
	return `${hot.length} of ${plural(all.length, 'circuit')} are nearly full`;
}

const SOON = 90;
export interface Fact {
	name: string;
	value: string;
	note?: string;
	tone?: 'attention' | 'error';
}
/** The figures above the table. `to` is the end of the period, in milliseconds. */
export function facts(all: readonly Use[], to: number): Fact[] {
	const known = all.flatMap((u) => fullness(u)?.share ?? []);
	const hot = known.filter((s) => load(s) !== 'fine').length;
	const full = known.filter((s) => load(s) === 'full').length;
	const soon = all
		.flatMap((u) => (u.full_on ? [{ name: u.circuit.name, on: u.full_on }] : []))
		.filter((s) => moment(s.on) - to < SOON * DAY)
		.sort((a, b) => a.on.localeCompare(b.on));
	const overs = all.map((u) => ({ name: u.circuit.name, over: longest(u), words: overWords(u) }));
	const long = overs
		.flatMap(({ name, over }) => (over && over !== 'none' ? [{ name, ...over }] : []))
		.sort((a, b) => b.minutes - a.minutes)[0];
	const calm = overs.some((o) => o.over === 'none');
	const grows = all
		.filter((u) => (growth(u) ?? 0) > 0)
		.sort((a, b) => (growth(b) ?? 0) - (growth(a) ?? 0))[0];
	const lines = all.some((u) => u.fills);
	const blind = all.length - known.length;
	return [
		{
			name: 'Nearly full',
			value: known.length > 0 ? String(hot) : 'not known',
			note: full > 0 ? `${full} of them at ${percent(FULL)} or more` : `${percent(NEARLY)} or more`,
			...(full > 0 ? { tone: 'error' } : hot > 0 ? { tone: 'attention' } : {})
		},
		{
			name: `Full within ${SOON} days`,
			value: lines ? String(soon.length) : 'not known',
			note: soon[0]
				? `First: ${soon[0].name}, ${dateWords(soon[0].on)}`
				: lines
					? 'if they go on like this'
					: 'too few days yet',
			...(soon.length > 0 ? { tone: 'attention' } : {})
		},
		{
			name: 'Longest over 80%',
			value: long
				? length(long.minutes * 60)
				: !calm
					? 'not known'
					: overs.every((o) => o.words === 'none')
						? 'none'
						: 'none seen',
			note: long ? `${long.name}, ${long.dir}` : 'by means of 5 minutes'
		},
		{
			name: 'Grows fastest',
			value: grows ? growthWords(grows) : lines ? 'none' : 'not known',
			note: grows ? `${grows.circuit.name}, in 30 days` : 'in 30 days'
		},
		{
			name: 'Not known',
			value: String(blind),
			note: blind > 0 ? 'no measures, or no rate' : 'all have a rate and measures',
			...(blind > 0 ? { tone: 'attention' } : {})
		}
	];
}

/** Main and backup of one site. The lines to the Internet are a pair of their own. */
export interface Pair {
	key: string;
	site: Schema['Ref'];
	internet: boolean;
	main: Use[];
	backup: Use[];
	/** How much of the traffic the backup carries. null: a part of it is not known. */
	share: number | null;
}
export function pairs(all: readonly Use[]): Pair[] {
	const by = new Map<string, Pair>();
	for (const u of all) {
		const key = `${u.site.id}:${u.circuit.internet ? 'internet' : 'wan'}`;
		const pair = by.get(key) ?? {
			key,
			site: u.site,
			internet: u.circuit.internet,
			main: [],
			backup: [],
			share: null
		};
		(u.circuit.backup ? pair.backup : pair.main).push(u);
		by.set(key, pair);
	}
	const carried = (list: Use[]): number | null =>
		list
			.flatMap((u) => [u.in.average, u.out.average])
			.reduce<number | null>((a, v) => (a === null || v === null ? null : a + v), 0);
	return [...by.values()]
		.filter((p) => p.site.id !== '0' && p.main.length > 0 && p.backup.length > 0)
		.map((p) => {
			const [main, backup] = [carried(p.main), carried(p.backup)];
			const share =
				main === null || backup === null || main + backup === 0 ? null : backup / (main + backup);
			return { ...p, share };
		})
		.sort((a, b) => (b.share ?? -1) - (a.share ?? -1) || a.site.name.localeCompare(b.site.name));
}

/** One circuit over time as a series, so that the chart of a line can draw it. */
export function seriesFrom(f: Forecast): Series {
	const start = Date.parse(f.start);
	const band: Band = {
		key: 'total',
		name: 'All traffic',
		short: 'All',
		slot: PLAIN,
		in: f.in,
		out: f.out,
		mean: { in: f.use.in.average, out: f.use.out.average }
	};
	const time = (i: number): number => start + i * f.step * 1000;
	return {
		time,
		step: f.step * 1000,
		inside: insideOf(time, Date.parse(f.info.from), Date.parse(f.info.to)),
		n: f.in.length,
		measure: 'bits_per_second',
		dirs: DIRS,
		bands: [band],
		total: band,
		covered: known(f.in, f.out),
		peak: null
	};
}
const known = (a: Values, b: Values): Values =>
	a.map((v, i) => (v === null && (b[i] ?? null) === null ? null : 1));

const rate = 'bits_per_second' as const;
export const ofUses = (all: readonly Use[]): Numbers => ({
	columns: [
		{ name: 'Circuit' },
		{ name: 'Site' },
		{ name: 'Kind' },
		...DIRS.flatMap((d) =>
			['rate', '95th percentile', 'business hours', 'mean', 'peak'].map((n) => ({
				name: `${n}, ${d}`,
				measure: rate
			}))
		),
		{ name: 'Minutes over 80%, in' },
		{ name: 'Minutes over 80%, out' },
		{ name: 'Growth in 30 days' },
		{ name: 'Full' }
	],
	rows: all.map((u) => ({
		cells: [
			u.circuit.name,
			u.site.name,
			kindOf(u),
			...DIRS.map((d) => u[d]).flatMap((w) => [
				w.rate > 0 ? w.rate : null,
				w.p95,
				w.business_p95,
				w.average,
				w.peak
			]),
			minutes(u.in),
			minutes(u.out),
			growthWords(u),
			u.full_on ?? 'no date'
		]
	}))
});
const minutes = (w: Way): string =>
	w.minutes_over_80 === null ? 'not known' : String(w.minutes_over_80);
export const kindOf = (u: Use): string =>
	[u.circuit.internet ? 'Internet' : '', u.circuit.backup ? 'backup' : 'main']
		.filter(Boolean)
		.join(' ');

export const ofDays = (f: Forecast): Numbers => ({
	columns: [{ name: 'Day' }, { name: 'In', measure: rate }, { name: 'Out', measure: rate }],
	rows: f.days.map((d, i) => ({
		cells: [dateWords(d), f.in_days.busy[i] ?? null, f.out_days.busy[i] ?? null]
	}))
});

export const ofPairs = (all: readonly Pair[]): Numbers => ({
	columns: [
		{ name: 'Site' },
		{ name: 'Main' },
		{ name: 'Backup' },
		{ name: 'Share of the traffic on the backup' }
	],
	rows: all.map((p) => ({
		cells: [
			p.site.name,
			...[p.main, p.backup].map((l) => l.map((u) => u.circuit.name).join(', ')),
			p.share === null ? 'not known' : percent(p.share)
		]
	}))
});
