/** What the header says of the page and of the network: the help, and the demo. The ? of a panel is here too. */
import { expect, test, type Page } from '@playwright/test';
import { capacity } from './capacity.ts';
import { accessible, block, live, noSidewaysScroll, open, panel } from './open.ts';

const VERSION = { version: '0.0.0', commit: 'made-up', time_zone: 'America/New_York' };
const demo = (page: Page, shown: () => boolean) =>
	page.route('**/api/v1/version', (r) => r.fulfill({ json: { ...VERSION, demo: shown() } }));

const button = (page: Page) => page.getByRole('button', { name: 'Help', exact: true });
const help = (page: Page) => page.getByRole('dialog', { name: /^Help: / });

for (const [path, title, width, theme] of [
	['/explore', 'Explore', 1440, 'dark'],
	['/explore/compare', 'Compare', 1100, 'light'],
	['/quality', 'Data quality', 390, 'midnight'],
	['/admin/routers', 'Routers', 1920, 'light']
] as const)
	test(`the help of ${path} at ${width}`, async ({ page }) => {
		await open(page, path, { width, theme });
		await button(page).click();
		await expect(help(page)).toHaveAccessibleName(`Help: ${title}`);
		await expect(help(page).getByRole('button', { name: 'Close' })).toBeFocused();
		await expect(help(page).getByRole('link', { name: 'Guide' })).toHaveAttribute(
			'href',
			/docs\/guide\/[a-z-]+\.md$/
		);
		const box = await help(page).boundingBox();
		expect(box?.width).toBe(width < 760 ? width : 378);
		expect((box?.x ?? 0) + (box?.width ?? 0)).toBe(width);
		await noSidewaysScroll(page);
		await accessible(page);
		await page.keyboard.press('Escape');
		await expect(help(page)).toHaveCount(0);
		await expect(button(page)).toBeFocused();
	});

test('the help stands beside the page, and follows it', async ({ page }) => {
	await open(page, '/explore');
	await button(page).click();
	await expect(help(page)).toContainText('The application with the most traffic, and its share.');
	await page.mouse.wheel(0, 600);
	await expect.poll(async () => (await help(page).boundingBox())?.y).toBe(0);
	await page.mouse.wheel(0, -600);
	await page.getByRole('link', { name: 'Conversations', exact: true }).click();
	await expect(help(page)).toHaveAccessibleName('Help: Conversations');
	await page.getByRole('combobox', { name: 'Search' }).focus();
	await page.keyboard.press('Escape');
	await page.keyboard.press('Escape');
	await expect(help(page)).toHaveCount(0);
});

test('the help says that it covers a part of the page, and the key ? shows that part', async ({
	page
}) => {
	await open(page, '/insight/security', { width: 1500 });
	const part = page.getByRole('button', { name: 'Unusual traffic', exact: true });
	const free = () =>
		part.evaluate((e) => {
			const { x, y, width, height } = e.getBoundingClientRect();
			return e.contains(document.elementFromPoint(x + width / 2, y + height / 2));
		});
	await expect(part).toBeVisible();
	expect(await free()).toBe(true);
	await button(page).click();
	const says = help(page).getByText('It covers the right side of the page.');
	await expect(says).toBeVisible();
	expect(await free()).toBe(false);
	await page.keyboard.press('?');
	await expect(help(page)).toHaveCount(0);
	expect(await free()).toBe(true);
	// On a phone it covers all of the page, and there is no key.
	await page.setViewportSize({ width: 390, height: 844 });
	await button(page).click();
	await expect(help(page)).toBeVisible();
	await expect(says).toBeHidden();
});

test('the key ? opens the help, but not while somebody types', async ({ page }) => {
	await open(page, '/explore');
	const box = page.getByRole('combobox', { name: 'Search' });
	await box.focus();
	await page.keyboard.type('?');
	await expect(box).toHaveValue('?');
	await expect(help(page)).toHaveCount(0);
	const tab = page.getByRole('link', { name: 'Conversations', exact: true });
	await tab.focus();
	await page.keyboard.press('?');
	await expect(help(page).getByRole('button', { name: 'Close' })).toBeFocused();
	await page.keyboard.press('?');
	await expect(help(page)).toHaveCount(0);
	await expect(tab).toBeFocused();
});

test('All help lists what a person can open, and finds a word', async ({ page }) => {
	await open(page, '/insight/capacity', { scene: 'role=operator' });
	await button(page).click();
	await help(page).getByRole('link', { name: 'Open as a page' }).click();
	await expect(page).toHaveURL(/\/help\/insight\/capacity$/);
	await expect(help(page)).toHaveCount(0);
	await expect(page.getByRole('heading', { level: 1 })).toHaveText('Help: Capacity');
	await expect(page.getByText('how full each circuit is, in and out.')).toBeVisible();
	await accessible(page);
	await page.getByRole('link', { name: 'All help' }).click();
	const names = panel(page, 'Insight').getByRole('link');
	await expect(names.first()).toHaveText('Internet and cloud');
	await expect(panel(page, 'Admin')).toHaveCount(0);
	await accessible(page);
	await page.getByRole('searchbox', { name: 'Search the help' }).fill('backup carries');
	await expect(page.getByRole('main').getByRole('listitem')).toHaveCount(1);
	await expect(page.getByRole('main')).toContainText('Main and backup:');
	await page.getByRole('link', { name: 'Capacity' }).last().click();
	await expect(page).toHaveURL(/\/help\/insight\/capacity$/);
	await page.goto('/help/made-up');
	await expect(page.getByRole('heading', { level: 1 })).toHaveText('No help is here');
});

for (const theme of ['light', 'dark', 'midnight'])
	test(`the pages of the help fit at each width in ${theme}`, async ({ page }) => {
		await open(page, '/help', { theme });
		for (const path of ['/help', '/help/insight/security']) {
			await page.goto(path);
			for (const width of [390, 1440, 1920]) {
				await page.setViewportSize({ width, height: 900 });
				await expect(page.getByRole('heading', { level: 1 })).toBeVisible();
				await noSidewaysScroll(page);
				await accessible(page);
			}
		}
		await expect(page.getByText('Read it:').first()).toBeVisible();
	});

const parts = (page: Page) => help(page).locator('dt');
for (const [role, path, section, line] of [
	['admin', '/alerts', 'Messages', 'Send a test message'],
	['operator', '/insight/security', 'Watched and threat ranges', 'Click "Watched ranges" to see:'],
	['admin', '/tags', 'Correct past flows', 'Press Check']
] as const)
	test(`the help of ${path} has "${section}" only for those who see it`, async ({ page }) => {
		const less = role === 'admin' && path === '/alerts' ? 'operator' : 'read-only';
		await open(page, path, { scene: `role=${role}` });
		await button(page).click();
		await expect(parts(page).getByText(section, { exact: true })).toBeVisible();
		await expect(help(page)).toContainText(line);
		await open(page, path, { scene: `role=${less}` });
		await button(page).click();
		await expect(parts(page).first()).toBeVisible();
		await expect(parts(page).getByText(section, { exact: true })).toHaveCount(0);
		await expect(help(page)).not.toContainText(line);
		// The page of the help and the search say no more than that.
		await page.goto('/help');
		await page.getByRole('searchbox', { name: 'Search the help' }).fill(line);
		await expect(page.getByText('No help has these words.')).toBeVisible();
	});

const TITLE = 'Circuits against their rate';
test('a panel that is hard to read has a ?, and a picture of it has none', async ({ page }) => {
	await capacity(page);
	await open(page, '/insight/capacity');
	const about = page.getByRole('button', { name: `About ${TITLE}` });
	await about.click();
	const text = page.getByRole('dialog', { name: `About ${TITLE}` });
	await expect(text).toContainText(/Shows:.*Read it:.*Do:/s);
	await accessible(page);
	await page.keyboard.press('Escape');
	await expect(text).toHaveCount(0);
	await expect(about).toBeFocused();
	expect(await about.evaluate((e) => e.closest('[data-not-in-picture]') !== null)).toBe(true);
	await expect(page.getByRole('button', { name: /^About / })).toHaveCount(2);
	await expect(block(page, 'Main and backup')).toBeVisible();
});

test('below a path of a site, the help stays below it', async ({ page }) => {
	await open(page, '/flo/insight/path');
	await button(page).click();
	const link = help(page).getByRole('link', { name: 'Open as a page' });
	await expect(link).toHaveAttribute('href', '/flo/help/insight/path');
	await link.click();
	await expect(page.getByRole('heading', { level: 1 })).toHaveText('Help: Path');
	await page.getByRole('link', { name: 'All help' }).click();
	await expect(page).toHaveURL(/\/flo\/help$/);
});

test.describe('on a phone', () => {
	test.use({ hasTouch: true, isMobile: true, viewport: { width: 390, height: 844 } });
	test('the text of a ? is in the window as a whole', async ({ page }) => {
		await capacity(page);
		await open(page, '/insight/capacity');
		const about = page.getByRole('button', { name: `About ${TITLE}` });
		await about.evaluate((e) => e.scrollIntoView({ block: 'end' }));
		await about.tap();
		await expect(page.getByText('click a circuit with a sign')).toBeInViewport({ ratio: 1 });
		await noSidewaysScroll(page);
	});
});

test('the texts load when somebody opens help', async ({ page }) => {
	const loaded: Promise<string>[] = [];
	page.on('response', (r) => {
		if (r.url().endsWith('.js')) loaded.push(r.text().catch(() => ''));
	});
	const has = async () => (await Promise.all(loaded)).some((t) => t.includes('Who began traffic'));
	await open(page, '/explore');
	await expect(page.getByRole('button', { name: 'About Who talks to what' })).toBeVisible();
	expect(loaded.length).toBeGreaterThan(5);
	expect(await has()).toBe(false);
	await button(page).click();
	await expect(help(page)).toBeVisible();
	expect(await has()).toBe(true);
});

test('help that does not load says what to do', async ({ page }) => {
	await open(page, '/explore');
	const about = page.getByRole('button', { name: 'About Who talks to what' });
	await expect(about).toBeVisible();
	await page.route('**/_app/**', (r) => r.abort());
	await button(page).click();
	await expect(page.getByText('The help did not load. Load the page again.')).toBeVisible();
	await about.click();
	await expect(page.getByText('The text did not load. Load the page again.')).toBeVisible();
});

test('an open page is loaded again when somebody shows the demo', async ({ page }) => {
	let shown = false;
	await demo(page, () => shown);
	const say = await live(page);
	await open(page, '/quality');
	await expect(page.getByRole('heading', { level: 1 })).toBeVisible();
	await expect(page.getByText('Demo network')).toHaveCount(0);
	shown = true;
	await say('settings');
	await expect(page.locator('header').getByText('Demo network')).toBeVisible();
});

test('only an admin gets a link from the demo to Welcome', async ({ page }) => {
	await demo(page, () => true);
	await open(page, '/quality');
	await expect(page.getByRole('link', { name: 'Demo network' })).toHaveAttribute(
		'href',
		'/welcome'
	);
});

test('everybody else sees that it is the demo', async ({ page }) => {
	await demo(page, () => true);
	await open(page, '/quality', { scene: 'role=read-only' });
	await expect(page.locator('header').getByText('Demo network')).toBeVisible();
	await expect(page.getByRole('link', { name: 'Demo network' })).toHaveCount(0);
});

test('an admin of a flo that is not set up begins with Welcome', async ({ page }) => {
	const next = {
		key: 'places',
		title: 'Sites',
		state: 'next',
		detail: 'No site yet.',
		needed: true,
		page: '/admin/places'
	};
	await page.route('**/api/v1/welcome', (r) => r.fulfill({ json: { demo: false, steps: [next] } }));
	await open(page, '/');
	await expect(page).toHaveURL(/\/welcome$/);
});

test('everybody else begins with Explore', async ({ page }) => {
	await open(page, '/', { scene: 'role=operator' });
	await expect(page).toHaveURL(/\/explore/);
});
