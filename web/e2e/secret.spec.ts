/** The sign-in is in the storage of the browser, and flo sets no cookie. */
import { expect, test } from '@playwright/test';
import { open } from './open.ts';

const NOBODY = {
	code: 'not_signed_in',
	status: 401,
	title: 'You are not signed in.',
	next: 'Sign in.'
};

test('signing in keeps a secret, each request sends it, and signing out takes it away in every tab', async ({
	page,
	context
}) => {
	// As flo-api: who sends the secret is signed in. The mock itself knows no sign-in.
	const without: string[] = [];
	await context.route('**/api/v1/**', async (route) => {
		const request = route.request();
		const path = new URL(request.url()).pathname.slice('/api/v1'.length);
		const free = path === '/version' || (path === '/session' && request.method() === 'POST');
		if (free || request.headers()['authorization'] === 'Bearer made-up-secret')
			return route.continue();
		if (path !== '/session') without.push(path);
		await route.fulfill({ status: 401, json: NOBODY });
	});
	await open(page, '/quality');
	await expect(page).toHaveURL(/\/login\?to=%2Fquality/);
	const other = await context.newPage();
	await open(other, '/labels');
	await expect(other).toHaveURL(/\/login\?to=%2Flabels/);

	await page.getByLabel('Name').fill('example-admin');
	await page.getByLabel('Password').fill('a made-up password');
	await page.getByRole('button', { name: 'Sign in' }).click();
	await expect(page).toHaveURL(/\/quality/);
	without.length = 0; // the page for signing in asks a little too, as nobody
	await expect(page.getByRole('heading', { level: 1 })).toBeVisible();
	await expect(other).toHaveURL(/\/labels/);
	await expect(other.getByRole('heading', { level: 1 })).toBeVisible();
	expect(await page.evaluate(() => localStorage.getItem('flo.session'))).toBe('made-up-secret');
	expect(await context.cookies()).toEqual([]);

	await page.reload();
	await expect(page.getByRole('heading', { level: 1 })).toBeVisible();
	expect(without).toEqual([]);

	await page.getByRole('button', { name: 'Account' }).click();
	await page.getByRole('button', { name: 'Sign out' }).click();
	await expect(page).toHaveURL(/\/login$/);
	expect(await page.evaluate(() => localStorage.getItem('flo.session'))).toBeNull();
	await expect(other).toHaveURL(/\/login\?to=%2Flabels/);
	expect(await context.cookies()).toEqual([]);
});
