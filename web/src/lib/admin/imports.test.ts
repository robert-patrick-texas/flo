import { readFileSync } from 'node:fs';
import { expect, test } from 'vitest';
import { changed, KINDS, stateOf, waits } from './imports.ts';
import { choices } from './lists.ts';
import { isDemo, isHere, SECTIONS } from './sections.ts';

test('a change names only the fields that differ', () => {
	expect(changed({ site: 'S01', scope: 'private' }, { site: 'S02', scope: 'private' })).toEqual([
		'site: S02, was S01'
	]);
	expect(changed(undefined, { site: 'S01' })).toEqual(['site: S01']);
	expect(changed({ site: 'S01' }, undefined)).toEqual(['site: was S01']);
	expect(changed({ on: true }, { on: false })).toEqual(['on: false, was true']);
	expect(changed({ a: '' }, {})).toEqual([]);
});

test('what a thing has now stays a choice, also when the list does not have it', () => {
	const list = { items: [{ id: 101, name: 'West' }] };
	const names = (now?: { id: number; name: string }): string[] =>
		choices(list, (x) => x.name, 'None', now).map((c) => c.name);
	expect(names()).toEqual(['None', 'West']);
	expect(names({ id: 101, name: 'West' })).toEqual(['None', 'West']);
	expect(names({ id: 109, name: 'Closed' })).toEqual(['None', 'Closed', 'West']);
});

test('the columns that the page names are those of the contract', () => {
	const text = readFileSync(new URL('../../../../contract/csv.md', import.meta.url), 'utf8');
	const files = new Map(
		text.split('\n').flatMap((line) => {
			const [, file, columns] =
				/^\| `([\w-]+)` \| ((?:\*{0,2}`\w+`\*{0,2}(?:, )?)+) \|$/.exec(line) ?? [];
			return file && columns ? [[file, columns.replace(/[`*]/g, '')] as const] : [];
		})
	);
	const named = KINDS.filter((k) => k.columns !== '');
	expect(named).toHaveLength(10);
	for (const k of named) expect(k.columns, k.value).toBe(files.get(k.value));
});

test('one entry of the menu is the open one', () => {
	const at = (path: string): string[] =>
		SECTIONS.flatMap((s) => s.pages)
			.filter((p) => isHere(path, p.href))
			.map((p) => p.name);
	expect(at('/admin')).toEqual(['Collector health']);
	expect(at('/admin/routers/301')).toEqual(['Routers']);
	expect(at('/admin/imports/12')).toEqual(['Imports']);
});

test('only a plan that needs a yes waits for one', () => {
	const plan = { kind: 'sites', state: 'planned' as const };
	const large = { ...plan, needs_approval: 'It would remove 8% of the sites.' };
	expect([plan, large, { ...plan, kind: 'source' }].map(waits)).toEqual([false, true, true]);
	expect([plan, large].map((x) => stateOf(x).name)).toEqual(['Planned', 'Waits for a yes']);
	expect(waits({ ...large, state: 'applied' })).toBe(false);
});

test('during the demo the pages of Admin show the demo, but for the people of flo', () => {
	expect(['/admin', '/admin/places', '/admin/routers/301', '/admin/settings'].every(isDemo)).toBe(
		true
	);
	expect(['/admin/users', '/admin/tokens', '/admin/audit'].some(isDemo)).toBe(false);
});
