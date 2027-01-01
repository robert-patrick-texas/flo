/** The tip of a button with an icon, and of the head of a column: by pointer, by keyboard, and none for a finger. */
import { expect, test, type Page } from '@playwright/test';
import { capacity } from './capacity.ts';
import { accessible, block, open } from './open.ts';

const TITLE = 'Circuits against their rate';
const tip = (page: Page) => page.getByRole('tooltip');
const list = (page: Page) => block(page, TITLE);
const table = (page: Page) => list(page).getByRole('button', { name: `Table: ${TITLE}` });
const start = async (page: Page, width = 1440): Promise<void> => {
	await capacity(page);
	await open(page, '/insight/capacity', { width });
	await expect(list(page).locator('tbody tr').first()).toBeVisible();
};

test('the pointer rests on a button for half a second', async ({ page }) => {
	await start(page);
	const waited = page.evaluate(
		() =>
			new Promise<number>((done) => {
				let came = 0;
				document.addEventListener('pointerover', () => (came ||= performance.now()));
				document
					.querySelector('[role=tooltip]')
					?.addEventListener('toggle', () => done(performance.now() - came));
			})
	);
	await table(page).hover();
	await expect(tip(page)).toHaveText('The numbers behind this panel');
	// The clock of the tests looks at the true time each 100 ms, so a timer can come that much early.
	expect(await waited).toBeGreaterThan(390);
	await expect(table(page)).toHaveAccessibleDescription('The numbers behind this panel');
	await accessible(page);
	// The pointer can go to the tip, and Escape closes it.
	await tip(page).hover();
	await expect(tip(page)).toBeVisible();
	await page.keyboard.press('Escape');
	await expect(tip(page)).toBeHidden();
	await expect(table(page)).toHaveAccessibleDescription('');
	// A click says what a person wants. The tip does not lie over what opens.
	const menu = list(page).getByRole('button', { name: `Menu: ${TITLE}` });
	await menu.hover();
	await expect(tip(page)).toHaveText(/^Picture, file/);
	await menu.click();
	await expect(tip(page)).toBeHidden();
	await expect(list(page).getByRole('button', { name: 'Copy as picture' })).toBeVisible();
});

test('the Tab key brings the tip of the head of a column at once', async ({ page }) => {
	await start(page);
	const heads = list(page).getByRole('columnheader').getByRole('button');
	await heads.filter({ hasText: 'Business hours' }).focus();
	await expect(tip(page)).toBeHidden();
	await page.keyboard.press('Tab');
	const over = heads.filter({ hasText: 'Over 80%' });
	await expect(over).toBeFocused();
	await expect(tip(page)).toHaveText('How long the circuit was over 80% of its rate');
	await expect(over).toHaveAccessibleDescription('How long the circuit was over 80% of its rate');
	await page.keyboard.press('Tab');
	await expect(tip(page)).not.toHaveText(/over 80%/);
});

test('a head that sorts nothing has a tip too, by pointer and by the Tab key', async ({ page }) => {
	await open(page, '/explore/conversations');
	const head = page.getByRole('columnheader', { name: 'Started' });
	await head.hover();
	await expect(tip(page)).toHaveText('Which end began the conversation');
	await page.mouse.move(1, 400);
	await expect(tip(page)).toBeHidden();
	await head.focus();
	await page.keyboard.press('Shift+Tab');
	await page.keyboard.press('Tab');
	await expect(head).toBeFocused();
	await expect(tip(page)).toHaveText('Which end began the conversation');
	await accessible(page);
});

test('Escape closes the tip, and the window below it stays', async ({ page }) => {
	await open(page, '/admin/users');
	await page.getByRole('button', { name: 'Add a user' }).click();
	const form = page.getByRole('dialog', { name: 'Add a user' });
	const close = form.getByRole('button', { name: 'Close' });
	await close.focus();
	await page.keyboard.press('Shift+Tab');
	await page.keyboard.press('Tab');
	await expect(close).toBeFocused();
	await expect(tip(page)).toHaveText('Close');
	await page.keyboard.press('Escape');
	await expect(tip(page)).toBeHidden();
	await expect(form).toBeVisible();
	await page.keyboard.press('Escape');
	await expect(form).toHaveCount(0);
});

for (const width of [390, 1440])
	test(`a tip never covers its button and stays in the window at ${width}`, async ({ page }) => {
		await start(page, width);
		const bar = page.getByRole('banner').getByRole('button');
		const menus = page.getByRole('button', { name: /^Menu: / });
		const [help, last] = [bar.filter({ hasText: 'Help' }), bar.filter({ hasText: 'Account' })];
		for (const el of [help, last, table(page), menus.first(), menus.last()]) {
			await el.scrollIntoViewIfNeeded();
			await page.mouse.move(1, 400);
			await el.hover();
			await expect(tip(page)).toBeVisible();
			const [its, box] = [await el.boundingBox(), await tip(page).boundingBox()];
			if (!its || !box) throw new Error('nothing is drawn');
			expect(box.x).toBeGreaterThanOrEqual(0);
			expect(box.x + box.width).toBeLessThanOrEqual(width);
			expect(box.y).toBeGreaterThanOrEqual(0);
			expect(box.y + box.height).toBeLessThanOrEqual(900);
			const apart = box.y >= its.y + its.height - 0.5 || box.y + box.height <= its.y + 0.5;
			expect(apart, 'the tip lies over its button').toBe(true);
		}
	});

test.describe('with a finger', () => {
	test.use({ hasTouch: true, isMobile: true, viewport: { width: 390, height: 844 } });
	test('there is no tip', async ({ page }) => {
		await start(page, 390);
		await table(page).tap();
		await expect(table(page)).toHaveAttribute('aria-pressed', 'true');
		// Longer than the pointer has to rest.
		await page.waitForTimeout(700);
		await expect(tip(page)).toBeHidden();
	});
});
