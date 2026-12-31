/** The server as an end of the Sankey and as a row or a column of the heatmap. */
import { expect, test } from '@playwright/test';
import type { components } from '../src/lib/api/schema.d.ts';
import { bodies, open, panel, quiet } from './open.ts';

type Schema = components['schemas'];

test('the Sankey and the heatmap have the server beside what flo counts by server', async ({
	page
}) => {
	const asked = bodies<Schema['Query']>(page, '/query');
	const refused: string[] = [];
	page.on('response', (r) => void (r.status() === 422 && refused.push(r.url())));
	const has = (label: string) =>
		page.getByLabel(label, { exact: true }).locator('option', { hasText: /server/i });
	await open(page, '/explore/sankey');
	await page.getByLabel('Near end').selectOption('Server');
	await page.getByLabel('Other end').selectOption('Other end: server');
	await expect(page.locator('main')).toContainText('Payroll');
	await expect(page.getByLabel('Middle').locator('option')).toHaveText(['Application']);
	await page.getByLabel('Near end').selectOption('Site');
	await page.getByLabel('Other end').selectOption('Other end: network');
	await page.getByLabel('Middle').selectOption('Service');
	await expect(has('Near end')).toHaveCount(0);
	await expect(has('Other end')).toHaveCount(0);
	await open(page, '/explore/heatmap?rows=near.server&cols=near.host');
	await expect(panel(page, 'Server by application')).toContainText('Payroll');
	await expect(page.getByLabel('Columns').locator('option', { hasText: 'Host' })).toHaveCount(0);
	await page.getByLabel('Rows').selectOption('Site');
	await page.getByLabel('Columns').selectOption('Host');
	await expect(has('Rows')).toHaveCount(0);
	await open(page, '/explore/heatmap?rows=near.site&is=label:101');
	await expect(has('Rows')).toHaveCount(0);
	await expect(has('Columns')).toHaveCount(0);
	await quiet(page);
	expect(asked.some((q) => q.group_by?.includes('near.server'))).toBe(true);
	expect(refused).toEqual([]);
});

test('Over time and Compare have the server, but not beside what flo does not count by server', async ({
	page
}) => {
	const asked = bodies<Schema['Query']>(page, '/query');
	const refused: string[] = [];
	page.on('response', (r) => void (r.status() === 422 && refused.push(r.url())));
	for (const [path, name] of [
		['/explore/time', 'Traffic by server'],
		['/explore/compare', 'Changed most, by amount']
	] as const) {
		asked.length = 0;
		await open(page, `${path}?by=near.server`);
		const by = page.getByLabel('By', { exact: true }).first();
		await expect(by).toHaveValue('near.server');
		await expect(panel(page, name)).toContainText('Payroll');
		await quiet(page);
		expect(asked.some((q) => q.group_by?.join() === 'near.server')).toBe(true);
		await open(page, `${path}?by=near.server&is=label:101`);
		await expect(by).toHaveValue('app');
		await expect(by.locator('option', { hasText: /server/i })).toHaveCount(0);
		await quiet(page);
	}
	expect(refused).toEqual([]);
});
