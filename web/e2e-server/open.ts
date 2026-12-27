/** What the test of packaging/tests/pilot.sh left for the browser, and how to sign in to a real flo. */
import { expect, type Page } from '@playwright/test';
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
	/** The host with the most traffic: the scenario planted it. */
	busy: string;
};

const stamp = (at: string): string => at.slice(0, 16).replace(/[-:]/g, '');
/** The hour of the made-up flows, as it stands in the address of a page. */
export const HOUR = `t=${stamp(pilot.from)}/${stamp(pilot.to)}`;

/** Any script error, and anything that the content policy of flo-api refuses, fails the test. So does an answer that is an error. */
export function watch(page: Page): string[] {
	const wrong: string[] = [];
	page.on('pageerror', (e) => void wrong.push(`the page says: ${e.message}`));
	page.on('console', (m) => {
		if (m.type() === 'error' && !m.text().startsWith('Failed to load resource'))
			wrong.push(`the console says: ${m.text()}`);
	});
	page.on('response', (r) => {
		if (r.status() >= 400)
			void r.text().then(
				(text) =>
					wrong.push(`${r.status()} ${r.request().method()} ${r.url()}: ${text.slice(0, 300)}`),
				() => wrong.push(`${r.status()} ${r.url()}`)
			);
	});
	return wrong;
}

export async function signIn(page: Page, to = '/', name = pilot.name): Promise<void> {
	await page.goto('/login?to=' + encodeURIComponent(to));
	await page.getByLabel('Name', { exact: true }).fill(name);
	await page.getByLabel('Password', { exact: true }).fill(pilot.password);
	await page.getByRole('button', { name: 'Sign in' }).click();
	await expect(page.getByRole('button', { name: 'Sign in' })).toHaveCount(0);
}

export const settled = (page: Page): Promise<void> =>
	expect(page.locator('[aria-busy="true"]')).toHaveCount(0);
export const panel = (page: Page, name: string) => page.getByRole('region', { name, exact: true });
