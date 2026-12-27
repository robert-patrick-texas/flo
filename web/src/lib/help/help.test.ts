import { readdirSync, readFileSync, existsSync } from 'node:fs';
import { describe, expect, it } from 'vitest';
import { HELP, helpFor } from './texts.ts';
import { toolLinks } from './tools.ts';

const here = new URL('../../routes', import.meta.url).pathname;
const guide = new URL('../../../../docs/guide/', import.meta.url).pathname;
const routes = readdirSync(here, { recursive: true, encoding: 'utf8' })
	.filter((f) => f.endsWith('+page.svelte'))
	.map((f) => '/' + f.replace(/\/?\+page\.svelte$/, ''));
/** Pages for one moment only: nobody needs help there. */
const WITHOUT = ['/', '/login', '/parts', '/s'];

describe('the help of a page', () => {
	it('is there for every page', () => {
		expect(routes.length).toBeGreaterThan(20);
		const without = (r: string): boolean =>
			WITHOUT.some((w) => r === w || (r.startsWith(`${w}/`) && w !== '/'));
		expect(routes.filter((r) => !without(r) && !helpFor(r))).toEqual([]);
	});
	it('is short', () => {
		for (const h of Object.values(HELP)) {
			expect(h.tips.length).toBeLessThanOrEqual(4);
			for (const text of [h.what, ...h.tips])
				for (const sentence of text.split(/[.:] /))
					expect(sentence.split(' ').length, sentence).toBeLessThanOrEqual(25);
		}
	});
	it('leads to a page of the guide', () => {
		for (const h of Object.values(HELP))
			expect(existsSync(`${guide}${h.guide}.md`), h.guide).toBe(true);
	});
	it('takes the text of the path above', () => {
		expect(helpFor('/admin/routers/[id]')?.title).toBe('Admin');
		expect(helpFor('/explore/compare')?.title).toBe('Two periods');
		expect(helpFor('/made-up')).toBeUndefined();
	});
	it('says how to put a dashboard on a wall', () => {
		for (const word of ['`/wall`', 'Admin, Tokens', 'A wall screen', '20 seconds', 'space bar'])
			expect(readFileSync(`${guide}dashboards.md`, 'utf8')).toContain(word);
	});
	it('shows each picture that the guide has', () => {
		for (const file of readdirSync(guide).filter((f) => f.endsWith('.md')))
			for (const [, picture] of readFileSync(guide + file, 'utf8').matchAll(
				/\]\((pictures\/[^)]+)\)/g
			))
				expect(existsSync(guide + picture), `${file}: ${picture}`).toBe(true);
	});
});

describe('links to the other tools', () => {
	const links = {
		vakr_router: 'https://vakr.example.com/devices?name={name}',
		vakr_interface: 'https://vakr.example.com/devices?name={name}&interface={interface}',
		hirdir_site: 'https://hirdir.example.com/sites/{code}'
	};
	it('fill in the name', () => {
		expect(toolLinks(links, { kind: 'router', name: 's01 & r01' })).toEqual([
			{ tool: 'vakr', href: 'https://vakr.example.com/devices?name=s01%20%26%20r01' }
		]);
		expect(
			toolLinks(links, { kind: 'interface', name: 'Te0/0/1', router: 's01-wan-r01' })[0]?.href
		).toBe('https://vakr.example.com/devices?name=s01-wan-r01&interface=Te0%2F0%2F1');
		expect(toolLinks(links, { kind: 'site', name: 'Site 1', code: 'S01' })).toEqual([
			{ tool: 'hirdir', href: 'https://hirdir.example.com/sites/S01' }
		]);
	});
	it('are not there without an address, and never run a script', () => {
		expect(toolLinks(undefined, { kind: 'router', name: 'a' })).toEqual([]);
		expect(
			toolLinks({ vakr_router: 'javascript:alert(1)' }, { kind: 'router', name: 'a' })
		).toEqual([]);
	});
});
