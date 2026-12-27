/** Senders, secrets, people, disabled objects and the ranking of the sources: what an admin sends to the API, exactly. */
import { expect, test, type Page } from '@playwright/test';
import type { components } from '../src/lib/api/schema.d.ts';
import { changes, sent } from './admin.ts';
import { accessible, live, open } from './open.ts';

type Schema = components['schemas'];
const dialog = (page: Page) => page.getByRole('dialog');

test('a sender is accepted with its site, and an ignored one stays dropped', async ({ page }) => {
	const accepted = sent(page, 'POST', '/senders/accept');
	const ignored = sent(page, 'POST', '/senders/ignore');
	await open(page, '/admin/routers');
	await page.getByRole('button', { name: 'Accept 192.0.2.77' }).click();
	const form = dialog(page);
	await form.getByLabel('Name').fill('s02-wan-r09');
	await form.getByLabel('Site').selectOption('102');
	await form.getByRole('button', { name: 'Accept' }).click();
	await expect(
		page.getByText('s02-wan-r09 is registered. Its flows count from now on.')
	).toBeVisible();
	expect(accepted[0]?.body).toEqual({ address: '192.0.2.77', name: 's02-wan-r09', site_id: 102 });
	await page.getByRole('button', { name: 'Ignore 192.0.2.77' }).click();
	await expect(page.getByText('192.0.2.77 is hidden. flo still drops it.')).toBeVisible();
	expect(ignored[0]?.body).toEqual({ address: '192.0.2.77', ignored: true });
});

test('a stored secret is never shown, and stays when nobody gives another one', async ({
	page
}) => {
	const bodies = sent(page, 'PUT', '/snmp-credentials/1');
	await changes<Schema['SnmpCredentialList']>(page, '/snmp-credentials?*', (list) => {
		for (const c of list.items)
			Object.assign(c, {
				id: 1,
				name: 'Routers',
				version: 'v3',
				level: 'authPriv',
				user_name: 'flo'
			});
	});
	await open(page, '/admin/snmp');
	await page.getByRole('button', { name: 'Change Routers' }).click();
	const form = dialog(page);
	const key = form.getByLabel('Key for signing');
	await expect(key).toHaveAttribute('type', 'password');
	await expect(key).toHaveValue('');
	await expect(key).toHaveAccessibleDescription('Without it the stored one stays.');
	await form.getByRole('button', { name: 'Check' }).click();
	await form.getByRole('button', { name: 'Save' }).click();
	await expect(page.getByText('Routers is saved.')).toBeVisible();
	expect(Object.keys(bodies[1]?.body as object).filter((k) => /secret|community/.test(k))).toEqual(
		[]
	);
});

test('a token shows its secret once', async ({ page }) => {
	await open(page, '/admin/tokens');
	await page.getByRole('button', { name: 'Make a token' }).click();
	await dialog(page).getByLabel('Name').fill('Backup script');
	await dialog(page).getByRole('button', { name: 'Make the token' }).click();
	const secret = page.getByRole('dialog', { name: /^The token of/ });
	await expect(secret.getByLabel('Token', { exact: true })).not.toHaveValue('');
	const value = await secret.getByLabel('Token', { exact: true }).inputValue();
	await accessible(page);
	await secret.getByRole('button', { name: 'I have it' }).click();
	await expect(secret).toHaveCount(0);
	expect(await page.content()).not.toContain(value);
});

test('a wall screen gets a token for one dashboard, and never more than read-only', async ({
	page
}) => {
	const bodies = sent(page, 'POST', '/tokens');
	await open(page, '/admin/tokens');
	await page.getByRole('button', { name: 'Make a token' }).click();
	const form = dialog(page);
	await form.getByLabel('Role').selectOption('admin');
	await form.getByLabel('For').selectOption('display');
	await form.getByLabel('Name').fill('Wall');
	await expect(form.getByLabel('Role')).toHaveCount(0);
	await expect(form.getByRole('button', { name: 'Make the token' })).toBeDisabled();
	await form.getByLabel('Dashboard').selectOption({ index: 1 });
	await form.getByRole('button', { name: 'Make the token' }).click();
	await expect(page.getByRole('dialog', { name: /^The token of/ })).toBeVisible();
	expect(bodies[0]?.body).toMatchObject({ kind: 'display', role: 'read-only', dashboard_id: 100 });
});

test('a new user gets a password in the next step', async ({ page }) => {
	const bodies = sent(page, 'PUT', '/accounts/100/password');
	await changes<Schema['Account']>(page, '/accounts', (a) => (a.id = 100));
	await open(page, '/admin/users');
	await page.getByRole('button', { name: 'Add a user' }).click();
	await dialog(page).getByLabel('Name', { exact: true }).fill('Example Person');
	await dialog(page).getByLabel('Sign-in name').fill('example-person');
	await dialog(page).getByRole('button', { name: 'Next: the password' }).click();
	const next = page.getByRole('dialog', { name: 'Set the password of Example Person' });
	await expect(next.getByRole('button', { name: 'Set the password' })).toBeDisabled();
	// The server knows how long it must be: it is an option.
	await page.route('**/api/v1/accounts/100/password', (route) =>
		route.fulfill({
			status: 422,
			contentType: 'application/problem+json',
			json: {
				code: 'invalid',
				status: 422,
				title: 'The new password is not strong enough.',
				next: 'Take several words.',
				fields: [{ field: 'password', message: 'A password has at least 20 characters.' }]
			}
		})
	);
	await next.getByLabel('New password').fill('too short');
	await next.getByRole('button', { name: 'Set the password' }).click();
	await expect(next.getByText('A password has at least 20 characters.')).toBeVisible();
	await page.unroute('**/api/v1/accounts/100/password');
	await next.getByLabel('New password').fill('a made-up long password');
	await next.getByRole('button', { name: 'Set the password' }).click();
	await expect(page.getByText('Example Person has a new password.')).toBeVisible();
	expect(bodies.at(-1)?.body).toEqual({ password: 'a made-up long password', must_change: true });
});

test('delete all shows the list first, and asks for a reason', async ({ page }) => {
	const bodies = sent(page, 'POST', '/disabled');
	await open(page, '/admin/disabled?kind=tag&older=30');
	await page.getByRole('button', { name: 'Delete all in this list' }).click();
	const form = dialog(page);
	await expect(form).toContainText(/would be deleted/);
	expect(bodies.map((b) => b.dry)).toEqual([true]);
	await form.getByRole('button', { name: /^Delete \d+$/ }).click();
	expect(bodies).toHaveLength(1);
	await form.getByLabel('Reason').fill('Yearly cleanup');
	await form.getByRole('button', { name: /^Delete \d+$/ }).click();
	await expect(form).toHaveCount(0);
	// It names what the list showed, so that nothing goes that someone disabled since.
	expect(bodies[1]).toMatchObject({
		dry: false,
		body: { action: 'delete', kind: 'tag', older_than_days: 30, reason: 'Yearly cleanup' }
	});
	expect(bodies[1]?.body).toHaveProperty('things.0.kind');
});

test('CSV stays first in the ranking, and the others move by keyboard', async ({ page }) => {
	const bodies = sent(page, 'PUT', '/source-ranking');
	await open(page, '/admin/sources');
	const list = page.getByRole('list', { name: 'Sources of address ranges' });
	await expect(list.getByRole('button', { name: 'Up: CSV' })).toHaveCount(0);
	// Playwright does not click what is aria-disabled. A person can.
	await list.getByRole('button', { name: 'Up: Palo Alto firewall' }).click({ force: true });
	await expect(page.getByRole('button', { name: 'See what it changes' })).toHaveCount(0);
	await list.getByRole('button', { name: 'Down: Palo Alto firewall' }).focus();
	await page.keyboard.press('Enter');
	await expect(list.getByRole('listitem')).toContainText(['CSV files', 'Infoblox', 'Palo Alto']);
	await page.getByRole('button', { name: 'See what it changes' }).click();
	await dialog(page).getByRole('button', { name: 'Check' }).click();
	expect(bodies[0]?.body).toMatchObject({ addresses: ['csv', 'infoblox', 'palo-alto'] });
	expect(bodies[0]?.dry).toBe(true);
});

test('a change names the revision that it began with, not the newest one', async ({ page }) => {
	const say = await live(page);
	let revision = 3;
	await page.route('**/api/v1/source-ranking*', async (route) => {
		if (route.request().method() !== 'GET') return route.continue();
		const response = await route.fetch();
		await route.fulfill({ response, json: { ...(await response.json()), revision } });
	});
	const asked: string[] = [];
	page.on('request', (r) => r.method() === 'PUT' && asked.push(r.url()));
	await open(page, '/admin/sources');
	await page.getByRole('button', { name: 'Down: Palo Alto firewall' }).click();
	revision = 4;
	const again = page.waitForResponse('**/api/v1/source-ranking');
	await say('settings');
	await again;
	await page.getByRole('button', { name: 'See what it changes' }).click();
	await dialog(page).getByRole('button', { name: 'Check' }).click();
	await expect(dialog(page).getByRole('button', { name: 'Save' })).toBeVisible();
	expect(new URL(asked[0] ?? '').searchParams.get('revision')).toBe('3');
});

test('a link to another tool is saved, and a half typed one can be taken back', async ({
	page
}) => {
	const bodies = sent(page, 'PUT', '/tool-links');
	await open(page, '/admin/settings?show=links');
	const field = page.getByLabel('A router in vakr');
	const before = await field.inputValue();
	const save = page.getByRole('button', { name: 'Save' });
	await expect(save).toBeDisabled();
	await field.fill('https://vakr.example.com/routers/{name}');
	await page.getByRole('button', { name: 'Cancel' }).click();
	await expect(field).toHaveValue(before);
	await field.fill('https://vakr.example.com/routers/{name}');
	await save.click();
	await expect(page.getByText('The links are saved.')).toBeVisible();
	expect(bodies[0]?.body).toMatchObject({ vakr_router: 'https://vakr.example.com/routers/{name}' });
});
