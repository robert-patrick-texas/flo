import { afterEach, beforeEach, expect, test, vi } from 'vitest';
import { notices } from './notices.svelte.ts';

const link = { href: '/api/v1/exports/1/file', text: 'Download' };
const texts = (): string[] => notices.list.map((n) => n.text);
beforeEach(() => void vi.useFakeTimers());
afterEach(() => {
	notices.list = [];
	vi.useRealTimers();
});

test('a message with a link stays while others come and go', () => {
	notices.say('ready', { link });
	notices.say('failed', { bad: true });
	for (let i = 1; i <= 6; i++) notices.say(`copied ${i}`);
	expect(texts()).toEqual(['ready', 'failed', 'copied 5', 'copied 6']);
	vi.runAllTimers();
	expect(texts()).toEqual(['ready', 'failed']);
	for (let i = 1; i <= 6; i++) notices.say(`failed ${i}`, { bad: true });
	expect(texts()).toEqual(['ready', 'failed 4', 'failed 5', 'failed 6']);
});

test('the list has a limit, whatever is in it', () => {
	for (let i = 1; i <= 6; i++) notices.say(`ready ${i}`, { link });
	expect(texts()).toEqual(['ready 3', 'ready 4', 'ready 5', 'ready 6']);
});
