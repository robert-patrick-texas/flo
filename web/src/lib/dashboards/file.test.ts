import { expect, test } from 'vitest';
import shipped from '../../../../contract/dashboards.json' with { type: 'json' };
import {
	contentOf,
	fromFile,
	hasNumbers,
	inputOf,
	MOST_BYTES,
	NotADashboard,
	toFile
} from './file.ts';
import type { Content } from './panels.ts';

const content = shipped.built_in[0]!.content as unknown as Content;

test('a dashboard comes back from its file as it was', () => {
	expect(fromFile(toFile('Network today', content))).toEqual({ name: 'Network today', content });
});

test('a file that is something else is refused with the reason', () => {
	const refused = (text: string): string => {
		try {
			fromFile(text);
		} catch (e) {
			if (e instanceof NotADashboard) return e.message;
			throw e;
		}
		return '';
	};
	const file = (c: unknown, more: object = {}) =>
		JSON.stringify({ kind: 'flo-dashboard', format: 1, name: 'A', content: c, ...more });
	const panel = { id: 'p1', title: 'A', visual: 'text', width: 6, height: 2 };
	const focus = { time: { last: '1h' } };
	expect(refused('{')).toBe('It is not JSON.');
	expect(refused('null')).toContain('It was not saved by');
	expect(refused('{"kind": "other"}')).toContain('It was not saved by');
	expect(refused(file(content, { format: 2 }))).toBe('A newer flo wrote it.');
	expect(refused(file({ focus }))).toBe('It has no panels.');
	expect(refused(file({ focus: {}, panels: [] }))).toBe('Its selection cannot be read.');
	expect(refused(file({ focus, panels: [panel, panel] }))).toBe(
		'Two of its panels have the same ID.'
	);
	expect(refused(file({ focus, panels: [{ ...panel, width: 13 }] }))).toBe(
		'Panel 1 has a size that does not fit.'
	);
	expect(refused(file({ focus, panels: [{ ...panel, visual: 'video' }] }))).toContain(
		'that flo does not know'
	);
	expect(refused(file({ focus, panels: [{ ...panel, query: { kind: 'total' } }] }))).toContain(
		'cannot read'
	);
	expect(
		refused(
			file({
				focus,
				panels: [{ ...panel, query: { kind: 'total', time: {}, selection: [{ field: 'site' }] } }]
			})
		)
	).toContain('cannot read');
	expect(
		refused(
			file({ focus, panels: Array.from({ length: 41 }, (_, i) => ({ ...panel, id: `p${i}` })) })
		)
	).toContain('more than 40');
	const time = { last: '1h' };
	for (const bad of [
		{},
		{ last: 5 },
		{ last: 'today' },
		{ preset: 'tomorrow' },
		{ from: 'x', to: 'y' },
		{ from: '2026-12-26T10:00:00Z' },
		{ from: '2026-12-26T10:00:00Z', to: '2026-12-26T10:00:00Z' }
	]) {
		expect(refused(file({ focus: { time: bad }, panels: [] })), JSON.stringify(bad)).toBe(
			'Its selection cannot be read.'
		);
		const own = { ...panel, own_focus: true, query: { view: 'counted', kind: 'total', time: bad } };
		expect(refused(file({ focus, panels: [own] })), JSON.stringify(bad)).toContain('cannot read');
	}
	for (const bad of [
		{ measure: 'nope' },
		{ order: 'constructor' },
		{ kind: 'other' },
		{ search: 5 },
		{ compare: null },
		{ compare: { with: 'period' } },
		{ limit: '5' },
		{ selection: [{ field: 'site', values: [] }] },
		{ selection: [{ field: 'site', op: 'like', values: ['1'] }] }
	])
		expect(
			refused(file({ focus, panels: [{ ...panel, query: { kind: 'total', time, ...bad } }] })),
			JSON.stringify(bad)
		).toContain('cannot read');
	expect(refused(file({ focus, panels: [{ ...panel, text: {} }] }))).toContain('a text');
	expect(refused(' '.repeat(MOST_BYTES + 1))).toBe('It is larger than 1 MB.');
	expect(refused(file({ focus, panels: [panel] }))).toBe('');
});

test('an earlier version that is no dashboard is not opened', () => {
	expect(() => inputOf({ name: 'Contractors', ranges: [] })).toThrow(NotADashboard);
	expect(inputOf({ name: 'A', shared: true, content })).toMatchObject({
		shared: true,
		enabled: true
	});
	expect(() => contentOf(null)).toThrow(NotADashboard);
});

test('names by number are found, because another flo has other numbers', () => {
	expect(hasNumbers(content)).toBe(false);
	const selection = [{ field: 'near.site', values: ['114'] }];
	expect(hasNumbers({ ...content, focus: { ...content.focus, selection } })).toBe(true);
});
