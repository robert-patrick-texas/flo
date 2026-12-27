/** What a person reads on a chart: no figure over another, names that tell rows apart, and a picture that is what the screen shows. */
import { expect, test, type Locator, type Page } from '@playwright/test';
import { readFileSync } from 'node:fs';
import { board, remember, text } from './boards.ts';
import { graphs } from './relations.ts';
import { accessible, answers, open } from './open.ts';

const panel = (page: Page, name: string) => page.getByRole('region', { name, exact: true }).first();
const networks = (page: Page) => panel(page, 'Networks by application');

/** The words on the screen that run out of their box. */
const cut = (all: Locator): Promise<string[]> =>
	all.evaluateAll((list) =>
		list
			.filter((el) => {
				const texts = document.createTreeWalker(el, NodeFilter.SHOW_TEXT);
				const [left, right]: [number[], number[]] = [[], []];
				while (texts.nextNode()) {
					if (texts.currentNode.parentElement?.closest('.sr-only')) continue;
					const words = document.createRange();
					words.selectNodeContents(texts.currentNode);
					for (const box of words.getClientRects()) {
						left.push(box.left);
						right.push(box.right);
					}
				}
				const box = el.getBoundingClientRect();
				return Math.max(...right) > box.right + 0.2 || Math.min(...left) < box.left - 0.2;
			})
			.map((el) => el.textContent.trim())
	);

for (const width of [390, 1100, 1280, 1440])
	test(`a heatmap has no figure over another at ${width}`, async ({ page }) => {
		await open(page, '/explore', { width });
		const heat = networks(page);
		await expect(heat.locator('.cell').first()).toBeVisible();
		expect(await cut(heat.locator('.cell'))).toEqual([]);
		expect(await cut(heat.locator('thead th'))).toEqual([]);
		// The key says that 1 to 5 mark the highest.
		expect((await heat.locator('.cell b:visible').allInnerTexts()).sort().join('')).toBe('12345');
		if (width > 390) await expect(heat.locator('.cell').first()).toHaveText(/\d[Mk]$/);
	});

test('a narrow heatmap still says each amount, and which column it is', async ({ page }) => {
	await open(page, '/explore', { width: 390 });
	const heat = networks(page);
	await expect(heat.getByRole('columnheader', { name: 'Microsoft 365' })).toBeVisible();
	await expect(heat.getByRole('button', { name: /bps$/ }).first()).toBeVisible();
	await accessible(page);
});

test('the key of a heatmap says its scale, and what a hatch is', async ({ page }) => {
	await open(page, '/parts');
	const key = networks(page).locator('p');
	await expect(key).toHaveText(
		/^Low, [\d.]+ .?bps\s+High, [\d.]+ .?bps Each color is [\d.]+ times the one before/
	);
	await expect(key).not.toContainText('no data');
	await answers(page, (a, q) => {
		const row = q.kind === 'cross' && q.group_by?.[1] === 'far.site' ? a.rows[0] : undefined;
		if (row) row.in = row.out = null;
	});
	await page.reload();
	await expect(key).toContainText('no data');
});

test('a heatmap is one Tab stop, with arrows inside it', async ({ page }) => {
	await open(page, '/explore');
	const heat = networks(page);
	await expect(heat.locator('.cell').first()).toBeVisible();
	await expect(heat.locator('table [tabindex="0"]')).toHaveCount(1);
	const first = heat.locator('tbody tr').first().locator('button.cell').first();
	await first.focus();
	await page.keyboard.press('ArrowRight');
	const second = heat.locator('tbody tr').first().locator('button.cell').nth(1);
	await expect(second).toBeFocused();
	await expect(heat.locator('table [tabindex="0"]')).toHaveCount(1);
	await page.keyboard.press('ArrowDown');
	await expect(second).not.toBeFocused();
	await expect(heat.locator('tbody tr').nth(1).locator('button:focus')).toHaveCount(1);
	await page.keyboard.press('Tab');
	await expect(heat.locator('table :focus')).toHaveCount(0);
	await page.keyboard.press('Shift+Tab');
	await page.keyboard.press('Enter');
	await expect(page).toHaveURL(/is=/);
});

for (const width of [1280, 1366, 1440])
	test(`the key of the time chart names each band, and says the whole time, at ${width}`, async ({
		page
	}) => {
		await open(page, '/explore', { width });
		const values = page.getByRole('group', { name: 'Values' }).first();
		await expect(values).toContainText('Average');
		expect(await cut(values.locator('.col .t'))).toEqual([]);
		await expect(values.getByRole('button', { name: /^Microsoft 365/ })).toBeVisible();
		const square = values.locator('i').first();
		const rest = (await square.boundingBox())?.x;
		await page.getByRole('slider', { name: /^Traffic by/ }).hover();
		await expect(values).toContainText(/Dec 2[56], \d\d:\d\d/);
		const end = await values.locator('.head .t').evaluate((el) => {
			const words = document.createRange();
			words.selectNodeContents(el);
			return words.getBoundingClientRect().right;
		});
		expect(end).toBeLessThan(rest ?? 0);
		// No column moves when the pointer comes.
		expect((await square.boundingBox())?.x).toBe(rest);
	});

test('a ranking shows the end of a long name when that tells the rows apart', async ({ page }) => {
	await answers(page, (a, q) => {
		if (q.kind !== 'ranking' || !q.group_by?.includes('near.site')) return;
		a.rows.forEach((r, i) => {
			if (r.key[0]) Object.assign(r.key[0], { name: 'Example network', detail: `AS${64496 + i}` });
		});
	});
	await open(page, '/parts');
	const names = panel(page, 'Busiest sites').locator('.name');
	await expect(names.first()).toContainText('AS64496');
	await expect(names.first()).toHaveAttribute('title', /^Example network AS64496$/);
	expect(await cut(names)).toEqual([]);
});

test('a change is not sure when enough is missing to matter, and a small gap is said in quiet ink', async ({
	page
}) => {
	let share = 0.999;
	await answers(page, (a) => {
		for (const info of [a.info, a.before])
			if (info) Object.assign(info.coverage, { status: 'incomplete', share });
	});
	await open(page, '/parts');
	const said = panel(page, 'What changed').locator('p').first();
	await expect(said).toHaveText(/^This period is 99\.9% covered/);
	await expect(panel(page, 'What changed')).not.toContainText(/not sure/i);
	await expect(said).not.toHaveClass(/unsure/);
	share = 0.9;
	await page.reload();
	await expect(said).toContainText('Not sure: this period is 90.0% covered');
	await expect(said).toHaveClass(/unsure/);
});

/** Copies a panel as a picture. Gives the file, and the drawing that it was made from. */
async function picture(page: Page, title: string): Promise<{ png: Buffer; svg: string }> {
	const own = panel(page, title);
	await own.getByRole('button', { name: `Menu: ${title}` }).click();
	const file = page.waitForEvent('download');
	await page.getByRole('button', { name: 'Copy as picture' }).click();
	const png = readFileSync(await (await file).path());
	return { png, svg: await page.evaluate(() => (window as unknown as { svg: string }).svg) };
}
test.describe('a copied picture', () => {
	test.beforeEach(async ({ page }) => {
		await page.addInitScript(() => {
			// Without TLS a page has no clipboard: the picture is saved.
			Object.defineProperty(navigator, 'clipboard', { value: undefined });
			const src = Object.getOwnPropertyDescriptor(HTMLImageElement.prototype, 'src');
			Object.defineProperty(HTMLImageElement.prototype, 'src', {
				...src,
				set(this: HTMLImageElement, url: string) {
					if (url.startsWith('data:image/svg'))
						Object.assign(window, { svg: decodeURIComponent(url) });
					src?.set?.call(this, url);
				}
			});
		});
	});

	test('has the graph of hosts in it', async ({ page }) => {
		await graphs(page);
		await open(page, '/insight/relationships?view=hosts');
		await panel(page, 'Busiest hosts').locator('li button').first().click();
		const canvas = panel(page, 'Who talks to whom').locator('canvas').first();
		await expect(canvas).toBeVisible();
		/** The share of the points in a part of an image that are not of its most common color. */
		const inked = (url: string, box: { x: number; y: number; width: number; height: number }) =>
			page.evaluate(
				async ([data, { x, y, width, height }]) => {
					const image = new Image();
					image.src = data;
					await image.decode();
					const paper = document.createElement('canvas');
					[paper.width, paper.height] = [width, height];
					const paint = paper.getContext('2d');
					paint?.drawImage(image, -x, -y);
					const all = paint?.getImageData(0, 0, paper.width, paper.height).data ?? [];
					const seen = new Map<string, number>();
					for (let i = 0; i < all.length; i += 4) {
						const color = [all[i], all[i + 1], all[i + 2]].join();
						seen.set(color, (seen.get(color) ?? 0) + 1);
					}
					return 1 - Math.max(...seen.values()) / (all.length / 4);
				},
				[url, box] as const
			);
		const { png } = await picture(page, 'Who talks to whom');
		const [own, at] = [
			await panel(page, 'Who talks to whom').boundingBox(),
			await canvas.boundingBox()
		];
		if (!own || !at) throw new Error('nothing is drawn');
		const share = await inked('data:image/png;base64,' + png.toString('base64'), {
			x: 2 * (at.x - own.x + 16),
			y: 2 * (at.y - own.y + 16),
			width: 2 * at.width,
			height: 2 * at.height
		});
		expect(share).toBeGreaterThan(0.005);
	});

	test('has the arrows of a way', async ({ page }) => {
		await open(page, '/insight/path?is=site:101&is=far.site:201');
		const title = 'The way each direction took';
		await expect(panel(page, title)).toBeVisible();
		const { svg } = await picture(page, title);
		expect(svg).toContain('>→</span>');
		expect(svg).toContain('>←</span>');
	});

	test('has all of a panel that scrolls, and no scrollbar', async ({ page }) => {
		const long = { ...text('p1', 'Notes'), text: 'Call the provider first.\n'.repeat(40) };
		await remember(page, board({ content: { ...board().content, panels: [long] } }));
		await open(page, '/dashboards/200');
		const own = panel(page, 'Notes');
		await expect(own).toContainText('Call the provider');
		const [height, more] = await own.evaluate((el) => {
			const body = el.querySelector('.body');
			return [el.clientHeight, (body?.scrollHeight ?? 0) - (body?.clientHeight ?? 0)] as const;
		});
		expect(more).toBeGreaterThan(20);
		const { png, svg } = await picture(page, 'Notes');
		expect(png.readUInt32BE(20) / 2).toBeGreaterThan(height + more);
		expect(svg).not.toMatch(/overflow(-[xy])?:[^;]*(auto|scroll)/);
	});
});
