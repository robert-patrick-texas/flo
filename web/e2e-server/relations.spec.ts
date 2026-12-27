/** Relationships on a real flo: the matrices add up to the truth file, and so do the hosts of the graph. */
import { expect, test, type Page } from '@playwright/test';
import type { components } from '../src/lib/api/schema.d.ts';
import { HOUR, panel, pilot, signIn, truth, watch } from './open.ts';

type Schema = components['schemas'];
const HERE = '/insight/relationships';

/** The bodies of the answers of a route, as they come. */
function answersOf<T>(page: Page, route: string): T[] {
	const got: T[] = [];
	page.on('response', (r) => {
		// A page that is left takes the body of its last answer with it.
		if (r.url().endsWith(route) && r.ok())
			void r.json().then(
				(a: T) => got.push(a),
				() => undefined
			);
	});
	return got;
}

test('every matrix holds all traffic of the hour, for a read-only account', async ({ page }) => {
	test.setTimeout(120_000);
	const { wrong, quiet } = watch(page);
	const answers = answersOf<Schema['Answer']>(page, '/api/v1/query');
	await signIn(page, `${HERE}?${HOUR}&m=bytes`, 'reader');
	for (const [view, field] of [
		['sites', 'site'],
		['regions', 'region'],
		['groups', 'group'],
		['organizations', 'organization']
	]) {
		await page.goto(`${HERE}?${HOUR}&m=bytes&view=${view}`);
		await expect(page.getByRole('heading', { level: 1 })).toContainText('share the most');
		await quiet();
		const matrix = answers.findLast((a) => a.columns[0] === `src.${field}`);
		const sum = matrix?.rows.reduce((s, r) => s + (r.in ?? 0) + (r.out ?? 0), 0);
		expect(sum, view).toBe(truth.total.bytes);
	}
	await page.goto(`${HERE}?${HOUR}`);
	await panel(page, 'From site to site')
		.getByRole('button', { name: /^More sites/ })
		.click();
	await quiet();
	const large = answers.findLast((a) => a.columns[0] === 'src.site');
	expect(large?.rows.length).toBeGreaterThan(5000);
	expect(wrong).toEqual([]);
});

test('the graph of the busiest host has the bytes of the truth file, and opens the next one', async ({
	page
}) => {
	const { wrong, quiet } = watch(page);
	const graphs = answersOf<Schema['Graph']>(page, '/relations/graph');
	await signIn(page, `${HERE}?${HOUR}&view=hosts`);
	await panel(page, 'Busiest hosts')
		.getByRole('button', { name: new RegExp('^' + pilot.busy.replaceAll('.', '\\.')) })
		.click();
	await expect(panel(page, 'Who talks to whom').locator('canvas')).toBeVisible();
	await quiet();
	const own = truth.hosts[pilot.busy];
	const list = panel(page, 'The hosts in it');
	expect(graphs.at(-1)?.nodes[0]).toMatchObject({
		id: pilot.busy,
		site: { name: 'S14' },
		bytes: (own?.in.bytes ?? 0) + (own?.out.bytes ?? 0)
	});
	await list
		.getByRole('button', { name: /^Open / })
		.first()
		.click();
	await expect.poll(() => graphs.at(-1)?.nodes.filter((n) => n.open).length).toBe(2);
	const graph = graphs.at(-1);
	for (const n of graph?.nodes.filter((n) => n.open) ?? []) {
		const links = graph?.links.filter((l) => l.from === n.id || l.to === n.id) ?? [];
		expect(
			links.reduce((s, l) => s + l.bytes, 0),
			n.id
		).toBe(n.bytes);
	}
	await quiet();
	expect(wrong).toEqual([]);
});
