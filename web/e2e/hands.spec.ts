/** What hands do: a drag that ends past the edge, another button, a key that is held, and typing before the answer is here. */
import { expect, test, type Page } from '@playwright/test';
import type { components } from '../src/lib/api/schema.d.ts';
import { changes } from './admin.ts';
import { answers, live, noSidewaysScroll, open } from './open.ts';

const chart = (page: Page) => page.getByRole('slider', { name: 'Traffic by application.' });
const selection = (page: Page): string => decodeURIComponent(new URL(page.url()).search);
/** A drag across the time chart. `to` is measured from its right edge, and below it by `down`. */
async function drag(page: Page, to: number, down = 0, button: 'left' | 'middle' = 'left') {
	const box = (await chart(page).boundingBox()) ?? { x: 0, y: 0, width: 0, height: 0 };
	const y = box.y + 200;
	await page.mouse.move(box.x + box.width * 0.6, y);
	await page.mouse.down({ button });
	await page.mouse.move(box.x + box.width * 0.8, y, { steps: 3 });
	if (down > 0) await page.mouse.move(box.x + box.width * 0.8, box.y + box.height + down);
	await page.mouse.move(box.x + box.width + to, y, { steps: 3 });
	await page.mouse.up({ button });
}

test('a drag past the edge of the time chart ends with the newest point', async ({ page }) => {
	await open(page, '/parts?t=6h');
	await expect(chart(page)).toBeVisible();
	await drag(page, -1);
	await expect(page).toHaveURL(/&z=/);
	const inside = selection(page);
	for (const [to, down] of [
		[3, 0],
		[60, 0],
		[-1, 30]
	] as const) {
		await page.getByRole('button', { name: 'Back one step' }).click();
		await expect(page).not.toHaveURL(/z=/);
		await drag(page, to, down);
		await expect(page).toHaveURL(/&z=/);
		expect(selection(page)).toBe(inside);
	}
});

test('only the main button chooses', async ({ page }) => {
	await open(page, '/parts?t=6h');
	const name = page.locator('text.name', { hasText: 'Voice and video' }).first();
	await expect(name).toBeVisible();
	const box = await name.boundingBox();
	await page.mouse.click((box?.x ?? 0) + 20, (box?.y ?? 0) + (box?.height ?? 0) / 2, {
		button: 'right'
	});
	await page.keyboard.press('Escape');
	await drag(page, -1, 0, 'middle');
	const start = await page.getByRole('slider', { name: 'Start' }).boundingBox();
	await page.mouse.move((start?.x ?? 0) + 4, (start?.y ?? 0) + 10);
	await page.mouse.down({ button: 'middle' });
	await page.mouse.move((start?.x ?? 0) + 204, (start?.y ?? 0) + 10, { steps: 4 });
	await page.mouse.up({ button: 'middle' });
	// The main button still does: had one of the others chosen, there would be two steps.
	await drag(page, -1);
	await expect(page).toHaveURL(/&z=/);
	await page.getByRole('button', { name: 'Back one step' }).click();
	await expect(page.getByRole('button', { name: 'Back one step' })).toHaveCount(0);
	expect(selection(page)).toBe('?t=6h');
});

test('what is typed while a search is on its way stays, and Enter takes it too', async ({
	page
}) => {
	let go = (): void => undefined;
	const held = new Promise<void>((done) => (go = done));
	await page.route('**/api/v1/search/parse', async (route) => {
		await held;
		await route.continue();
	});
	await open(page, '/parts');
	const box = page.getByRole('combobox', { name: 'Search' });
	await box.pressSequentially('site:S14');
	await page.keyboard.press('Enter');
	await box.pressSequentially(' port:443');
	await page.keyboard.press('Enter');
	await box.pressSequentially(' port:4');
	await expect(box).toHaveValue('site:S14 port:443 port:4');
	go();
	await expect(page.getByRole('button', { name: /Port 443 ?, remove/ })).toBeVisible();
	await expect(page.getByRole('button', { name: /Site S14 .*, remove/ })).toBeVisible();
});

test('holding Backspace clears the text, and only a new press takes a chip', async ({ page }) => {
	await open(page, '/parts?is=site:114&is=app:106&dir=in');
	const box = page.getByRole('combobox', { name: 'Search' });
	await box.pressSequentially('abc');
	for (let i = 0; i < 8; i++) await page.keyboard.down('Backspace');
	await page.keyboard.up('Backspace');
	await expect(box).toHaveValue('');
	await expect(page.getByRole('button', { name: /, remove/ })).toHaveCount(2);
	await page.keyboard.press('Backspace');
	await expect(page.getByRole('button', { name: /, remove/ })).toHaveCount(1);
	expect(selection(page)).toBe('?is=site:114&dir=in');
});

test('Later follows the newest data, also from a period that does not', async ({ page }) => {
	let newest = '2026-12-26T15:00:20Z';
	await page.route('**/api/v1/status', async (route) => {
		const response = await route.fetch();
		await route.fulfill({ response, json: { ...(await response.json()), newest } });
	});
	const send = await live(page);
	await open(page, '/parts?t=6h');
	const later = page.getByRole('button', { name: 'Later' });
	await expect(later).toBeDisabled();
	await page.getByRole('button', { name: 'Earlier' }).click();
	await expect(later).toBeEnabled();
	await later.click();
	await expect(page).toHaveURL(/t=20261226T0858(\/|%2F)20261226T1458/);
	await expect(later).toBeDisabled();
	newest = '2026-12-26T16:00:20Z';
	await send('newest', { newest });
	await expect(later).toBeEnabled();
	await later.click();
	await expect(page).toHaveURL(/t=20261226T0958(\/|%2F)20261226T1558/);
});

test('an exact period has no link that follows the clock', async ({ page }) => {
	await open(page, '/parts?t=20261226T1300/20261226T1430');
	await page.getByRole('button', { name: 'Share' }).click();
	await expect(page.getByRole('button', { name: 'Follow the clock' })).toBeDisabled();
	await expect(page.getByText('This period is exact, so its link is too.')).toBeVisible();
	await expect(page.getByRole('textbox', { name: 'Link' })).toHaveValue(/\/s\/\w+$/);
});

for (const [kind, name] of [
	['of words', 'Enterprise content management (SharePoint), also for people outside flo'],
	['of one word', 'x'.repeat(80)]
] as const)
	test(`the longest name ${kind} fits a phone`, async ({ page }) => {
		await answers(page, (a, q) => {
			if (q.group_by?.[0] === 'app')
				for (const row of a.rows) if (row.key[0]) row.key[0].name = name;
		});
		await open(page, '/parts', { width: 390 });
		await expect(page.locator('h1 mark')).toHaveText(name);
		await noSidewaysScroll(page);
	});

const picker = async (page: Page, name: string) => {
	const picks = page.getByRole('region', { name: 'Selection' });
	await picks.getByRole('button', { name, exact: true }).click();
	await expect(page.getByRole('option').first()).toBeVisible();
	return page.getByRole('combobox', { name: `Find: ${name}` });
};

test('Enter in a picker waits for the list of what is typed', async ({ page }) => {
	await open(page, '/parts');
	const find = await picker(page, 'Router');
	let go = (): void => undefined;
	const held = new Promise<void>((done) => (go = done));
	await page.route('**/api/v1/routers*', async (route) => {
		await held;
		await route.continue();
	});
	await find.pressSequentially('s14-wan-r01');
	await page.keyboard.press('ArrowDown');
	await page.keyboard.press('Enter');
	await expect(find).toHaveValue('s14-wan-r01');
	expect(selection(page)).toBe('');
	go();
	await expect(page.getByRole('button', { name: /Router s14-wan-r01 ?, remove/ })).toBeVisible();
});

test('after a click in a picker the keys still work', async ({ page }) => {
	await open(page, '/parts');
	const find = await picker(page, 'Site');
	await page.getByRole('option').nth(3).click();
	await expect(page).toHaveURL(/is=site(:|%3A)104/);
	await expect(find).toBeFocused();
	await page.keyboard.press('Escape');
	await expect(find).toHaveCount(0);
});

test('Earlier and Later take each press, and keep the focus to their end', async ({ page }) => {
	await open(page, '/parts?t=6h');
	const earlier = page.getByRole('button', { name: 'Earlier' });
	const later = page.getByRole('button', { name: 'Later' });
	await expect(earlier).toBeEnabled();
	let go = (): void => undefined;
	const held = new Promise<void>((done) => (go = done));
	await page.route('**/api/v1/query', async (route) => {
		await held;
		await route.continue();
	});
	await earlier.focus();
	for (const from of ['20261226T0258', '20261225T2058', '20261225T1458']) {
		await page.keyboard.press('Enter');
		await expect(page).toHaveURL(new RegExp(`t=${from}`));
	}
	go();
	await expect(earlier).toBeFocused();
	await later.focus();
	for (let i = 0; i < 3; i++) {
		await expect(later).toBeEnabled();
		await page.keyboard.press('Enter');
	}
	await expect(page).toHaveURL(/t=20261226T085[78]/);
	await expect(later).toBeDisabled();
	await expect(later).toBeFocused();
	const there = page.url();
	await page.keyboard.press('Enter');
	expect(page.url()).toBe(there);
});

test('the focus stays when a button reaches its end, or goes away', async ({ page }) => {
	await open(page, '/parts');
	const more = page.getByRole('button', { name: 'More rows: Busiest sites' });
	await more.focus();
	await page.keyboard.press('Enter');
	await page.keyboard.press('Enter');
	await expect(more).toBeDisabled();
	await expect(more).toBeFocused();
	await page.keyboard.press('Enter');
	await expect(page.getByRole('region', { name: 'Busiest sites' }).locator('ol > li')).toHaveCount(
		50
	);
	for (const name of ['Outbound', 'Inbound'])
		await page.getByRole('button', { name, exact: true }).click();
	const back = page.getByRole('button', { name: 'Back one step' });
	await back.focus();
	await page.keyboard.press('Enter');
	await expect(page).toHaveURL(/dir=out/);
	await expect(back).toBeFocused();
	await page.keyboard.press('Enter');
	await expect(back).toHaveCount(0);
	await expect(page.getByRole('combobox', { name: 'Search' })).toBeFocused();
});

test('a press that begins in a form does not close it', async ({ page }) => {
	await open(page, '/parts');
	await page.getByRole('button', { name: 'Add a site' }).click();
	const dialog = page.getByRole('dialog');
	const note = dialog.getByRole('textbox', { name: 'Note' });
	await note.fill('Two hours of notes about this site');
	const [at, edge] = [await note.boundingBox(), await dialog.boundingBox()];
	const y = (at?.y ?? 0) + 14;
	await page.mouse.move((at?.x ?? 0) + 150, y);
	await page.mouse.down();
	await page.mouse.move((edge?.x ?? 0) - 40, y, { steps: 5 });
	await page.mouse.up();
	await expect(note).toHaveValue('Two hours of notes about this site');
	await page.mouse.click((edge?.x ?? 0) - 40, y);
	await expect(dialog).toHaveCount(0);
});

test('a mistake after an emoji is the right word', async ({ page }) => {
	await changes<components['schemas']['Parsed']>(page, '/search/parse', (p) => {
		for (const m of p.mistakes) m.message = 'This cannot be turned around.';
	});
	await open(page, '/parts');
	const box = page.getByRole('combobox', { name: 'Search' });
	await box.fill('S14 \u{1F600} nosuch');
	await box.press('Enter');
	await expect(page.getByRole('alert').locator('b')).toHaveText(['\u{1F600}', 'nosuch']);
});

test.describe('with a finger', () => {
	test.use({ hasTouch: true, isMobile: true, viewport: { width: 412, height: 839 } });
	test('a touch of the time chart shows its moment, and changes nothing', async ({ page }) => {
		await open(page, '/parts?t=6h');
		await chart(page).scrollIntoViewIfNeeded();
		const values = page.getByRole('group', { name: 'Values' });
		await expect(values).toContainText('Average');
		const box = await chart(page).boundingBox();
		const line = await page.context().newCDPSession(page);
		const touch = (type: 'touchStart' | 'touchMove' | 'touchEnd', x?: number) =>
			line.send('Input.dispatchTouchEvent', {
				type,
				touchPoints: x === undefined ? [] : [{ x: (box?.x ?? 0) + x, y: (box?.y ?? 0) + 120 }]
			});
		const head = values.locator('.head .t');
		await touch('touchStart', 150);
		await expect(head).toHaveText(/^Sat, Dec 26, \d\d:\d\d$/);
		const first = await head.innerText();
		await touch('touchMove', 180);
		await touch('touchMove', 260);
		await expect(head).not.toHaveText(first);
		await expect(head).toHaveText(/^Sat, Dec 26, \d\d:\d\d$/);
		const last = await head.innerText();
		await touch('touchEnd');
		await page.touchscreen.tap((box?.x ?? 0) + 150, (box?.y ?? 0) + 120);
		await expect(head).toHaveText(first);
		expect(last).not.toBe(first);
		expect(selection(page)).toBe('?t=6h');
		await page.getByRole('heading', { name: 'Traffic by application', exact: true }).tap();
		await expect(values).toContainText('Average');
	});
});
