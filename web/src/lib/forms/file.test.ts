import { expect, test } from 'vitest';
import { readText, tooLarge } from './file.ts';

test('a file that is not UTF-8 is refused, and not read with holes', async () => {
	expect(await readText(new Blob(['prefix,site\n192.0.2.0/24,Zürich']))).toEqual({
		text: 'prefix,site\n192.0.2.0/24,Zürich'
	});
	const marked = '\ufefflabel,range'; // as a spreadsheet writes it
	expect(await readText(new Blob([marked]))).toEqual({ text: marked });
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
