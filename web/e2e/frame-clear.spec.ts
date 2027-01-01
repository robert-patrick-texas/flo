/** What the frame of the charts makes clear: the bar above them, the tables, what is missing, and a copied picture. */
import { expect, test } from '@playwright/test';
import { graphs, sites } from './relations.ts';
import { answers, block, open } from './open.ts';

const TRAFFIC = 'Traffic by application';

test('a table on a phone fades where more of it stands at the right', async ({ page }) => {
	await open(page, '/quality', { width: 390 });
	const tables = page.locator('.scroll:has(table)');
	await expect(tables.first()).toBeVisible();
	const look = () =>
		tables.evaluateAll((all) =>
			all.map((e) => [
				e.scrollWidth - e.clientWidth - e.scrollLeft > 1,
				getComputedStyle(e).maskImage !== 'none'
			])
		);
	await expect
		.poll(async () => (await look()).filter(([more, fades]) => more !== fades))
		.toEqual([]);
	expect((await look()).some(([more]) => more)).toBe(true);
	await tables.evaluateAll((all) => all.forEach((e) => (e.scrollLeft = 1000)));
	await expect.poll(async () => (await look()).flat()).not.toContain(true);
});

test.describe('with a finger', () => {
	test.use({ hasTouch: true, isMobile: true, viewport: { width: 390, height: 844 } });
	test('the heads of a table stand on one line', async ({ page }) => {
		await open(page, '/quality');
		const heads = page.locator('thead tr');
		await expect(heads.first()).toBeVisible();
		const off = await heads.evaluateAll((all) =>
			all.map((row) => {
				const tops = [...row.querySelectorAll('th')].flatMap((th) => {
					const words = document.createRange();
					words.selectNodeContents(th.querySelector('button') ?? th);
					const [box] = words.getClientRects();
					return box ? [box.top] : [];
				});
				return Math.max(...tops) - Math.min(...tops);
			})
		);
		expect(Math.max(...off)).toBeLessThan(1.5);
	});
	test('the graph of hosts fills its picture, and says what a finger can do', async ({ page }) => {
		await graphs(page);
		await open(page, '/insight/relationships?view=hosts');
		await block(page, 'Busiest hosts').locator('li button').first().click();
		const own = block(page, 'Who talks to whom');
		const canvas = own.locator('canvas').first();
		await expect(canvas).toBeVisible();
		await expect(own).not.toContainText('wheel');
		const empty = () =>
			canvas.evaluate((el: HTMLCanvasElement) => {
				const { width, height } = el;
				const data = el.getContext('2d')?.getImageData(0, 0, width, height).data;
				if (!data) return 1;
				const rows = Array.from({ length: height }, (_, y) => y).filter((y) =>
					data.subarray(y * width * 4, (y + 1) * width * 4).some((v) => v > 0)
				);
				return 1 - ((rows.at(-1) ?? 0) - (rows[0] ?? 0)) / height;
			});
		await expect.poll(empty).toBeLessThan(0.3);
	});
});

test('the slider without a width takes a period with two gaps', async ({ page }) => {
	const wrong: string[] = [];
	await answers(page, (a) => {
		if (a.covered) a.covered = a.covered.map((_, i) => (i % 40 === 9 ? 0 : 1));
	});
	await open(page, '/explore?t=7d');
	page.on('pageerror', (e) => wrong.push(e.message));
	page.removeAllListeners('pageerror');
	page.on('pageerror', (e) => wrong.push(e.message));
	await expect(page.locator('.slider rect.none').nth(1)).toBeVisible();
	await page.evaluate(() => (document.body.style.display = 'none'));
	await page.waitForTimeout(300);
	await page.evaluate(() => (document.body.style.display = ''));
	await expect(page.locator('.slider rect.none').nth(1)).toBeVisible();
	expect(wrong).toEqual([]);
});

test('a little that is missing is said in quiet ink above the charts', async ({ page }) => {
	let share = 0.999;
	await answers(page, (a) => void Object.assign(a.info.coverage, { status: 'incomplete', share }));
	await open(page, '/explore');
	const said = page.locator('.partial');
	await expect(said).toContainText('99.9% covered');
	await expect(said).not.toHaveClass(/t-attention/);
	share = 0.6;
	await page.reload();
	await expect(said).toContainText('60.0% covered');
	await expect(said).toHaveClass(/t-attention/);
});

test('the page does not move when the data gets older', async ({ page }) => {
	let [age, newest] = [40, ''];
	await answers(page, (a) => {
		a.info.age_seconds = age;
		if (newest) a.info.newest = newest;
	});
	const top = async (): Promise<number | undefined> => {
		await open(page, '/explore', { width: 1440 });
		await expect(page.locator('.bar .note')).toContainText(/old|No flow/);
		return (await page.locator('.slider').boundingBox())?.y;
	};
	const first = await top();
	for (age of [118, 125, 59 * 60, 30 * 3600]) expect(await top(), `${age} s`).toBe(first);
	newest = '0001-01-01T00:00:00Z';
	expect(await top(), 'without a flow').toBe(first);
});

test('a time in a table stays on one line, and What changed has its change', async ({ page }) => {
	await open(page, '/explore');
	const traffic = block(page, TRAFFIC);
	await traffic.getByRole('button', { name: `Table: ${TRAFFIC}` }).click();
	const cell = traffic.locator('tbody td').first();
	await expect(cell).toContainText('Dec 2');
	expect((await cell.boundingBox())?.height).toBeLessThan(45);
	const changed = block(page, 'What changed');
	await changed.getByRole('button', { name: 'Table: What changed' }).click();
	const heads = changed.getByRole('columnheader');
	await expect(heads.filter({ hasText: /^\s*Percent\s*$/ })).toHaveCount(1);
	await expect(changed.locator('tbody')).toContainText(/[+−][\d.]+ .bps/);
});

test('no data steps back with its column', async ({ page }) => {
	await answers(page, (a, q) => {
		if (q.kind === 'cross')
			for (const row of a.rows.slice(0, 40).filter((_, i) => i % 2)) row.in = row.out = null;
	});
	await open(page, '/explore?is=app:106');
	const heat = block(page, 'Networks by application');
	const away = heat.locator('td.dim .hatched').first();
	await expect(away).toBeVisible();
	expect(Number(await away.evaluate((e) => getComputedStyle(e).opacity))).toBeLessThan(0.6);
});

test('the matrix says what an empty cell is, and its hatch leans as in the key', async ({
	page
}) => {
	await answers(page, sites(12, '103'));
	await open(page, '/insight/relationships');
	const matrix = block(page, 'From site to site');
	await expect(matrix.getByRole('application')).toBeVisible();
	await expect(matrix.locator('pattern')).toHaveAttribute('patternTransform', 'rotate(-45)');
	await expect(matrix.getByText('no data')).toBeVisible();
	await expect(matrix.getByText('Empty: none seen')).toBeVisible();
	// A second look for a cell without traffic would raise a question that nobody can answer.
	await expect(matrix.getByText('nothing', { exact: true })).toHaveCount(0);
});

test('a copied picture says when, and which way, and nothing of how to use the page', async ({
	page
}) => {
	await page.addInitScript(() => {
		Object.defineProperty(navigator, 'clipboard', { value: undefined });
		const said: string[] = [];
		Object.assign(window, { said });
		const write = CanvasRenderingContext2D.prototype.fillText;
		CanvasRenderingContext2D.prototype.fillText = function (text: string, ...at) {
			said.push(text);
			write.call(this, text, ...at);
		};
	});
	const copy = async (title: string): Promise<string> => {
		await block(page, title)
			.getByRole('button', { name: `Menu: ${title}` })
			.click();
		const file = page.waitForEvent('download');
		await page.getByRole('button', { name: 'Copy as picture' }).click();
		await file;
		return page.evaluate(() => (window as unknown as { said: string[] }).said.at(-1) ?? '');
	};
	await open(page, '/insight/capacity');
	await expect(block(page, 'Is this usual?').locator('svg').first()).toBeVisible();
	expect(await copy('Is this usual?')).toMatch(
		/^Everything {2}· {2}Inbound {2}· {2}Dec .*, 2026, .* covered$/
	);
	expect(await copy('Circuits against their rate')).toMatch(/Dec \d+, 2026/);
	await open(page, '/quality');
	await expect(block(page, 'Imports')).toBeVisible();
	expect(await copy('Imports')).toMatch(/^Copied .*Dec 26/);
	await open(page, '/explore');
	await expect(block(page, TRAFFIC).locator('svg').first()).toBeVisible();
	await expect(block(page, TRAFFIC).locator('.note', { hasText: 'Drag across' })).toHaveAttribute(
		'data-not-in-picture',
		''
	);
});
