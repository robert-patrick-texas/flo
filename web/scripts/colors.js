/**
 * The chart colors of flo, for each shared theme. Writes src/lib/charts.css and checks each color against the surface
 * that charts stand on:  node scripts/colors.js
 *
 * Slots: 1 blue, 2 orange, 3 green, 4 yellow, 5 purple, 6 teal, 7 red, 8 lime, 0 unclassified, 9 all the others.
 */
import { readFileSync, writeFileSync } from 'node:fs';

const APP = {
	light:
		'1:#1f6fe5 2:#dd5408 3:#109a4b 4:#b98600 5:#8a3ffc 6:#007c9b 7:#d92d20 8:#6d9600 0:#73808b 9:#46525e',
	dark: '1:#4a90f0 2:#ea7528 3:#27b562 4:#d9a81c 5:#a27df2 6:#1cabc8 7:#ee5350 8:#92b52a 0:#7e8f9c 9:#b6c2cc',
	lightcb:
		'1:#1c72d4 2:#c84c0c 3:#00806a 4:#be8400 5:#6a4ce2 6:#b0307a 7:#d02a2b 8:#007f15 0:#68757a 9:#3d474d',
	darkcb:
		'1:#338ced 2:#e76624 3:#00a888 4:#d28e05 5:#9887ef 6:#c2417f 7:#eb6263 8:#0aac23 0:#7d9098 9:#b9c5cb'
};
const HEAT = {
	light: '#e4eef9 #c4dcf1 #96c6e6 #67bdb4 #86c870 #e2cf45 #f4a337 #e2602a #b5161d',
	dark: '#152c3f #1a4763 #1f6a8a #238a7f #4d9c47 #b8a221 #de8b26 #e35c2d #ea3a3d',
	lightcb: '#e2ecf9 #c3d7f1 #9dbde6 #7fa3d3 #8f9fae #b3a672 #d2af35 #eab908 #ffc400',
	darkcb: '#16283f #1d3c66 #2a548d #416390 #738493 #92936e #b8a849 #dcbf2d #ffda1f'
};
const FLOW = {
	light: '#2f5d92 #7492b6',
	america: '#1d4c95 #6e8fc0',
	federal: '#2a4fb3 #7590cc',
	military: '#4d5b26 #87935c',
	lightcb: '#0f4f94 #6b94c4',
	dark: '#93b7e6 #5479a5',
	energy: '#74c9f7 #3a7ea6',
	texas: '#a3bdee #5b78ad',
	darkcb: '#a8c6f2 #5580ba'
};
/** The themes that share a set of colors. */
export const SETS = {
	light: ['light', 'america', 'federal', 'military'],
	dark: ['dark', 'energy', 'texas'],
	lightcb: ['lightcb'],
	darkcb: ['darkcb']
};
const INK = '#0b0e13';

const linear = (c) => (c / 255 <= 0.04045 ? c / 255 / 12.92 : ((c / 255 + 0.055) / 1.055) ** 2.4);
function light(hex) {
	const [r, g, b] = [1, 3, 5].map((i) => linear(parseInt(hex.slice(i, i + 2), 16)));
	return 0.2126 * r + 0.7152 * g + 0.0722 * b;
}
export function contrast(a, b) {
	const [low, high] = [light(a), light(b)].sort((x, y) => x - y);
	return (high + 0.05) / (low + 0.05);
}
/** The color of words that stand on another color. */
export const on = (hex) => (contrast('#ffffff', hex) >= 4.6 ? '#ffffff' : INK);

const apps = (set) => APP[set].split(' ').map((s) => s.split(':'));
const heats = (set) => HEAT[set].split(' ');
const pair = (name, hex) => `--${name}: ${hex};\n--${name}-on: ${on(hex)};`;
const colors = (set) =>
	[
		...apps(set)
			.sort(([a], [b]) => a - b)
			.map(([slot, hex]) => pair(`app-${slot}`, hex)),
		...heats(set).map((hex, i) => pair(`heat-${i + 1}`, hex))
	].join('\n');
function flow(theme) {
	const [a, b] = FLOW[theme].split(' ');
	return `--flow-in: ${a};\n--flow-out: ${b};`;
}
const indent = (text, by) => text.replace(/^/gm, by);

export function css() {
	let out =
		'/* Chart colors of flo, for each shared theme. scripts/colors.js makes this file. */\n';
	for (const [set, themes] of Object.entries(SETS)) {
		const names = [
			...(set === 'light' ? [':root'] : []),
			...themes.map((t) => `[data-theme='${t}']`)
		];
		out += `${names.join(',\n')} {\n${indent(colors(set), '\t')}\n}\n`;
	}
	for (const theme of Object.keys(FLOW))
		out += `${theme === 'light' ? ':root,\n' : ''}[data-theme='${theme}'] {\n${indent(flow(theme), '\t')}\n}\n`;
	out += '/* Match system leaves data-theme off, so a dark device needs a rule of its own. */\n';
	out += `@media (prefers-color-scheme: dark) {\n\t:root:not([data-theme]) {\n${indent(colors('dark'), '\t\t')}\n${indent(flow('dark'), '\t\t')}\n\t}\n}\n`;
	return out;
}

/** What is too faint: 3 to 1 for a shape on the surface, 4.5 to 1 for words on a color. */
export function faint(themes) {
	const out = [];
	for (const [set, names] of Object.entries(SETS))
		for (const theme of names) {
			const block = themes.slice(themes.indexOf(`[data-theme="${theme}"] {`));
			const surface = /--surface: (#[0-9a-f]{6})/.exec(block)[1];
			const shapes = [...apps(set).map(([, hex]) => hex), ...FLOW[theme].split(' ')];
			for (const hex of shapes)
				if (contrast(hex, surface) < 3) out.push(`${theme}: ${hex} on ${surface}`);
			for (const hex of [...apps(set).map(([, h]) => h), ...heats(set)])
				if (contrast(hex, on(hex)) < 4.5) out.push(`${theme}: words on ${hex}`);
		}
	return out;
}

if (import.meta.url === `file://${process.argv[1]}`)
	writeFileSync(new URL('../src/lib/charts.css', import.meta.url), css());
export const read = (path) => readFileSync(new URL(`../${path}`, import.meta.url), 'utf8');
