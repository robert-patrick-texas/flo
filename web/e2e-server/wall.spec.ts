/** A wall screen on a real flo: an admin makes its token, and a browser without a person connects with it. */
import { expect, test } from '@playwright/test';
import type { components } from '../src/lib/api/schema.d.ts';
import { HOUR, signIn, watch } from './open.ts';

type Schema = components['schemas'];

test('a screen connects with its token, and draws every page of its dashboard', async ({
	page
}) => {
	test.setTimeout(240_000);
	await page.setViewportSize({ width: 1920, height: 1080 });
	await signIn(page, '/dashboards');
	const { id, secret } = await page.evaluate(async () => {
		const get = async (path: string): Promise<unknown> => (await fetch('/api/v1' + path)).json();
		const me = (await get('/session')) as Schema['Me'];
		const { items } = (await get('/dashboards?limit=1000')) as Schema['DashboardList'];
		const board = items.find((d) => d.key === 'network-today');
		const made = await fetch('/api/v1/tokens', {
			method: 'POST',
			headers: { 'Content-Type': 'application/json', 'X-CSRF-Token': me.csrf_token },
			body: JSON.stringify({
				kind: 'display',
				name: 'Wall',
				role: 'read-only',
				days: 1,
				dashboard_id: board?.id
			})
		});
		return { id: board?.id, secret: ((await made.json()) as Schema['NewToken']).secret };
	});
	await page.context().clearCookies();
	await page.goto('/wall');
	await page.getByLabel('Token').fill(secret);
	const { wrong, quiet } = watch(page);
	await page.getByRole('button', { name: 'Connect' }).click();
	await expect(page).toHaveURL(new RegExp(`/wall/${id}`));
	await page.goto(`/wall/${id}?${HOUR}&open=1`);
	const names = page.getByRole('list', { name: 'Pages of this screen' }).locator('li');
	await expect(names.first()).toHaveAttribute('aria-current', 'page');
	await page.keyboard.press(' ');
	await expect(page.getByRole('heading', { level: 2 }).first()).toContainText('of traffic is');
	const count = await names.count();
	for (let i = 0; i < count; i++) {
		await expect(names.nth(i)).toHaveAttribute('aria-current', 'page');
		await quiet();
		// The routes of Capacity are not built yet. Take this line out when they are.
		expect(wrong.filter((w) => !/^501 POST \S+\/capacity\/circuits:/.test(w))).toEqual([]);
		if (i === 1) await expect(page.locator('.every ol li').first()).toBeVisible();
		await page.screenshot({ path: `test-results/server-wall/${i}.png` });
		await page.keyboard.press('ArrowRight');
	}
});
