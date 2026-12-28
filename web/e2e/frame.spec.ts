/** Signing in, the header, and what each role sees. */
import { expect, test, type Page } from '@playwright/test';
import { accessible, HOME, open, status } from './open.ts';

test('signing in leads to the page that was asked for', async ({ page, context }) => {
	await open(page, '/parts?is=site:114', { scene: 'state=signed-out' });
	await expect(page).toHaveURL(/\/login\?to=/);
	await accessible(page);
	await page.getByLabel('Name').fill('example-admin');
	await page.getByLabel('Password').fill('a made-up password');
	await context.clearCookies();
	await page.keyboard.press('Enter');
	await expect(page).toHaveURL(/\/parts\?is=site(:|%3A)114$/);
	await expect(page.getByRole('button', { name: /Site S14 .*, remove/ })).toBeVisible();
});

test('a wrong password is said, and what was typed stays', async ({ page }) => {
	await page.route('**/api/v1/session', (route) =>
		route.fulfill({
			status: 401,
			contentType: 'application/problem+json',
			body: JSON.stringify({
				code: 'not_signed_in',
				status: 401,
				title: 'The name or the password is wrong.',
				next: 'Try again.'
			})
		})
	);
	await open(page, '/login', { theme: 'dark' });
	await page.getByLabel('Name').fill('example-admin');
	await page.getByLabel('Password').fill('wrong');
	await page.getByRole('button', { name: 'Sign in' }).click();
	await expect(page.getByRole('alert')).toContainText('The name or the password is wrong.');
	await expect(page.getByLabel('Name')).toHaveValue('example-admin');
	await accessible(page);
});

test('a first password must be changed before anything else', async ({ page }) => {
	let must = true;
	await page.route('**/api/v1/session', async (route) => {
		const response = await route.fetch();
		await route.fulfill({ response, json: { ...(await response.json()), must_change: must } });
	});
	await open(page, '/parts');
	await expect(page.getByRole('heading', { name: 'Change your password' })).toBeVisible();
	await accessible(page);
	await page.getByLabel('Password now').fill('the old password');
	await page.getByLabel('New password', { exact: true }).fill('a new and longer password');
	await page.getByLabel('New password again').fill('another one entirely');
	await page.getByRole('button', { name: 'Change password' }).click();
	await expect(page.getByText('The two are not the same.')).toBeVisible();
	await page.getByLabel('New password again').fill('a new and longer password');
	must = false;
	await page.getByRole('button', { name: 'Change password' }).click();
	await expect(page.getByText('Your password is changed.')).toBeVisible();
	await expect(page).not.toHaveURL(/login/);
});

test('a session that ends leads to signing in', async ({ page, context }) => {
	await open(page, '/parts');
	await expect(page.getByRole('slider', { name: 'Traffic by application.' })).toBeVisible();
	await context.addCookies([
		{ name: 'flo_mock', value: encodeURIComponent('state=signed-out'), url: page.url() }
	]);
	await page.getByRole('button', { name: 'Inbound', exact: true }).click();
	await expect(page).toHaveURL(/\/login\?to=/);
	await expect(page.getByRole('banner')).toHaveCount(0);
});

test('menus open and close by keyboard, and links keep the selection', async ({ page }) => {
	await open(page, '/parts?is=site:114');
	const insight = page.getByRole('button', { name: 'Insight' });
	await insight.focus();
	await page.keyboard.press('Enter');
	await expect(page.getByRole('link', { name: 'Internet and cloud' })).toBeFocused();
	await page.keyboard.press('ArrowDown');
	const link = page.getByRole('link', { name: 'Relationships' });
	await expect(link).toBeFocused();
	await expect(link).toHaveAttribute('href', /^\/insight\/relationships\?is=site(:|%3A)114$/);
	await page.keyboard.press('Escape');
	await expect(link).toHaveCount(0);
	await expect(insight).toBeFocused();
	await insight.click();
	await page.locator('main').click({ position: { x: 5, y: 5 } });
	await expect(link).toHaveCount(0);
});

test('only admins have the link to Admin', async ({ page }) => {
	await open(page, '/parts', { scene: 'role=operator' });
	const nav = page.getByRole('navigation', { name: 'Pages' });
	await expect(nav.getByRole('link', { name: 'Data quality' })).toBeVisible();
	await expect(nav.getByRole('link', { name: 'Admin' })).toHaveCount(0);
	await page.goto('about:blank');
	await open(page, '/parts', { scene: 'role=admin' });
	await expect(nav.getByRole('link', { name: 'Admin' })).toBeVisible();
	await expect(page.getByRole('link', { name: '2 open alerts' })).toBeVisible();
});

test('on a phone every page is behind one button', async ({ page }) => {
	await open(page, '/parts', { width: 390 });
	await page.getByRole('button', { name: 'Pages' }).click();
	await expect(page.getByRole('link', { name: 'Capacity' })).toBeVisible();
	await accessible(page);
});

test('signing out forgets who was here', async ({ page }) => {
	await open(page, '/parts');
	await page.getByRole('button', { name: 'Account' }).click();
	await page.getByRole('button', { name: 'Sign out' }).click();
	await expect(page).toHaveURL(/\/login$/);
	await expect(page.getByRole('heading', { name: 'Sign in' })).toBeVisible();
});

const signedOut = { name: 'flo_mock', value: encodeURIComponent('state=signed-out'), url: HOME };
const chooseHost = async (page: Page): Promise<void> => {
	await open(page, '/parts');
	const box = page.getByRole('combobox', { name: 'Search' });
	await box.fill('address:192.0.2.77');
	await box.press('Enter');
	await expect(page).toHaveURL(/own=/);
	await expect(page.locator('[aria-busy="true"]')).toHaveCount(0);
};

test('signing out works after the session has ended', async ({ page, context }) => {
	await chooseHost(page);
	await context.addCookies([signedOut]);
	await page.getByRole('button', { name: 'Account' }).click();
	await page.getByRole('button', { name: 'Sign out' }).click();
	await expect(page).toHaveURL(/\/login$/);
	expect(await page.evaluate(() => sessionStorage.getItem('flo.own'))).toBeNull();
});

test('the next person does not get the addresses of the one before', async ({ page, context }) => {
	await chooseHost(page);
	await context.addCookies([signedOut]);
	await page.getByRole('button', { name: 'Inbound', exact: true }).click();
	await expect(page).toHaveURL(/\/login\?to=/);
	await context.addCookies([
		{ ...signedOut, value: encodeURIComponent('role=operator') } // another account
	]);
	await page.getByLabel('Name').fill('example-operator');
	await page.getByLabel('Password').fill('a made-up password');
	await page.keyboard.press('Enter');
	await expect(page.getByText('A part of this selection is not here')).toBeVisible();
	await expect(page.getByRole('button', { name: /192\.0\.2\.77/ })).toHaveCount(0);
});

test('an address to go to that is no address leads to the first page', async ({
	page,
	context
}) => {
	await open(page, '/login?to=//', { scene: 'state=signed-out' });
	await page.getByLabel('Name').fill('example-admin');
	await page.getByLabel('Password').fill('a made-up password');
	await context.clearCookies();
	await page.keyboard.press('Enter');
	await expect(page).not.toHaveURL(/login/);
});

test('a page that only listens notices that the session has ended', async ({ page, context }) => {
	await page.route('**/api/v1/live', async (route) => {
		await context.addCookies([signedOut]);
		await route.fulfill({ status: 401, json: {} });
	});
	await open(page, '/parts');
	await expect(page).toHaveURL(/\/login\?to=/);
});

test('a panel without numbers has no button for them', async ({ page }) => {
	await open(page, '/parts');
	const list = page.getByRole('region', { name: 'A list', exact: true });
	await expect(list.getByRole('table')).toBeVisible();
	await expect(list.getByRole('button', { name: /^Table/ })).toHaveCount(0);
	await list.getByRole('button', { name: 'Menu: A list' }).click();
	await expect(page.getByRole('button', { name: 'Copy as picture' })).toBeVisible();
	await expect(page.getByRole('button', { name: /CSV/ })).toHaveCount(0);
});

test('Change password and Cancel lead back to the page and its selection', async ({ page }) => {
	await open(page, '/parts?is=site:114&t=6h');
	await page.getByRole('button', { name: 'Account' }).click();
	await page.getByRole('link', { name: 'Change password' }).click();
	await page.getByRole('button', { name: 'Cancel' }).click();
	await expect(page).toHaveURL(/\/parts\?is=site(:|%3A)114&t=6h$/);
});

test('a suggestion takes the place of all the words of its name', async ({ page }) => {
	await page.route('**/api/v1/search/suggest', (route) =>
		route.fulfill({
			json: {
				items: [
					{
						text: 'label:"Field ops"',
						start: 6,
						ref: { kind: 'label', id: '1', name: 'Field ops' }
					}
				]
			}
		})
	);
	await open(page, '/parts');
	const box = page.getByRole('combobox', { name: 'Search' });
	await box.fill(' \u{1F600} S01 field op');
	await page.getByRole('option').click();
	await expect(box).toHaveValue('\u{1F600} S01 label:"Field ops"');
});

test('while the status does not come, the header does not say that no alert is open', async ({
	page
}) => {
	const bell = page.getByRole('banner').getByRole('link', { name: /alert/ });
	await open(page, '/quality', { scene: 'state=failed,only=getStatus' });
	await expect(bell).toHaveAccessibleName('The number of open alerts is not known');
	await expect(bell).toContainText('?');
	await accessible(page);
});

test('without an alert, the header says of whom that is known', async ({ page }) => {
	await status(page, { alerts_open: 0 });
	const bell = page.getByRole('banner').getByRole('link', { name: /alert/ });
	await open(page, '/quality');
	await expect(bell).toHaveAccessibleName('No open alerts');
	await open(page, '/quality', { scene: 'role=read-only' });
	await expect(bell).toHaveAccessibleName('No open alert to show here');
});

test('without a rule the bell is quiet: that is no fault of flo', async ({ page }) => {
	await status(page, { alerts_open: 0, alert_rules_on: 0 });
	await open(page, '/quality');
	const bell = page.getByRole('banner').getByRole('link', { name: /alert/i });
	await expect(bell).toHaveAccessibleName('No open alerts');
	await expect(bell).toHaveAttribute('title', 'Alerts');
	await expect(bell.locator('b')).toHaveCount(0);
});

for (const [alerts_checked_seconds, alerts_open, name, badge] of [
	[5 * 3600, 0, 'Alerts are not checked', '?'],
	[5 * 3600, 2, '2 open alerts. Alerts are not checked', '2']
] as const)
	test(`with ${alerts_open} alerts and the last look ${alerts_checked_seconds} s ago, the bell says "${name}"`, async ({
		page
	}) => {
		await status(page, { alerts_open, alerts_checked_seconds });
		await open(page, '/quality');
		const bell = page.getByRole('banner').getByRole('link', { name: /alert/i });
		await expect(bell).toHaveAccessibleName(name);
		await expect(bell.locator('b')).toHaveText(badge);
		await accessible(page);
	});
