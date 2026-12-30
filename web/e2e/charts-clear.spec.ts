/** What a chart makes clear: which band is whose, how high it is, and what a person is on. */
import { expect, test, type Locator, type Page } from '@playwright/test';
import type { components } from '../src/lib/api/schema.d.ts';
import { answers, block, open } from './open.ts';

type Schema = components['schemas'];
const TRAFFIC = 'Traffic by application';
const twice = (all: string[]): string[] => all.filter((t, i) => all.indexOf(t) !== i);

/** The first row of a time chart becomes one that is flat but for one point. */
const spike = (a: Schema['Answer'], q: Schema['Query']): void => {
	if (q.kind !== 'series' || !q.group_by) return;
	const n = a.total.points_in?.length ?? 0;
	const flat = (v: number) => Array.from({ length: n }, (_, i) => (i === n >> 1 ? v : 1e6));
	const [row] = a.rows;
	if (!row) return;
	a.rows = [{ ...row, points_in: flat(100e6), points_out: flat(1e6) }];
	a.rest = { count: 0, row: { key: [], in: 0, out: 0 } };
	delete a.peak;
};

test('a spike of one point is as high as its value', async ({ page }) => {
	await answers(page, spike);
	await open(page, '/parts?t=24h');
	const band = block(page, TRAFFIC).locator('path.band').first();
	await expect(band).toBeVisible();
	// The bands are still after their motion.
	await page.waitForFunction(() => document.getAnimations().length === 0);
	const box = await band.boundingBox();
	if (!box) throw new Error('nothing is drawn');
	const shot = await page.screenshot({
		clip: { x: box.x + box.width / 2 - 8, y: box.y - 10, width: 16, height: 80 }
	});
	/** The first row in which a point is nearer to the color of the band than to that of the panel. */
	const first = await page.evaluate(
		async (data) => {
			const image = new Image();
			image.src = data;
			await image.decode();
			const paper = document.createElement('canvas');
			[paper.width, paper.height] = [image.width, image.height];
			const paint = paper.getContext('2d');
			paint?.drawImage(image, 0, 0);
			const all = paint?.getImageData(0, 0, paper.width, paper.height).data ?? [];
			for (let i = 0; i < all.length; i += 4)
				if (
					Math.max(all[i] ?? 0, all[i + 1] ?? 0, all[i + 2] ?? 0) -
						Math.min(all[i] ?? 0, all[i + 1] ?? 0, all[i + 2] ?? 0) >
					60
				)
					return Math.floor(i / 4 / paper.width);
			return Infinity;
		},
		'data:image/png;base64,' + shot.toString('base64')
	);
	// 10 px of the picture are above the tip. The tip itself is thinner than a pixel, so it is pale at first.
	expect(first - 10).toBeLessThan(0.07 * box.height);
});

test('the key and the bands show which one is whose', async ({ page }) => {
	await open(page, '/explore/time?by=near.site');
	const chart = page
		.getByRole('main')
		.getByRole('region', { name: /^Traffic by/ })
		.first();
	const key = chart.getByRole('group', { name: 'Values' });
	const second = key.getByRole('button').nth(1);
	await second.hover();
	await expect(chart.locator('path.band:not(.off)')).toHaveCount(2);
	const on = await chart.locator('path.band').evaluateAll((all) => {
		for (const band of all) {
			const box = band.getBoundingClientRect();
			for (let x = box.left; x < box.right; x += 5)
				for (let y = box.top; y < box.bottom; y += 3)
					if (document.elementFromPoint(x, y) === band) return { x, y };
		}
		return null;
	});
	if (!on) throw new Error('nothing is drawn');
	await page.mouse.move(on.x, on.y);
	await expect(key.locator('.col.over')).toHaveCount(1);
	await expect(chart.locator('path.band.off')).toHaveCount(0);
	// Two colors in turn are no color of a site.
	await expect(second.locator('i')).toHaveCount(0);
});

for (const width of [390, 1440])
	test(`names that begin alike differ in the key and in the Sankey at ${width}`, async ({
		page
	}) => {
		await answers(page, (a) => {
			for (const row of a.rows)
				for (const [i, k] of row.key.entries())
					if (/site|range|host/.test(a.columns[i] ?? '') && !k.rest)
						k.name = `Example network with a long name 198.18.${k.id}.0/24`;
		});
		await open(page, '/explore', { width });
		const names = block(page, 'Who talks to what').locator('.node');
		await expect(names.first()).toBeVisible();
		const seen = await names.locator('tspan:first-child').allTextContents();
		expect(seen.filter((t) => t.includes('…')).length).toBeGreaterThan(3);
		// Each column can have a row for what was cut.
		expect(twice(seen.filter((t) => !/^All( others)?$/.test(t)))).toEqual([]);
		await expect(
			names.getByText('Example network with a long name', { exact: false }).first()
		).toBeAttached();
		await expect(names.locator('title').first()).toContainText(/bps/);
		await open(page, '/explore/time?by=near.site', { width: Math.max(width, 1000) });
		const key = page
			.getByRole('group', { name: 'Values' })
			.first()
			.locator('.t > span:not(.sr-only)');
		await expect(key.nth(3)).toBeVisible();
		expect(twice(await key.allInnerTexts())).toEqual([]);
	});

/** Takes these points of every line away. */
const without = (page: Page, gap: (i: number, n: number) => boolean) =>
	answers(page, (a, q) => {
		if (q.kind !== 'series') return;
		for (const r of [...a.rows, a.rest?.row, a.total])
			for (const way of ['points_in', 'points_out'] as const)
				if (r?.[way]) r[way] = r[way].map((v, i, all) => (gap(i, all.length) ? null : v));
		delete a.peak;
	});

/** The words of a chart that touch each other. The box of a text is some pixels higher than its letters. */
const touching = (chart: Locator): Promise<string[]> =>
	chart.locator('text:is(.side, .name, .tick)').evaluateAll((all) => {
		const boxes = all.map((t) => ({ text: t.textContent.trim(), at: t.getBoundingClientRect() }));
		return boxes.flatMap((a, i) =>
			boxes
				.slice(i + 1)
				.filter(
					(b) =>
						a.at.left < b.at.right + 3 &&
						b.at.left < a.at.right + 3 &&
						a.at.top + 3 < b.at.bottom - 3 &&
						b.at.top + 3 < a.at.bottom - 3
				)
				.map((b) => `${a.text} | ${b.text}`)
		);
	});

for (const width of [390, 1440]) {
	test(`a gap has its words, and they touch no others, at ${width}`, async ({ page }) => {
		let from = 0;
		await without(page, (i) => i >= from && i < from + 6);
		// From the left edge to past the name of the direction, and in the middle, where a phone has room for two words only.
		for (from of [1, 6, 14, 18, 24, 50, 70, 140, 200]) {
			await open(page, '/parts?t=24h', { scene: 'state=partial', width });
			const chart = block(page, TRAFFIC);
			await expect(chart.locator('rect[data-gap="out"]').first()).toBeVisible();
			await expect(chart.locator('text.side', { hasText: /No data/ })).toHaveCount(2);
			expect(await touching(chart), `a gap at ${from}`).toEqual([]);
		}
	});

	test(`the words of a line and of a gap at its end do not touch at ${width}`, async ({ page }) => {
		await without(page, (i, n) => i > n * 0.9);
		await open(page, '/explore/line?is=interface:501&t=24h', { scene: 'state=partial', width });
		const chart = block(page, 'Against its rate');
		await expect(chart.locator('text.side', { hasText: /No data/ })).toHaveCount(2);
		await expect(chart.locator('text.side', { hasText: 'the whole line' })).toHaveCount(2);
		expect(await touching(chart)).toEqual([]);
	});

	test(`the words about a cut first and last point stay on the chart at ${width}`, async ({
		page
	}) => {
		await answers(page, (a, q) => {
			if (q.kind !== 'series' || !a.info.step) return;
			a.info.from = new Date(Date.parse(a.info.from) + 120_000).toISOString();
			a.info.to = new Date(Date.parse(a.info.to) - 120_000).toISOString();
		});
		await open(page, '/explore/time?t=24h&m=bytes', { width });
		const chart = block(page, TRAFFIC);
		const cut = chart.locator('text.tick', { hasText: /point/ });
		await expect(cut).toHaveText(
			width < 520 ? /^\s*First and last point: not full/ : /First point: .* Last/
		);
		expect(await touching(chart)).toEqual([]);
		const [words, panel] = [await cut.boundingBox(), await chart.boundingBox()];
		expect(words?.x).toBeGreaterThan(panel?.x ?? NaN);
	});
}

test('names in the time chart do not run about after a click', async ({ page }) => {
	// A site has quite other traffic than all of them.
	await answers(page, (a, q) => {
		if (q.kind !== 'series' || !q.selection?.length) return;
		for (const [i, r] of a.rows.entries())
			for (const way of ['points_in', 'points_out'] as const)
				r[way] = r[way]?.map((v) => v && v * (i % 2 ? 9 : 0.2));
	});
	await open(page, '/explore');
	const chart = block(page, TRAFFIC);
	await expect(chart.locator('text.name').first()).toBeVisible();
	await page.evaluate(() => {
		const seen: Record<string, string[]> = {};
		Object.assign(window, { seen });
		const look = (): void => {
			for (const el of document.querySelectorAll('text.name')) {
				if (Number(getComputedStyle(el).opacity) < 0.05) continue;
				const side = el.parentElement?.querySelector('.side')?.textContent ?? '';
				const [key, at] = [
					side + (el.textContent.trim().split(' ')[0] ?? ''),
					`${el.getAttribute('x')} ${(el as SVGElement).style.fontSize}`
				];
				if (seen[key]?.at(-1) !== at) (seen[key] ??= []).push(at);
			}
			requestAnimationFrame(look);
		};
		look();
	});
	await block(page, 'Busiest sites').locator('li button').nth(1).click();
	await expect(page).toHaveURL(/is=/);
	await page.waitForTimeout(1200);
	const looks = await page.evaluate(() =>
		Object.values((window as unknown as { seen: Record<string, string[]> }).seen)
	);
	// Where it was, and where it is.
	expect(Math.max(...looks.map((l) => l.length))).toBeLessThanOrEqual(2);
});

test('names in the time chart do not go when the same answer comes again', async ({ page }) => {
	await page.addInitScript(() => {
		const seen = { names: 0, hidden: 0 };
		Object.assign(window, { seen });
		const look = (): void => {
			const names = [...document.querySelectorAll('text.name')];
			if (names.length > 0) seen.names++;
			if (names.some((el) => getComputedStyle(el).opacity !== '1')) seen.hidden++;
			requestAnimationFrame(look);
		};
		look();
	});
	for (const path of ['/explore/time', '/explore', '/insight/internet', '/dashboards/100']) {
		await open(page, path);
		await expect(page.locator('text.name').first()).toBeVisible();
		await page.waitForTimeout(800);
		const seen = await page.evaluate(
			() => (window as unknown as { seen: { names: number; hidden: number } }).seen
		);
		expect(seen.names, path).toBeGreaterThan(5);
		expect(seen.hidden, path).toBe(0);
	}
});

test('a drag across the time chart says the period', async ({ page }) => {
	await open(page, '/parts?t=6h');
	const chart = page.getByRole('slider', { name: 'Traffic by application.' });
	const box = await chart.boundingBox();
	if (!box) throw new Error('nothing is drawn');
	await page.mouse.move(box.x + 300, box.y + 100);
	await page.mouse.down();
	await page.mouse.move(box.x + 500, box.y + 100, { steps: 3 });
	await expect(
		chart.locator('text.side', { hasText: /^\s*Dec 26, \d\d:\d\d to \d\d:\d\d\s*$/ })
	).toBeVisible();
	await page.mouse.up();
});

test('the map and the Sankey show what the keyboard is on', async ({ page }) => {
	await open(page, '/parts');
	const map = page.getByRole('group', { name: /^Map of sites/ });
	await map.getByRole('button', { name: /^S01 / }).focus();
	for (const key of ['ArrowRight', 'ArrowDown', 'ArrowLeft', 'ArrowUp']) {
		await page.keyboard.press(key);
		const on = await page.evaluate(() => document.activeElement?.getAttribute('aria-label') ?? '');
		await expect(map.locator('text.strong', { hasText: on.split(/[ ,]/)[0] ?? '' })).toHaveCount(1);
	}
	const sankey = page.getByRole('group', { name: 'Who talks to what' });
	await sankey.getByRole('button', { name: /^Voice and video/ }).focus();
	await page.keyboard.press('ArrowRight');
	const said = block(page, 'Who talks to what').getByRole('status');
	await expect(said).toContainText('Enter narrows to it.');
	expect((await said.boundingBox())?.width).toBeGreaterThan(100);
});
