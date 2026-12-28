import { expect, test } from 'vitest';
import { daysIn } from './kept.ts';

test('the time is the one in force, and never a guess', () => {
	const other = { key: 'retention.flow_days', value: '10' };
	expect(daysIn([other, { key: 'retention.audit_days', value: '730' }])).toBe('730 days');
	expect(daysIn([other])).toBeUndefined();
	expect(daysIn([])).toBeUndefined();
	expect(daysIn(undefined)).toBeUndefined();
});
