import { expect, test } from 'vitest';
import { everyPage } from './all.ts';

const response = new Response();
const pages = (n: number) => (at: { cursor?: string }) => {
	const i = Number(at.cursor ?? 0);
	// The last one of each page stands on the next page too: someone added one meanwhile.
	const items = [{ id: i }, { id: i + 1 }];
	return Promise.resolve({
		data: { items, total: n + 1, ...(i + 1 < n ? { next: String(i + 1) } : {}) },
		response
	});
};

test('every page, and each thing once', async () => {
	const { data } = await everyPage(pages(3));
	expect(data?.items.map((x) => x.id)).toEqual([0, 1, 2, 3]);
	expect(data?.cut).toBe(false);
});

test('a list without an end stops, and says so', async () => {
	const { data } = await everyPage(pages(5000));
	expect(data?.items).toHaveLength(11);
	expect(data?.cut).toBe(true);
	expect(data?.total).toBe(5001);
});

test('one page that fails fails the list: half of it would look like all of it', async () => {
	const error = { title: 'away' };
	const { data, error: said } = await everyPage((at) =>
		at.cursor ? Promise.resolve({ error, response }) : pages(3)(at)
	);
	expect(data).toBeUndefined();
	expect(said).toBe(error);
});
