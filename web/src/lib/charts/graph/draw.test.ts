import { expect, test } from 'vitest';
import type { Schema } from '../../api/client.ts';
import { appsOf, canOpen, linkWords, optionOf, wordsOf } from './draw.ts';

const node = (id: string, more: Partial<Schema['GraphNode']> = {}): Schema['GraphNode'] => ({
	id,
	name: `${id}.example.com`,
	role: 'server',
	open: false,
	more: 0,
	bytes: 4e6,
	...more
});
const app = (id: string, name: string) => ({ kind: 'category', id, name });
const graph: Schema['Graph'] = {
	nodes: [
		node('pc', { open: true, role: 'client', bytes: 14e6 }),
		node('files', { site: { kind: 'site', id: '201', name: 'DC1' } }),
		node('rest/pc', { role: 'rest', name: '7 more', more: 7, bytes: 1e6 })
	],
	links: [
		{
			from: 'pc',
			to: 'files',
			bytes: 4e6,
			sent: 1e6,
			received: null,
			category: app('106', 'Backup'),
			slot: 6,
			initiator: 'from'
		},
		{ from: 'pc', to: 'rest/pc', bytes: 1e6, sent: 1e6, received: 0, initiator: 'unknown' }
	],
	info: {} as Schema['Info']
};
const nameOf = (id: string): string => id;

test('the words of a host and of a link say what is known, and what is not', () => {
	expect(graph.nodes.map(wordsOf)).toEqual([
		'pc.example.com: 14.0 MB in all, starts it',
		'files.example.com, DC1: 4.00 MB, answers',
		'7 more share 1.00 MB'
	]);
	expect(graph.links.map((l) => linkWords(l, nameOf))).toEqual([
		'pc and files: 1.00 MB sent, no data received, mostly Backup, pc started it',
		'pc and rest/pc: 1.00 MB sent, 0 bytes received'
	]);
	expect(graph.nodes.map(canOpen)).toEqual([false, true, false]);
});

test('applications without a color of their own share one', () => {
	const links = ['110', '111', '1'].map((id, i) => ({
		...graph.links[0]!,
		category: app(id, `app ${id}`),
		slot: 0,
		bytes: 10 - i
	}));
	expect(appsOf({ ...graph, links })).toMatchObject([
		{ slot: 9, name: 'Other' },
		{ slot: 0, name: 'app 1' }
	]);
});

test('each role has a shape, the arrow points to the one that answers, and the rest is dashed', () => {
	const spots = new Map(graph.nodes.map((n, i) => [n.id, { x: i, y: i }]));
	const [series] = optionOf(graph, spots, (name) => name, true).series;
	expect(series!.data.map((d) => d.symbol)).toEqual(['circle', 'rect', 'roundRect']);
	expect(series!.links.map((l) => l.symbol)).toEqual([['none', 'arrow'], 'none']);
	expect(series!.links[0]!.lineStyle.color).toBe('--app-6');
	expect(series!.links[1]!.lineStyle).toMatchObject({ type: 'dashed' });
});
