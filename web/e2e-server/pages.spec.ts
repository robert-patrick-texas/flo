/** Every page opens on a real flo, for each role, and no answer is an error. The tests against the mock API look at the details. */
import { expect, test } from '@playwright/test';
import { HOUR, settled, signIn, watch } from './open.ts';
import { admin, everybody } from './pages.ts';

for (const [role, name, pages] of [
	['read-only', 'reader', everybody],
	['operator', 'operator', everybody],
	['admin', 'jsmith', [...everybody, ...admin]]
] as const)
	test(`${role} opens every page`, async ({ page }) => {
		test.setTimeout(240_000);
		const wrong = watch(page);
		await signIn(page, '/explore?' + HOUR, name);
		for (const path of pages) {
			await page.goto(path + (path.includes('?') ? '&' : '?') + HOUR);
			await expect(page.getByRole('heading', { level: 1 }).first(), path).toBeVisible();
			await settled(page);
			expect(wrong, path).toEqual([]);
		}
	});
