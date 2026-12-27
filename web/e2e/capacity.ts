/** Circuits as flo-api would tell of them: full, half empty, growing, without a rate and without a measure. */
import type { Page } from '@playwright/test';
import type { components } from '../src/lib/api/schema.d.ts';

type Schema = components['schemas'];
export type Use = Schema['CircuitUse'];
const DAY = 86_400_000;
const END = Date.parse('2026-12-26T15:00:00Z');
const day = (at: number): string => new Date(at).toISOString().slice(0, 10);

const COVERED: Schema['Coverage'] = {
	status: 'complete',
	share: 1,
	lost: 0,
	silent: [],
	notes: []
};
const INFO: Schema['Info'] = {
	from: '2026-12-25T15:00:00Z',
	to: '2026-12-26T15:00:00Z',
	resolution: '5-minutes',
	step: 300,
	newest: '2026-12-26T14:59:00Z',
	age_seconds: 40,
	coverage: COVERED,
	settings_version: 57,
	took_ms: 12,
	demo: false,
	seconds_in: 86400,
	seconds_out: 86400
};

interface Given {
	id: number;
	name: string;
	site: string;
	in?: number;
	out?: number;
	backup?: boolean;
	internet?: boolean;
	rate?: number;
	grows?: number | null;
	full?: string | null;
	steady?: boolean;
	flows?: boolean;
	over?: number;
}
const way = (share: number | undefined, rate: number, over: number): Schema['UseOneWay'] =>
	share === undefined
		? {
				rate,
				p95: null,
				peak: null,
				business_p95: null,
				average: null,
				minutes_over_80: null,
				minutes_over_95: null
			}
		: {
				rate,
				p95: share * (rate || 1e9),
				peak: Math.min(1, share * 1.2) * (rate || 1e9),
				peak_at: '2026-12-26T14:10:00Z',
				business_p95: Math.min(1, share * 1.1) * (rate || 1e9),
				average: share * 0.5 * (rate || 1e9),
				minutes_over_80: rate > 0 ? over : null,
				minutes_over_95: rate > 0 ? 0 : null
			};

function use(g: Given): Use {
	const rate = g.rate ?? 1e9;
	const seen = g.in !== undefined;
	return {
		circuit: {
			id: g.id,
			name: g.name,
			carrier: 'Example Carrier',
			interface_id: 500 + g.id,
			interface: { kind: 'interface', id: String(500 + g.id), name: 'Te0/0/0' },
			router: { kind: 'router', id: String(g.id), name: `${g.site.toLowerCase()}-wan-r01` },
			site: { kind: 'site', id: String(100 + Number(g.site.slice(1))), name: g.site },
			rate_in: rate,
			rate_out: rate,
			backup: g.backup ?? false,
			internet: g.internet ?? false,
			enabled: true,
			source: 'flo',
			revision: 1,
			created_at: '2026-12-01T14:00:00Z',
			updated_at: '2026-12-01T14:00:00Z',
			updated_by: 'Example Admin'
		},
		site: { kind: 'site', id: String(100 + Number(g.site.slice(1))), name: g.site },
		in: way(g.in, rate, g.over ?? 0),
		out: way(g.out, rate, 0),
		grows: g.grows ?? null,
		...(g.grows == null ? {} : { fills: 'in' as const, steady: g.steady ?? false }),
		full_on: g.full ?? null,
		assumptions:
			g.grows == null
				? [
						'No forecast yet: flo needs 10 working days of the last 60, with 20 known hours in each.'
					]
				: [
						'Straight line through the busy hour of 43 working days, inbound: the way that fills first.',
						'The busy hour of a day is the 95th percentile of its hours. Holidays count as working days.',
						'It goes on growing by the same amount each day, and the rate stays the same.'
					],
		from_counters: !(g.flows ?? false) && seen,
		coverage: seen
			? COVERED
			: {
					...COVERED,
					status: 'none',
					share: null,
					notes: ['Neither counters nor flows are known of this interface in this period.']
				}
	};
}

export const CIRCUITS: Use[] = [
	{
		id: 1,
		name: 'S01 main',
		site: 'S01',
		in: 0.96,
		out: 0.4,
		grows: 0.1,
		full: '2027-01-20',
		over: 190
	},
	{ id: 2, name: 'S02 main', site: 'S02', in: 0.31, out: 0.83, grows: 0.02, steady: true },
	{
		id: 3,
		name: 'S03 main',
		site: 'S03',
		in: 0.62,
		out: 0.2,
		grows: 0.15,
		full: '2027-03-11',
		over: 10
	},
	{
		id: 4,
		name: 'S04 backup',
		site: 'S04',
		in: 0.55,
		out: 0.3,
		backup: true,
		grows: 0.01,
		steady: true,
		rate: 5e8
	},
	{ id: 5, name: 'S05 main', site: 'S05', in: 0.4, out: 0.41, grows: -0.08, flows: true },
	{ id: 6, name: 'S06 main', site: 'S06', in: 0.3, out: 0.1 },
	{ id: 7, name: 'S04 main', site: 'S04', in: 0.12, out: 0.1, grows: 0.01, steady: true },
	{
		id: 8,
		name: 'S01 backup',
		site: 'S01',
		in: 0.02,
		out: 0.01,
		backup: true,
		grows: 0,
		steady: true,
		rate: 5e8
	},
	{ id: 9, name: 'S07 main', site: 'S07', in: 0.2, out: 0.1, rate: 0 },
	{ id: 10, name: 'S08 main', site: 'S08' },
	{ id: 11, name: 'S09 main', site: 'S09', in: 0.01, out: 0.01, grows: 0, steady: true },
	{ id: 12, name: 'S10 main', site: 'S10', in: 0.01, out: 0.01, grows: 0, steady: true }
].map(use);

/** 43 working days up to the day of the mock. The busy hour grows from 700 Mbps to 930 Mbps, and one day is a holiday. */
export function forecastOf(id: number): Schema['CircuitForecast'] {
	const one = CIRCUITS.find((c) => c.circuit.id === id);
	if (!one) throw new Error(`there is no circuit ${id}`);
	const days = Array.from({ length: 60 }, (_, i) => END - (59 - i) * DAY)
		.filter((at) => ![0, 6].includes(new Date(at).getUTCDay()))
		.map(day);
	const busy = days.map((_, i) => (i === 20 ? 9e7 : 7e8 + i * 5.4e6 + (i % 3) * 2e7));
	const points = (top: number) =>
		Array.from({ length: 96 }, (_, i) =>
			i >= 60 && i < 66
				? null
				: top * (0.35 + 0.65 * Math.max(0, Math.sin(((i - 20) / 96) * Math.PI)))
		);
	return {
		use: one,
		beside: CIRCUITS.filter((c) => c.site.id === one.site.id && c !== one),
		start: INFO.from,
		step: 900,
		in: points(9.6e8),
		out: points(4e8),
		days,
		in_days: {
			busy,
			first: 7.1e8,
			last: 9.4e8,
			clear: true,
			over_80_on: '2026-11-20',
			full_on: '2027-01-20'
		},
		out_days: {
			busy: days.map((_, i) => 3.6e8 + (i % 5) * 1e7),
			first: 3.8e8,
			last: 3.8e8,
			clear: false,
			over_80_on: null,
			full_on: null
		},
		info: INFO
	};
}

/** 24 hours, of which three are above all weeks before, and one has nothing to compare with. */
export function usualOf(direction: string | undefined): Schema['Usual'] {
	const shape = Array.from({ length: 24 }, (_, i) => 1e9 * (1 + Math.sin((i / 24) * Math.PI)));
	const scale = direction === 'out' ? 0.3 : 1;
	const known = (i: number, v: number): number | null => (i === 5 ? null : v * scale);
	return {
		start: INFO.from,
		step: 3600,
		value: shape.map((v, i) => (i === 11 ? null : (i > 18 && i < 22 ? 1.7 : 1.02) * v * scale)),
		usual: shape.map((v, i) => known(i, v)),
		low: shape.map((v, i) => known(i, v * 0.85)),
		high: shape.map((v, i) => known(i, v * 1.15)),
		sound: shape.map(() => true),
		weeks: 4,
		info: { ...INFO, step: 3600 }
	};
}

/** Answers the three routes. The bodies that the page sent are in what it gives back. */
export async function capacity(
	page: Page,
	change: { items?: Use[]; info?: Partial<Schema['Info']> } = {}
): Promise<Record<'list' | 'one' | 'usual', unknown[]>> {
	const asked: Record<'list' | 'one' | 'usual', unknown[]> = { list: [], one: [], usual: [] };
	await page.route('**/api/v1/capacity/**', async (route) => {
		const path = new URL(route.request().url()).pathname;
		const body = route.request().postDataJSON() as Schema['UsualQuery'];
		const id = /circuits\/(\d+)$/.exec(path)?.[1];
		asked[id ? 'one' : path.endsWith('usual') ? 'usual' : 'list'].push(body);
		await route.fulfill({
			json: id
				? forecastOf(Number(id))
				: path.endsWith('usual')
					? usualOf(body.direction)
					: { items: change.items ?? CIRCUITS, info: { ...INFO, ...change.info } }
		});
	});
	return asked;
}
