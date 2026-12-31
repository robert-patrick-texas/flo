import { afterEach, beforeEach, expect, test, vi } from 'vitest';
import { api } from '../api/client.ts';
import { notices } from '../state/notices.svelte.ts';
import { exportAll } from './exports.ts';

const job = (state: string, more = {}) =>
	({
		data: {
			id: 7,
			state,
			progress: 0,
			file_name: 'flo-flows.csv',
			rows: 1200,
			bytes: 9,
			expires_at: '',
			...more
		},
		response: new Response(null, { status: 200 })
	}) as never;
const ask = { query: { view: 'counted', kind: 'total', time: { last: '1h' } } } as const;

beforeEach(() => {
	vi.useFakeTimers();
	notices.list = [];
});
afterEach(() => {
	vi.useRealTimers();
	vi.restoreAllMocks();
});

test('a file that is ready is offered', async () => {
	vi.spyOn(api, 'POST').mockResolvedValue(job('waiting'));
	vi.spyOn(api, 'GET').mockResolvedValueOnce(job('running')).mockResolvedValueOnce(job('done'));
	const done = exportAll(ask);
	await vi.advanceTimersByTimeAsync(5000);
	await done;
	expect(notices.list).toMatchObject([
		{ text: 'flo-flows.csv is ready: 1,200 rows.', link: { text: 'Download' } }
	]);
});

test('a file with one row has no "1 rows"', async () => {
	vi.spyOn(api, 'POST').mockResolvedValue(job('done', { rows: 1 }));
	await exportAll(ask);
	expect(notices.list).toMatchObject([{ text: 'flo-flows.csv is ready: 1 row.' }]);
});

test('a file that failed says why', async () => {
	vi.spyOn(api, 'POST').mockResolvedValue(
		job('failed', { error: 'The space for exports is used up.' })
	);
	await exportAll(ask);
	expect(notices.list).toMatchObject([{ bad: true, text: 'The space for exports is used up.' }]);
});

test('the page stops looking after half an hour, and never looks more than once in some seconds', async () => {
	vi.spyOn(api, 'POST').mockResolvedValue(job('waiting'));
	const look = vi.spyOn(api, 'GET').mockResolvedValue(job('running'));
	const done = exportAll(ask);
	await vi.advanceTimersByTimeAsync(31 * 60_000);
	await done;
	expect(notices.list).toMatchObject([{ bad: true }]);
	expect(look.mock.calls.length).toBeLessThan(400);
});

test('four messages at most, and a good one goes by itself', async () => {
	for (let i = 0; i < 6; i++) notices.say(`message ${i}`, { bad: i === 5 });
	expect(notices.list.map((n) => n.text)).toEqual([
		'message 2',
		'message 3',
		'message 4',
		'message 5'
	]);
	await vi.advanceTimersByTimeAsync(9000);
	expect(notices.list.map((n) => n.text)).toEqual(['message 5']);
});

test('one lost look does not end the wait, and a refusal does', async () => {
	const says = (status: number) =>
		({
			error: { status, title: 'No.', next: 'Wait.' },
			response: new Response(null, { status })
		}) as never;
	vi.spyOn(api, 'POST').mockResolvedValue(job('waiting'));
	const look = vi
		.spyOn(api, 'GET')
		.mockRejectedValueOnce(new TypeError('network'))
		.mockResolvedValueOnce(says(429))
		.mockResolvedValueOnce(says(503))
		.mockResolvedValueOnce(job('done'));
	let done = exportAll(ask);
	await vi.advanceTimersByTimeAsync(20_000);
	await done;
	expect(notices.list).toMatchObject([{ bad: false, link: { text: 'Download' } }]);
	notices.list = [];
	look.mockReset().mockResolvedValue(says(404));
	done = exportAll(ask);
	await vi.advanceTimersByTimeAsync(20_000);
	await done;
	expect(look).toHaveBeenCalledTimes(1);
	expect(notices.list).toMatchObject([{ bad: true, text: 'No. Wait.' }]);
});
