import { expect, test } from 'vitest';
import { csv, fileName } from './csv.ts';

test('a cell never becomes a formula, and no data is empty', () => {
	expect(
		csv([
			['Site', 'In'],
			['=cmd()', null],
			['a "b", c', -5]
		])
	).toBe('Site,In\r\n\'=cmd(),\r\n"a ""b"", c",-5\r\n');
	expect(csv([['@sum', '+1', '-1']])).toBe("'@sum,'+1,'-1\r\n");
});

test('a file has a plain name', () => {
	expect(fileName('Who talks to what?')).toBe('flo-who-talks-to-what');
});
