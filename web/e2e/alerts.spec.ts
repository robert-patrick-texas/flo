/** The alerts page: what is wrong, what was, and where the messages go. */
import { expect, test } from '@playwright/test';
import { network, rule } from './alerts.ts';
import { accessible, noSidewaysScroll, open, status } from './open.ts';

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

for (const role of ['admin', 'read-only'])
	test(`without a rule that is on, the page says so to ${role}`, async ({ page }) => {
		await network(page, [], []);
		await status(page, { alerts_open: 0, alert_rules_on: 0 });
		await open(page, '/alerts', { scene: `role=${role}` });
		await expect(page.getByRole('heading', { level: 1 })).toHaveText('No alert rule is on');
		await expect(page.getByText('No rule is on, so flo would not tell you')).toBeVisible();
		await accessible(page);
		await page.screenshot({ path: `test-results/alerts-no-rule-${role}.png` });
	});

test('the first rule is on, and the status is from before', async ({ page }) => {
	await network(page, [], [rule(101, {})]);
	await status(page, { alerts_open: 0, alert_rules_on: 0 });
	await open(page, '/alerts');
	await expect(page.getByText('1 rule is on, and flo looks each minute.')).toBeVisible();
	await expect(page.getByRole('heading', { level: 1 })).toHaveText('Nothing is wrong now');
});

test('a rule that cannot be judged does not look like calm', async ({ page }) => {
	await network(page, [], [rule(101, { problem: 'The flow database does not answer.' })]);
	await open(page, '/alerts');
	await expect(page.getByText('One rule cannot be judged now: look under Rules.')).toBeVisible();
	await expect(page.getByRole('heading', { level: 1 })).toHaveText('No alert is open');
	await expect(page.getByText('flo cannot judge any rule now')).toBeVisible();
	await expect(page.getByText('Every rule was looked at')).toHaveCount(0);
	await expect(page.getByText('flo looks each minute')).toHaveCount(0);
	await page.getByRole('button', { name: 'Rules' }).click();
	await expect(page.getByRole('region', { name: 'Rules', exact: true })).toContainText(
		'▲ The flow database does not answer.'
	);
	await accessible(page);
});

for (const role of ['admin', 'read-only'])
	test(`while nobody looks at the rules, the page says so to ${role}`, async ({ page }) => {
		await network(page, [], [rule(101, { problem: 'flo judged this rule last 5 hours ago.' })]);
		await status(page, { alerts_checked_seconds: 5 * 3600 });
		await open(page, '/alerts', { scene: `role=${role}` });
		await expect(page.getByRole('heading', { level: 1 })).toHaveText('Alerts are not checked');
		await expect(page.getByText('flo cannot judge any rule now')).toBeVisible();
		await accessible(page);
	});

test('what was wrong, with its end', async ({ page }) => {
	await network(page);
	await open(page, '/alerts?view=earlier', { width: 390 });
	const row = page.getByRole('row', { name: /s02-wan-r01 is silent/ });
	await expect(row).toContainText('Ended');
	await expect(row.getByRole('cell', { name: '1 hour', exact: true })).toBeVisible();
	await expect(page.getByRole('row', { name: /S14 main/ })).toContainText('still open');
	await noSidewaysScroll(page);
	await accessible(page);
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

test('a reader without an alert is not told that nothing is wrong', async ({ page }) => {
	await network(page, []);
	await page.route('**/api/v1/alerts?*', (route) =>
		route.fulfill({ json: { items: [], total: 0 } })
	);
	await open(page, '/alerts', { scene: 'role=read-only' });
	await expect(page.getByRole('heading', { level: 1 })).toHaveText('No open alert to show here');
	await expect(page.getByRole('main')).toContainText(
		'Some alerts are for operators and admins only.'
	);
	await page.getByRole('button', { name: 'Earlier' }).click();
	await expect(page.getByRole('main')).toContainText('No alert to show from this period.');
});

test('an admin turns the webhook on, and its address is sent once', async ({ page }) => {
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
	await page.getByLabel('Messages an hour, at most').fill('1,000');
	await page.getByRole('button', { name: 'Save' }).click();
	await expect(page.getByText('It is saved.')).toBeVisible();
	expect(sent).toEqual([
		expect.objectContaining({
			webhook_enabled: true,
			per_hour: 1000,
			webhook_url: 'https://chat.example.com/made-up'
		})
	]);
	expect(sent[0]).not.toHaveProperty('webhook_secret');
});

test('a test message goes out, and the page says why one did not', async ({ page }) => {
	await page.route('**/api/v1/alert-channels', (route) =>
		route.fulfill({
			json: {
				webhook_enabled: true,
				webhook_host: 'chat.example.com',
				syslog_enabled: false,
				per_hour: 60,
				revision: 3,
				last_error: 'the webhook answered 500 and not 200'
			}
		})
	);
	await open(page, '/alerts?view=messages');
	await expect(
		page.getByText('The last message did not arrive: the webhook answered 500')
	).toBeVisible();
	const send = page.getByRole('button', { name: 'Send a test' });
	await send.click();
	await expect(page.getByText('The test message left flo.')).toBeVisible();
	await page.route('**/api/v1/alert-channels/test', (route) =>
		route.fulfill({
			status: 422,
			contentType: 'application/problem+json',
			json: {
				code: 'not_possible',
				status: 422,
				title: 'The test message did not arrive.',
				next: 'The webhook answered 403.'
			}
		})
	);
	await send.click();
	await expect(page.getByRole('alert')).toContainText('The webhook answered 403.');
	await accessible(page);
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
