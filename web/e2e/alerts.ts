/** Alerts and rules for the tests of their page: the mock API has only one of each. */
import type { Page } from '@playwright/test';
import type { components } from '../src/lib/api/schema.d.ts';
import { untilTheEnd } from './open.ts';

export type Schema = components['schemas'];
const at = (minutes: number): string =>
	new Date(Date.parse('2026-12-26T15:00:00Z') - minutes * 60_000).toISOString();

const alert = (id: number, more: Partial<Schema['Alert']>): Schema['Alert'] => ({
	id,
	rule: { kind: 'alert_rule', id: '101', name: 'Circuit nearly full' },
	kind: 'circuit',
	severity: 'warning',
	state: 'open',
	title: 'S14 main is 96% full, inbound',
	why: '963 Mbps of 1 Gbps for 7 minutes. Backup is the largest part, with 61%.',
	about: [
		{ kind: 'circuit', id: '814', name: 'S14 main' },
		{ kind: 'router', id: '314', name: 's14-wan-r01' },
		{ kind: 'site', id: '114', name: 'S14' }
	],
	focus: {
		selection: [{ field: 'circuit', values: ['814'] }],
		direction: 'in',
		time: { from: at(70) }
	},
	page: '/explore',
	opened_at: at(7),
	last_at: at(0),
	value: 963e6,
	limit: 900e6,
	restricted: false,
	...more
});
const SOME = [
	alert(81, {}),
	alert(82, {
		kind: 'contact',
		severity: 'critical',
		title: 'Contact with the threat range 203.0.113.200/32',
		why: '15 MB went to it and 0 bytes came from it since 14:10. It is on the list because: ticket-1234.',
		about: [{ kind: 'range', id: '203.0.113.200/32', name: '203.0.113.200/32' }],
		focus: {
			selection: [{ field: 'address', values: ['203.0.113.200/32'] }],
			time: { from: at(120) }
		},
		opened_at: at(50),
		restricted: true,
		value: 15e6,
		limit: undefined,
		seen_by: 'Example Operator',
		seen_at: at(20)
	})
];
const ENDED = alert(80, {
	state: 'closed',
	title: 's02-wan-r01 is silent',
	kind: 'router',
	opened_at: at(3000),
	closed_at: at(2940),
	page: '/routers/302',
	focus: {
		selection: [{ field: 'router', values: ['302'] }],
		time: { from: at(3060), to: at(2940) }
	}
});
export const rule = (id: number, more: Partial<Schema['AlertRule']>): Schema['AlertRule'] => ({
	id,
	name: 'Circuit nearly full',
	kind: 'circuit',
	severity: 'warning',
	content: { percent: 90, for_minutes: 5, circuits: [801] },
	enabled: true,
	created_at: at(9000),
	updated_at: at(9000),
	revision: 3,
	in_words: 'When the chosen circuit is over 90% of its rate for 5 minutes',
	restricted: false,
	open: 1,
	opened_week: 4,
	...more
});

/** Gives the page these alerts and rules, and keeps what it sends. warnings: what flo says of a rule before it is saved. */
export async function network(
	page: Page,
	alerts = SOME,
	rules = [rule(101, {})],
	warnings: string[] = []
): Promise<unknown[]> {
	const sent: unknown[] = [];
	await page.route('**/api/v1/alerts?*', (route) => {
		const all = new URL(route.request().url()).searchParams.get('state') === 'all';
		const items = all ? [...alerts, ENDED] : alerts;
		return route.fulfill({ json: { items, total: items.length } });
	});
	await page.route(
		/\/api\/v1\/alert-rules(\/\d+)?(\?.*)?$/,
		untilTheEnd(async (route) => {
			const method = route.request().method();
			if (method === 'GET') return route.fulfill({ json: { items: rules, total: rules.length } });
			if (route.request().url().includes('dry_run=true'))
				return route.fulfill({
					status: 202,
					json: { summary: 'It will be saved.', warnings, used_by: [] }
				});
			const response = await route.fetch();
			if (response.ok())
				sent.push(method === 'DELETE' ? 'deleted' : route.request().postDataJSON());
			return route.fulfill({ response });
		})
	);
	return sent;
}
