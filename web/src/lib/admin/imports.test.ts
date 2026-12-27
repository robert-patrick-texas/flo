import { readFileSync } from 'node:fs';
import { expect, test } from 'vitest';
import { readText, tooLarge } from './file.ts';
import { changed, KINDS } from './imports.ts';
import { choices } from './lists.ts';
import { isHere, SECTIONS } from './sections.ts';

test('a file that is not UTF-8 is refused, and not read with holes', async () => {
	expect(await readText(new Blob(['prefix,site\n192.0.2.0/24,Zürich']))).toEqual({
		text: 'prefix,site\n192.0.2.0/24,Zürich'
	});
	const latin1 = new Blob([new Uint8Array([0x5a, 0xfc, 0x72])]);
	expect(await readText(latin1)).toHaveProperty('wrong', expect.stringContaining('not UTF-8'));
	expect(await readText(new Blob([]))).toEqual({ wrong: 'This file is empty.' });
});

test('a file over the limit is refused before it is read', async () => {
	const large = { size: 32 * 1024 * 1024 + 1 } as Blob;
	expect(await readText(large)).toHaveProperty('wrong', expect.stringContaining('32 MB'));
});

test('a file counts as large as it is sent: a quote and a line end take two bytes', async () => {
	expect(tooLarge('"\n', 6)).toBe(false);
	expect(tooLarge('"\n', 5)).toBe(true);
	expect(tooLarge('é', 3)).toBe(true);
	const quotes = new Blob(['"'.repeat(17 * 1024 * 1024)]);
	expect(await readText(quotes)).toHaveProperty('wrong', expect.stringContaining('as it is sent'));
});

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
	expect(named).toHaveLength(8);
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
