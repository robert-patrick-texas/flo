/** Every shared part in every theme and at three widths, with axe. */
import { expect, test } from '@playwright/test';
import { accessible, noSidewaysScroll, open } from './open.ts';

const THEMES = [
	'light',
	'dark',
	'lightcb',
	'darkcb',
	'america',
	'energy',
	'federal',
	'military',
	'texas'
];
const cases = [
	...THEMES.map((theme) => ({ theme, width: 1440 })),
	...['light', 'dark', 'federal'].flatMap((theme) => [390, 768].map((width) => ({ theme, width })))
];

for (const { theme, width } of cases)
	test(`every part in ${theme} at ${width}`, async ({ page }) => {
		await open(page, '/parts', { theme, width });
		await expect(page.locator('html')).toHaveAttribute('data-theme', theme);
		await expect(page.getByRole('slider', { name: 'Traffic by application.' })).toBeVisible();
		await expect(page.getByRole('region', { name: 'A list' }).getByRole('table')).toBeVisible();
		await expect(page.getByRole('status', { name: '' }).filter({ hasText: 'Loading' })).toHaveCount(
			0
		);
		await noSidewaysScroll(page);
		await accessible(page);
	});

for (const [width, name] of [
	[320, 'desk at four times its size'],
	[1100, 'small desk'],
	[1280, 'desk'],
	[1920, 'large desk']
] as const)
	test(`nothing is wider than a ${name}`, async ({ page }) => {
		await open(page, '/parts', { width });
		await expect(page.getByRole('slider', { name: 'Traffic by application.' })).toBeVisible();
		await noSidewaysScroll(page);
	});

test('a menu stays inside a phone', async ({ page }) => {
	await open(page, '/parts', { width: 390 });
	await page.getByRole('button', { name: 'Narrow' }).click();
	for (const name of ['Organization', 'Router', 'Started by anyone', 'Share']) {
		await page.getByRole('button', { name, exact: true }).click();
		const box = await page.locator('.pop > .t-popup').boundingBox();
		expect(box?.x).toBeGreaterThanOrEqual(0);
		expect((box?.x ?? 0) + (box?.width ?? 0)).toBeLessThanOrEqual(390);
		await noSidewaysScroll(page);
		await page.keyboard.press('Escape');
	}
});

test('Match system on a dark device has the dark colors and the font', async ({ page }) => {
	await page.emulateMedia({ colorScheme: 'dark' });
	await open(page, '/parts');
	await expect(page.locator('html')).not.toHaveAttribute('data-theme');
	const style = await page.evaluate(() => {
		const s = getComputedStyle(document.body);
		return [s.getPropertyValue('--app-1').trim(), s.fontFamily.split(',')[0]];
	});
	expect(style).toEqual(['#4a90f0', 'Overpass']);
	expect(await page.evaluate(() => document.fonts.check('14px Overpass'))).toBe(true);
});

test('a finger finds everything: rows and controls are 40 high', async ({ browser }) => {
	const context = await browser.newContext({ hasTouch: true, isMobile: true });
	const page = await context.newPage();
	await open(page, '/parts', { width: 390 });
	await expect(page.getByRole('slider', { name: 'Traffic by application.' })).toBeVisible();
	const low = await page.evaluate(() =>
		[...document.querySelectorAll('main button, section button, header button')]
			.filter((b) => b.getClientRects().length > 0 && b.getBoundingClientRect().height < 39.5)
			.map((b) => `${b.className} ${b.textContent}`)
	);
	expect(low).toEqual([]);
	await context.close();
});

test('no motion where the system asks for none', async ({ page }) => {
	await page.emulateMedia({ reducedMotion: 'reduce' });
	await open(page, '/parts');
	const bar = page.locator('.bars i').first();
	await expect(bar).toBeVisible();
	expect(await bar.evaluate((e) => getComputedStyle(e).transitionDuration)).toBe('0s');
});

test('what is not chosen steps back, and its words can still be read', async ({ page }) => {
	for (const theme of ['light', 'dark', 'military']) {
		await open(page, '/parts?is=app:104&is=near.site:101&is=initiator:near', { theme });
		await expect(page.locator('path.band.off').first()).toBeVisible();
		await accessible(page);
	}
});
