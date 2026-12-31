/** What the test of packaging/tests/pilot.sh left for the browser, and how to sign in to a real flo. */
import { expect, type Page, type Request } from '@playwright/test';
import { readFileSync } from 'node:fs';

const folder = process.env.FLO_PILOT;
if (!folder)
	throw new Error('run packaging/tests/run.sh pilot: it makes the server for these tests');
const read = (name: string): unknown => JSON.parse(readFileSync(`${folder}/${name}`, 'utf8'));

interface Amount {
	bytes: number;
	packets: number;
	flows: number;
}
export const truth = read('truth.json') as {
	total: Amount;
	hosts: Record<string, { in: Amount; out: Amount }>;
};
export const pilot = read('pilot.json') as {
	from: string;
	to: string;
	name: string;
	password: string;
	/** The host that sent the most: the scenario planted it. */
	busy: string;
	/** The number of the server Payroll. The demo has another one. */
	server?: string;
};

const stamp = (at: string): string => at.slice(0, 16).replace(/[-:]/g, '');
/** The hour of the made-up flows, as it stands in the address of a page. */
export const HOUR = `t=${stamp(pilot.from)}/${stamp(pilot.to)}`;

/**
 * Any script error, anything that the content policy of flo-api refuses, and any answer that is an error stand in wrong. quiet waits
 * until every question of the page has its answer.
 */
export function watch(page: Page): { wrong: string[]; quiet: () => Promise<void> } {
	const wrong: string[] = [];
	const open = new Set<Request>();
	page.on('pageerror', (e) => void wrong.push(`the page says: ${e.message}`));
	page.on('console', (m) => {
		if (m.type() === 'error' && !m.text().startsWith('Failed to load resource'))
			wrong.push(`the console says: ${m.text()}`);
	});
	page.on('request', (r) => {
		if (r.url().includes('/api/v1/') && !r.url().endsWith('/live')) open.add(r);
	});
	page.on('requestfailed', (r) => void open.delete(r)); // the page left before the answer
	page.on('requestfinished', async (r) => {
		const answer = await r.response();
		// Before the sign-in, the page asks who is there, and nobody is.
		const nobody = answer?.status() === 401 && r.url().endsWith('/api/v1/session');
		if (answer && answer.status() >= 400 && !nobody)
			wrong.push(
				`${answer.status()} ${r.method()} ${r.url()}: ${(await answer.text().catch(() => '')).slice(0, 300)}`
			);
		open.delete(r);
	});
	const quiet = async (): Promise<void> => {
		await settled(page);
		await expect.poll(() => [...open].map((r) => r.url())).toEqual([]);
		await settled(page);
	};
	return { wrong, quiet };
}

export async function signIn(page: Page, to = '/', name = pilot.name): Promise<void> {
	await page.goto('/login?to=' + encodeURIComponent(to));
	await page.getByLabel('Name', { exact: true }).fill(name);
	await page.getByLabel('Password', { exact: true }).fill(pilot.password);
	await page.getByRole('button', { name: 'Sign in' }).click();
	await expect(page).not.toHaveURL(/\/login/);
}

const settled = (page: Page): Promise<void> =>
	expect(page.locator('[aria-busy="true"]')).toHaveCount(0);
export const panel = (page: Page, name: string) => page.getByRole('region', { name, exact: true });
