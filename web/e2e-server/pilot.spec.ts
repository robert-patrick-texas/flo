/** M2: from the headline to the conversation of the planted host, with the totals of the truth file. */
import { expect, test } from '@playwright/test';
import type { components } from '../src/lib/api/schema.d.ts';
import { words } from '../src/lib/format.ts';
import { HOUR, panel, pilot, settled, signIn, truth, watch } from './open.ts';

type Answer = components['schemas']['Answer'];
const both = (t: Answer['total']): number => (t.in ?? 0) + (t.out ?? 0);

test('from the headline to the conversation of the busiest host', async ({ page }) => {
	const wrong = watch(page);
	const totals: number[] = [];
	page.on('response', (r) => {
		if (!r.url().endsWith('/api/v1/query') || !r.ok()) return;
		const asked = r.request().postDataJSON() as components['schemas']['Query'];
		if (
			asked.kind === 'series' &&
			asked.group_by?.join() === 'app' &&
			!asked.selection?.length &&
			!asked.compare
		)
			void r.json().then((a: Answer) => totals.push(both(a.total)));
	});
	await signIn(page, `/explore?${HOUR}&m=bytes`);

	// The total of the page is that of the truth file, to the byte. The command line said the same before.
	await expect(page.getByRole('heading', { level: 1 })).toContainText('All sites:');
	await expect.poll(() => totals.at(-1)).toBe(truth.total.bytes);
	const lead = page.locator('.hero .lead');
	await expect(lead).toContainText(' in all.');
	const [into, out] = ((await lead.textContent()) ?? '').match(/[\d.]+ [kMGTP]?B/g) ?? [];
	expect(into && out).toBeTruthy();

	const host = truth.hosts[pilot.busy];
	if (!host) throw new Error('the truth does not know the busiest host');
	const hosts = panel(page, 'Busiest hosts');
	const first = hosts.getByRole('button', {
		name: new RegExp('^' + pilot.busy.replaceAll('.', '\\.'))
	});
	await expect(first).toContainText(words(host.in.bytes + host.out.bytes, 'bytes'));
	await first.click();
	await expect(page.getByRole('heading', { level: 1 })).toContainText('Backup');
	await page.getByRole('link', { name: 'This address', exact: true }).click();
	await expect(panel(page, pilot.busy)).toContainText('DC1');

	// The largest conversation is the planted one: a PC of S14.
	const talks = panel(page, 'Conversations');
	const largest = talks.getByRole('row').nth(1);
	await expect(largest).toContainText('Backup');
	await expect(largest).toContainText('S14');
	await expect(largest).toContainText(words(200e9, 'bytes'));
	await largest.getByRole('button', { name: /router/ }).click();
	await expect(page.getByRole('dialog')).toContainText('s14-wan-r01');
	await settled(page);
	expect(wrong).toEqual([]);
});

test('the hour is complete, and every router was sending', async ({ page }) => {
	const wrong = watch(page);
	await signIn(page, `/quality?${HOUR}`);
	await settled(page);
	await expect(page.locator('main')).not.toContainText('Not known');
	await expect(page.locator('main')).toContainText('100%');
	expect(wrong).toEqual([]);
});
