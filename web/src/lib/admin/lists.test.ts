import { readFileSync } from 'node:fs';
import { expect, test } from 'vitest';
import { sorted } from '../table/sort.ts';
import { addressOrder, choices, chosenWords, MOST_SITES } from './lists.ts';

test('what is stored stays a choice, also when only its ID is known', () => {
	const list = { items: [{ id: 1, name: 'One' }] };
	const values = (id: number | null | undefined): string[] =>
		choices(list, (t) => t.name, 'None', { id }).map((c) => c.value);
	expect(values(9)).toEqual(['', '9', '1']);
	expect(values(1)).toEqual(['', '1']);
	expect(values(null)).toEqual(['', '1']);
	expect(choices(undefined, () => '', undefined, { id: 9 })).toEqual([
		{ value: '9', name: 'The one that it has now' }
	]);
});

test('a form takes as many sites as the contract', () => {
	const contract = JSON.parse(
		readFileSync(new URL('../../../../contract/openapi.json', import.meta.url), 'utf8')
	) as {
		components: {
			schemas: Record<string, { properties?: Record<string, { maxItems?: number }> }>;
		};
	};
	const most = (schema: string, field: string): number | undefined =>
		contract.components.schemas[schema]?.properties?.[field]?.maxItems;
	expect(MOST_SITES).toEqual({
		behind_ids: most('SiteInput', 'behind_ids'),
		only_sites: most('RoleChange', 'only_sites')
	});
});

test('one change takes 1,000 rows', () => {
	expect(chosenWords(0, 'router')).toBe('Choose routers first.');
	expect(chosenWords(1000, 'router')).toBe('1,000 chosen');
	expect(chosenWords(1001, 'router')).toContain('takes 1,000 at most');
});

test('addresses sort by their value, and a range before those inside it', () => {
	const right = [
		'192.0.2.0/24',
		'192.0.2.0/25',
		'192.0.2.9/32',
		'192.0.2.10',
		'198.51.100.0/24',
		'2001:db8::/32',
		'2001:db8:a::/48',
		'2001:db8:10::/48'
	];
	expect(sorted(right.toReversed(), addressOrder, false)).toEqual(right);
});
