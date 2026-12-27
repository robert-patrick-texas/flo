/** The alerts page: what is wrong, the rules, and where the messages go. */
import { expect, test, type Page } from '@playwright/test';
import type { components } from '../src/lib/api/schema.d.ts';
import { accessible, noSidewaysScroll, open } from './open.ts';

type Schema = components['schemas'];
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
const rule = (id: number, more: Partial<Schema['AlertRule']>): Schema['AlertRule'] => ({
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

/** Gives the page these alerts and rules, and keeps what it sends. */
async function network(page: Page, alerts = SOME, rules = [rule(101, {})]): Promise<unknown[]> {
	const sent: unknown[] = [];
	await page.route('**/api/v1/alerts?*', (route) => {
		const all = new URL(route.request().url()).searchParams.get('state') === 'all';
		const items = all ? [...alerts, ENDED] : alerts;
		return route.fulfill({ json: { items, total: items.length } });
	});
	await page.route(/\/api\/v1\/alert-rules(\/\d+)?(\?.*)?$/, async (route) => {
		const method = route.request().method();
		if (method === 'GET') return route.fulfill({ json: { items: rules, total: rules.length } });
		const response = await route.fetch();
		if (response.ok()) sent.push(method === 'DELETE' ? 'deleted' : route.request().postDataJSON());
		return route.fulfill({ response });
	});
	return sent;
}

for (const [theme, width] of [
	['light', 1440],
	['dark', 1440],
	['darkcb', 390],
	['military', 390],
	['federal', 1920]
] as const)
	test(`what is wrong now, in ${theme} at ${width}`, async ({ page }) => {
		await network(page);
		await open(page, '/alerts', { theme, width });
		await expect(page.getByRole('heading', { level: 1 })).toHaveText(
			'2 things are wrong now, 1 critical'
		);
		// The critical one comes first, also when it is not the newest.
		await expect(page.getByRole('article').first()).toContainText('Critical');
		await expect(page.getByRole('article').first()).toContainText('✓ Example Operator looks at it');
		await expect(page.getByRole('article').nth(1)).toContainText('since 09:53, 7 minutes');
		await noSidewaysScroll(page);
		await accessible(page);
		await page.screenshot({ path: `test-results/alerts-${theme}-${width}.png`, fullPage: true });
	});

test('the link opens the chart of the cause, and a name its page', async ({ page }) => {
	await network(page);
	await open(page, '/alerts?alert=81');
	const card = page.getByRole('article', { name: 'S14 main is 96% full, inbound' });
	await expect(card.getByRole('link', { name: 'Open the chart' })).toHaveAttribute(
		'href',
		/^\/explore\?is=circuit(:|%3A)814&dir=in&t=71m$/
	);
	await expect(card.getByRole('link', { name: 's14-wan-r01' })).toHaveAttribute(
		'href',
		'/routers/314'
	);
	// The address of a watched range stays out of the address of the page.
	const other = page.getByRole('article', { name: /threat range/ });
	expect(
		await other.getByRole('link', { name: 'Open the chart' }).getAttribute('href')
	).not.toContain('203.0.113');
	let seen = 0;
	await page.route('**/api/v1/alerts/81/seen', (route) => (seen++, route.fulfill({ status: 204 })));
	await card.getByRole('button', { name: 'I look at it' }).click();
	await expect.poll(() => seen).toBe(1);
});

test('nothing is wrong: the page says whether anybody looks', async ({ page }) => {
	await network(page, [], []);
	await open(page, '/alerts');
	await expect(page.getByRole('heading', { level: 1 })).toHaveText('Nothing is wrong now');
	await expect(page.getByText('No rule is on, so flo would not tell you')).toBeVisible();
	await accessible(page);
});

test('a rule that cannot be judged does not look like calm', async ({ page }) => {
	await network(page, [], [rule(101, { problem: 'The flow database does not answer.' })]);
	await open(page, '/alerts');
	await expect(page.getByText('One rule cannot be judged now: look under Rules.')).toBeVisible();
	await page.getByRole('button', { name: 'Rules' }).click();
	await expect(page.getByRole('region', { name: 'Rules', exact: true })).toContainText(
		'▲ The flow database does not answer.'
	);
	await accessible(page);
});

test('what was wrong, with its end', async ({ page }) => {
	await network(page);
	await open(page, '/alerts?view=earlier', { width: 390 });
	const row = page.getByRole('row', { name: /s02-wan-r01 is silent/ });
	await expect(row).toContainText('Ended');
	await expect(row).toContainText('60 minutes');
	await expect(page.getByRole('row', { name: /S14 main/ })).toContainText('still open');
	await noSidewaysScroll(page);
	await accessible(page);
});

test('an operator adds a rule about the selection, and a mistake stands at its field', async ({
	page
}) => {
	const sent = await network(page);
	await open(page, '/alerts?view=rules&is=site:114', { scene: 'role=operator' });
	await page.getByRole('button', { name: 'Add a rule' }).click();
	const form = page.getByRole('dialog', { name: 'Add a rule' });
	await expect(form.getByRole('button', { name: /Site S14.*remove/ })).toBeVisible();
	await form.getByLabel('Name').fill('S14 is busy');
	await form.getByLabel('Over, Mbps').fill('many');
	await form.getByRole('button', { name: 'Add the rule' }).click();
	await expect(form.getByText('is not a number')).toBeVisible();
	await accessible(page);
	await form.getByLabel('Over, Mbps').fill('500');
	await form.getByLabel('Which traffic').fill('app:backup');
	await page.screenshot({ path: 'test-results/alerts-form.png' });
	await form.getByRole('button', { name: 'Add the rule' }).click();
	await expect(form).toBeHidden();
	expect(sent).toEqual([
		{
			name: 'S14 is busy',
			kind: 'traffic',
			severity: 'warning',
			enabled: true,
			content: {
				focus: {
					time: { last: '1h' },
					direction: 'both',
					selection: [{ field: 'site', op: 'is', values: ['114'] }],
					search: 'app:backup'
				},
				measure: 'bits_per_second',
				over: 5e8,
				for_minutes: 5
			}
		}
	]);
});

test('each kind of rule has its own fields', async ({ page }) => {
	const sent = await network(page);
	await open(page, '/alerts?view=rules', { width: 390 });
	await page.getByRole('button', { name: 'Add a rule' }).click();
	const form = page.getByRole('dialog', { name: 'Add a rule' });
	for (const kind of ['router', 'circuit', 'traffic', 'unusual', 'contact', 'fan-out']) {
		await form.getByLabel('Kind').selectOption(kind);
		await accessible(page);
	}
	await form.getByLabel('Kind').selectOption('circuit');
	await form.getByRole('button', { name: 'Chosen' }).click();
	await form.getByRole('group', { name: 'Circuits' }).first().getByRole('checkbox').first().check();
	await form.getByLabel('Name').fill('Main circuits');
	await form.getByRole('button', { name: 'Add the rule' }).click();
	await expect(form).toBeHidden();
	expect((sent[0] as Schema['AlertRuleInput']).content.circuits).toHaveLength(1);
});

test('a switch turns a rule off, and an admin deletes it in two steps', async ({ page }) => {
	const sent = await network(page);
	await open(page, '/alerts?view=rules');
	await page.screenshot({ path: 'test-results/alerts-rules.png', fullPage: true });
	await page.getByRole('switch', { name: 'Circuit nearly full' }).click();
	await expect.poll(() => sent.length).toBe(1);
	expect(sent[0]).toMatchObject({ enabled: false, content: { percent: 90, circuits: [801] } });
	await page.getByRole('button', { name: /^Circuit nearly full ?, change$/ }).click();
	const form = page.getByRole('dialog', { name: 'Change a rule' });
	await expect(form.getByRole('button', { name: /remove$/ })).not.toContainText('number');
	await form.getByRole('button', { name: 'Delete' }).click();
	await form.getByRole('button', { name: 'Yes, delete it for good' }).click();
	await expect.poll(() => sent.at(-1)).toBe('deleted');
});

test('a reader looks, and changes nothing', async ({ page }) => {
	await network(page);
	await open(page, '/alerts?view=messages', { scene: 'role=read-only' });
	await expect(page.getByRole('article')).toHaveCount(2);
	await expect(page.getByRole('button', { name: 'I look at it' })).toHaveCount(0);
	await expect(page.getByRole('button', { name: 'Messages' })).toHaveCount(0);
	await page.getByRole('button', { name: 'Rules' }).click();
	await expect(page.getByRole('switch')).toHaveAttribute('aria-disabled', 'true');
	await expect(page.getByRole('button', { name: 'Add a rule' })).toHaveCount(0);
	await accessible(page);
});

test('an admin turns the webhook on, and sends a test', async ({ page }) => {
	const sent: unknown[] = [];
	await page.route('**/api/v1/alert-channels?*', async (route) => {
		sent.push(route.request().postDataJSON());
		await route.fallback();
	});
	await open(page, '/alerts?view=messages');
	await page.getByRole('checkbox', { name: 'Send to a webhook' }).check();
	await expect(page.getByRole('button', { name: 'Send a test' })).toHaveAttribute(
		'aria-disabled',
		'true'
	);
	await page
		.getByRole('group', { name: 'Webhook' })
		.getByLabel('Address')
		.fill('https://chat.example.com/made-up');
	await accessible(page);
	await page.screenshot({ path: 'test-results/alerts-messages.png', fullPage: true });
	await page.getByRole('button', { name: 'Save' }).click();
	await expect(page.getByText('It is saved.')).toBeVisible();
	expect(sent).toEqual([
		expect.objectContaining({
			webhook_enabled: true,
			webhook_url: 'https://chat.example.com/made-up'
		})
	]);
	expect(sent[0]).not.toHaveProperty('webhook_secret');
});

for (const state of ['failed', 'empty', 'slow'])
	test(`the page with the answer ${state}`, async ({ page }) => {
		await open(page, '/alerts', { scene: `state=${state},only=listAlerts` });
		if (state === 'failed')
			await expect(page.getByRole('alert')).toContainText('The flow database does not answer.');
		else if (state === 'empty')
			await expect(page.getByRole('heading', { level: 1 })).toHaveText('Nothing is wrong now');
		else await expect(page.getByRole('article')).toHaveCount(1, { timeout: 8000 });
		await accessible(page);
	});
