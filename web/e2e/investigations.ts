/** An API that remembers the investigations that it was sent. The mock API forgets each change. */
import type { Page } from '@playwright/test';
import type { components } from '../src/lib/api/schema.d.ts';

type Schemas = components['schemas'];
export type Investigation = Schemas['Investigation'];
export type Pin = Schemas['Pin'];
type Input = Schemas['InvestigationInput'];

export interface Store {
	all: Investigation[];
	/** What was sent, in its order. */
	sent: { method: string; path: string; body: unknown }[];
	/** Someone else changes each one between two requests, this many times. */
	faster: number;
}
/** An investigation, or a pin in one. */
export const card = (page: Page, title: string) =>
	page
		.getByRole('article')
		.filter({ has: page.getByRole('heading', { name: title, exact: true }) });
/** The pins that were sent. */
export const pinned = (store: Store): Schemas['PinInput'][] =>
	store.sent.filter((s) => s.path.endsWith('/pins')).map((s) => s.body as Schemas['PinInput']);
const TIME = { from: '2026-12-26T09:00:00Z', to: '2026-12-26T15:00:00Z' };

export const investigation = (more: Partial<Investigation> = {}): Investigation => ({
	id: 200,
	title: 'S14 slow on Friday',
	ticket: 'INC-1234',
	note: 'Users at S14 say that files open slowly since 10:00.\n\nThe backup of the file server began at the same time.',
	open: true,
	pins: [],
	created_at: '2026-12-26T15:10:00Z',
	updated_at: '2026-12-26T16:00:00Z',
	updated_by: 'Example Operator',
	revision: 3,
	owner: 'Example Operator',
	expired_pins: 0,
	...more
});

/** Asks the mock API for the answer, as flo-api asks itself. */
async function answered(page: Page, input: Schemas['PinInput'], n: number): Promise<Pin> {
	const path = { query: '/query', listConversations: '/conversations' }[input.source as string];
	const response = await page.request.post(`/api/v1${path ?? '/query'}`, { data: input.ask });
	return {
		...input,
		id: `n${n}`,
		answer: (await response.json()) as Record<string, unknown>,
		cut: false,
		expired: false,
		at: '2026-12-26T15:20:00Z',
		by: 'Example Operator'
	};
}

const CHARTS: readonly [string, string, Partial<Schemas['Query']>, string?][] = [
	[
		'Traffic of S14',
		'area',
		{ kind: 'series', group_by: ['app'], limit: 8 },
		'Backup starts at 10:00 and fills the circuit.'
	],
	['Busiest hosts', 'bars', { kind: 'ranking', group_by: ['near.host'], limit: 8 }],
	[
		'What changed',
		'changed',
		{ kind: 'ranking', group_by: ['app'], compare: { with: 'day-before' }, order: 'change' }
	],
	['Sites by application', 'heatmap', { kind: 'cross', group_by: ['near.site', 'app'], limit: 8 }],
	[
		'Who talks to what',
		'sankey',
		{ kind: 'cross', group_by: ['near.site', 'app', 'far.site'], limit: 6 }
	],
	['Map of the sites', 'map', { kind: 'ranking', group_by: ['near.site'], limit: 500 }],
	['Where the other end is', 'waffle', { kind: 'ranking', group_by: ['far.site_kind'], limit: 3 }],
	['How much', 'whole', { kind: 'total' }],
	['As a table', 'table', { kind: 'ranking', group_by: ['near.site', 'app'], limit: 20 }]
];
/** A pin of each look, and one of another route. */
export async function everyLook(page: Page): Promise<Pin[]> {
	const pins: Pin[] = [];
	for (const [title, visual, more, note] of CHARTS)
		pins.push(
			await answered(
				page,
				{
					title,
					visual,
					page: '/explore',
					source: 'query',
					ask: { view: 'counted', measure: 'bits_per_second', time: TIME, ...more },
					...(note ? { note } : {})
				},
				pins.length + 1
			)
		);
	pins.push(
		await answered(
			page,
			{
				title: 'Conversations',
				visual: 'table',
				page: '/explore/conversations',
				source: 'listConversations',
				ask: { view: 'counted', time: TIME, limit: 20 }
			},
			pins.length + 1
		)
	);
	return pins;
}

/** Answers as flo-api does: with a revision that grows, and 409 for an old one. */
export async function remember(page: Page, ...first: Investigation[]): Promise<Store> {
	const store: Store = { all: first, sent: [], faster: 0 };
	await page.route(/\/api\/v1\/investigations(\/\d+(\/pins)?)?(\?.*)?$/, async (route) => {
		const r = route.request();
		const url = new URL(r.url());
		const [, id, pins] = /\/investigations(?:\/(\d+)(\/pins)?)?$/.exec(url.pathname) ?? [];
		const at = store.all.findIndex((x) => String(x.id) === id);
		const old = store.all[at];
		if (r.method() === 'GET' && !id) {
			const open = url.searchParams.get('open');
			const find = (url.searchParams.get('find') ?? '').toLowerCase();
			const items = store.all
				.filter((x) => open === null || String(x.open) === open)
				.filter((x) => `${x.title} ${x.ticket} ${x.note}`.toLowerCase().includes(find));
			return route.fulfill({ json: { items, total: items.length } });
		}
		if (id && !old)
			return problem(404, 'not_found', 'There is no such investigation.', 'Look in the list.');
		if (r.method() === 'GET') return route.fulfill({ json: old });
		const body = r.postDataJSON() as unknown;
		store.sent.push({ method: r.method(), path: url.pathname.slice('/api/v1'.length), body });
		if (!old) {
			const made = investigation({
				ticket: '',
				note: '',
				...(body as Input),
				id: 201,
				revision: 1
			});
			store.all.unshift(made);
			return route.fulfill({ status: 201, json: made });
		}
		if (store.faster > 0) {
			store.faster--;
			old.revision++;
		}
		if (url.searchParams.get('revision') !== String(old.revision))
			return problem(
				409,
				'wrong_revision',
				'Someone changed this investigation while you worked on it.',
				'Open it again and repeat your change.'
			);
		if (r.method() === 'DELETE') {
			store.all.splice(at, 1);
			return route.fulfill({ status: 204 });
		}
		const now = { ...old, revision: old.revision + 1 };
		if (pins) {
			now.pins = [
				...old.pins,
				await answered(page, body as Schemas['PinInput'], old.pins.length + 1)
			];
		} else {
			const { keep_pins, ...words } = body as Input;
			Object.assign(now, { ticket: '', note: '' }, words);
			if (keep_pins)
				now.pins = keep_pins.map(
					(k) => ({ ...(old.pins.find((p) => p.id === k.id) as Pin), note: '', ...k }) as Pin
				);
		}
		store.all[at] = now;
		return route.fulfill({ status: pins ? 201 : 200, json: now });

		function problem(status: number, code: string, title: string, next: string): Promise<void> {
			return route.fulfill({
				status,
				contentType: 'application/problem+json',
				json: { code, status, title, next }
			});
		}
	});
	return store;
}
