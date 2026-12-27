/** Every page opens on a real flo, for each role, and no answer is an error. The tests against the mock API look at the details. */
import { expect, test } from '@playwright/test';
import type { components } from '../src/lib/api/schema.d.ts';
import { HOUR, signIn, watch } from './open.ts';
import { admin, everybody } from './pages.ts';

type Schema = components['schemas'];

for (const [role, name, pages] of [
	['read-only', 'reader', everybody],
	['operator', 'operator', everybody],
	['admin', 'jsmith', [...everybody, ...admin]]
] as const)
	test(`${role} opens every page`, async ({ page }) => {
		test.setTimeout(240_000);
		const { wrong, quiet } = watch(page);
		await signIn(page, '/explore?' + HOUR, name);
		for (const path of pages) {
			await page.goto(path + (path.includes('?') ? '&' : '?') + HOUR);
			await expect(page.getByRole('heading', { level: 1 }).first(), path).toBeVisible();
			await quiet();
			await expect(page, path).not.toHaveURL(/\/login/);
			expect(wrong, path).toEqual([]);
		}
	});

test('the page for tests and builders is not in the package', async ({ page }) => {
	await signIn(page, '/parts', 'reader');
	await expect(page.getByRole('heading', { name: 'There is no such page' })).toBeVisible();
});

test('every built-in dashboard draws each of its panels', async ({ page }) => {
	test.setTimeout(240_000);
	const { wrong, quiet } = watch(page);
	await signIn(page, '/dashboards', 'reader');
	const { items } = await page.evaluate(
		async () =>
			(await (await fetch('/api/v1/dashboards?limit=1000')).json()) as Schema['DashboardList']
	);
	const shipped = items.filter((d) => d.builtin);
	expect(shipped.length).toBeGreaterThan(0);
	for (const d of shipped) {
		await page.goto(`/dashboards/${d.id}?${HOUR}`);
		await expect(page.getByRole('heading', { level: 1 }), d.name).toContainText(d.name);
		await quiet();
		// The routes of Capacity are not built yet. Take this line out when they are.
		expect(
			wrong.filter((w) => !/^501 POST \S+\/capacity\/circuits:/.test(w)),
			d.name
		).toEqual([]);
		await expect(page.getByRole('region').first(), d.name).toBeVisible();
	}
});
