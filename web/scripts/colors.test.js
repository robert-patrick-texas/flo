import { expect, test } from 'vitest';
import { css, faint, read } from './colors.js';

test('charts.css is what scripts/colors.js makes', () => {
	expect(read('src/lib/charts.css')).toBe(css());
});

test('every chart color is seen on every theme, and so are the words on it', () => {
	expect(faint(read('static/themes/themes.css'))).toEqual([]);
});
