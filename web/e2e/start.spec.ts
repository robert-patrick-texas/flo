import AxeBuilder from '@axe-core/playwright';
import { expect, test } from '@playwright/test';

for (const theme of ['light', 'dark', 'federal']) {
	test(`the first page shows the answer of the API, in ${theme}`, async ({ page }) => {
		await page.addInitScript((name) => localStorage.setItem('flo.theme', name), theme);
		await page.goto('/');
		await expect(page.getByText('143 of 144 routers report.')).toBeVisible();
		await expect(page.locator('html')).toHaveAttribute('data-theme', theme);
		expect((await new AxeBuilder({ page }).analyze()).violations).toEqual([]);
	});
}

test('a failed answer says what to do', async ({ page, context }) => {
	await context.addCookies([
		{ name: 'flo_mock', value: encodeURIComponent('state=failed'), url: 'http://127.0.0.1:8480' }
	]);
	await page.goto('/');
	await expect(page.getByRole('alert')).toContainText('Try again in a minute.');
});
