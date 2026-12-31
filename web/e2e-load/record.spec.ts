/**
 * What each page asks, for the load test of the pages (tests/load/pages_test.go). It opens every page against the mock API and writes
 * ../tests/load/pages.json. The mock API answers each question after four seconds, so what a page asks at once goes out together, and
 * what waits for an answer goes out with the next step.
 *
 * To add a page, put it into PAGES, and run make load-pages.
 */
import { expect, test, type Page } from '@playwright/test';
import { writeFileSync } from 'node:fs';
import { HOME, open } from '../e2e/open.ts';

/** A name in braces is a thing of the network. The load test takes another one for each person. */
const PAGES: readonly (readonly [name: string, path: string])[] = [
	['Explore', '/explore'],
	['Explore, the past 7 days', '/explore?t=7d'],
	['Explore, a site', '/explore?is=site:{site}'],
	['Explore, a group', '/explore?is=group:{group}'],
	['Explore, a label', '/explore?is=label:{label}'],
	['Explore, an organization', '/explore?is=organization:{organization}'],
	['Top talkers', '/explore/talkers'],
	['Top talkers of a site', '/explore/talkers?is=site:{site}'],
	['Conversations of a site', '/explore/conversations?is=site:{site}'],
	['A site', '/sites/{site}'],
	['A host', '/hosts/{host}'],
	['Internet', '/insight/internet'],
	['Capacity', '/insight/capacity'],
	['Relationships', '/insight/relationships'],
	['Security', '/insight/security'],
	['Security, patterns', '/insight/security?view=patterns'],
	['A dashboard', '/dashboards/{dashboard}'],
	['A wall', '/wall/{dashboard}']
];

interface Question {
	step: number;
	method: string;
	path: string;
	body?: unknown;
}

async function first(page: Page, path: string): Promise<string> {
	const list = (await (await page.request.get(`${HOME}/api/v1${path}`)).json()) as {
		items: { id: number; key?: string }[];
	};
	const board = list.items.find((x) => x.key === 'network-today');
	return String((board ?? list.items[0])?.id);
}

/** The things of the mock API, by the name that stands for them in PAGES. */
const things = async (page: Page): Promise<Record<string, string>> => ({
	site: await first(page, '/sites?find=S14'),
	group: await first(page, '/groups'),
	label: await first(page, '/labels'),
	organization: await first(page, '/organizations'),
	dashboard: await first(page, '/dashboards?limit=1000'),
	host: '198.18.0.10'
});

const TOGETHER = 2000; // ms. Questions of one step go out within this time

async function questions(page: Page, path: string): Promise<Question[]> {
	const seen: Question[] = [];
	const waiting = new Set<unknown>();
	let step = 0;
	let last = 0;
	page.on('request', (r) => {
		const url = new URL(r.url());
		if (!url.pathname.startsWith('/api/v1/') || url.pathname.endsWith('/live')) return;
		waiting.add(r);
		if (Date.now() - last > TOGETHER) step++;
		last = Date.now();
		const body = r.postData();
		seen.push({
			step,
			method: r.method(),
			path: url.pathname.replace('/api/v1', '') + url.search,
			...(body ? { body: JSON.parse(body) as unknown } : {})
		});
	});
	page.on('requestfinished', (r) => void waiting.delete(r));
	page.on('requestfailed', (r) => void waiting.delete(r));
	await open(page, path, { scene: 'state=slow' });
	await expect(async () => {
		expect(waiting.size).toBe(0);
		await page.waitForTimeout(TOGETHER);
		expect(waiting.size).toBe(0);
	}).toPass({ timeout: 90_000 });
	return seen;
}

test('what each page asks', async ({ browser }) => {
	test.setTimeout(1_200_000);
	const start = await browser.newPage();
	const names = await things(start);
	await start.close();
	const record = async ([name, path]: (typeof PAGES)[number]) => {
		const context = await browser.newContext({ viewport: { width: 1440, height: 3000 } });
		const at = path.replaceAll(/\{(\w+)\}/g, (_, thing: string) => names[thing] ?? '');
		const asked = await questions(await context.newPage(), at);
		await context.close();
		expect(asked.length, name).toBeGreaterThan(2);
		const used = [...path.matchAll(/\{(\w+)\}/g)].map((m) => m[1] ?? '');
		let text = JSON.stringify(asked);
		// The IDs of the mock API give their place to the names.
		for (const thing of used)
			text = text
				.replaceAll(`"${names[thing]}"`, `"{${thing}}"`)
				.replaceAll(new RegExp(`([/=])${names[thing]}(?=["/?&])`, 'g'), `$1{${thing}}`);
		console.log(`${name}: ${asked.length} questions in ${asked.at(-1)?.step} steps`);
		return { name, path, questions: JSON.parse(text) as unknown };
	};
	const pages = [];
	for (let i = 0; i < PAGES.length; i += 4)
		pages.push(...(await Promise.all(PAGES.slice(i, i + 4).map(record))));
	writeFileSync('../tests/load/pages.json', JSON.stringify(pages, null, '\t') + '\n');
});
