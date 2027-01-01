/** What a person reads on a page has 20 words to a sentence at most. internal/safetext/words_test.go holds errors and notes to the same number. */
import { readdirSync, readFileSync } from 'node:fs';
import { parse } from 'svelte/compiler';
import { expect, it } from 'vitest';

const MOST = 20;
const src = new URL('../..', import.meta.url).pathname;
/** These stand in a line of text. Every other element begins a new one. */
const INLINE = new Set([
	'a',
	'abbr',
	'b',
	'code',
	'em',
	'i',
	'kbd',
	'mark',
	'small',
	'span',
	'strong',
	'time'
]);
/** Values of these are for the browser and not for a person. */
const CODE =
	/^(class|style|d|href|id|points|sizes|srcset|transform|viewBox|aria-(controls|describedby|labelledby))$/;
/** Texts that are no sentence: the file, and why. */
const EXCEPT: Record<string, string> = {
	'lib/picture.ts': 'a list of the properties of CSS',
	'lib/help/texts.ts': 'its texts are on the way to lib/help/pages'
};

interface Node {
	type: string;
	start: number;
	[key: string]: unknown;
}
interface Text {
	at: number;
	text: string;
}
const isNode = (v: unknown): v is Node => typeof (v as Node | null)?.type === 'string';

/** A text in the code, also one that is put together. What is put into it when the page runs counts as one word. */
function ofCode(n: Node): string | undefined {
	if (n.type === 'Literal') return typeof n['value'] === 'string' ? n['value'] : undefined;
	if (n.type === 'TemplateLiteral')
		return (n['quasis'] as { value: { cooked: string } }[]).map((q) => q.value.cooked).join('X');
	if (n.type !== 'BinaryExpression' || n['operator'] !== '+') return undefined;
	const [left, right] = [ofCode(n['left'] as Node), ofCode(n['right'] as Node)];
	return left === undefined && right === undefined ? undefined : (left ?? 'X') + (right ?? 'X');
}

/** All texts below a node, in their order. */
function textsOf(root: Node): Text[] {
	const out: Text[] = [];
	let line: Text = { at: 0, text: '' };
	const add = (at: number, text: string): void => {
		line = { at: line.text.trim() ? line.at : at, text: line.text + text };
	};
	const end = (): void => {
		out.push(line);
		line = { at: 0, text: '' };
	};
	const markup = (n: Node): void => {
		if (n.type === 'Text') return add(n.start, n['data'] as string);
		if (n.type === 'Comment') return;
		if (n.type === 'ExpressionTag') {
			add(n.start, 'X');
			return code(n['expression']);
		}
		const apart =
			n.type === 'SnippetBlock' ||
			(n.type === 'RegularElement' && !INLINE.has(n['name'] as string));
		if (apart) end();
		const before = line;
		for (const [key, value] of Object.entries(n)) {
			// One of the two stands there, each after the same words.
			if (key === 'alternate' && value) {
				end();
				line = { ...before };
			}
			if (key === 'attributes') for (const a of value as Node[]) attribute(a);
			else if (isNode(value) && value.type === 'Fragment')
				(value['nodes'] as Node[]).forEach(markup);
			else code(value);
		}
		if (apart) end();
	};
	const attribute = (a: Node): void => {
		if (a.type !== 'Attribute') return code(a['expression']);
		if (CODE.test(a['name'] as string) || a['value'] === true) return;
		const parts = [a['value']].flat() as Node[];
		if (parts.some((p) => p.type === 'Text'))
			out.push({
				at: a.start,
				text: parts.map((p) => (p.type === 'Text' ? (p['data'] as string) : 'X')).join('')
			});
		for (const p of parts) if (p.type !== 'Text') code(p['expression']);
	};
	const code = (v: unknown): void => {
		if (Array.isArray(v)) return v.forEach(code);
		if (!isNode(v) || v.type === 'ImportDeclaration') return;
		const text = ofCode(v);
		if (text !== undefined) out.push({ at: v.start, text });
		if (v.type === 'Literal') return;
		for (const value of Object.values(v)) if (typeof value === 'object') code(value);
	};
	const { fragment, instance, module } = root as unknown as Record<string, Node | null>;
	for (const script of [module, instance]) code(script?.['content']);
	((fragment?.['nodes'] ?? []) as Node[]).forEach(markup);
	end();
	return out;
}

const sentences = (text: string): string[] =>
	text.replace(/\s+/g, ' ').split(/(?<=[.!?:]["')]*)(?: (?=(?:[▲●◆✓] )?["'(]?[A-Z]|flo\b)|(?=X))/);
const words = (sentence: string): number => sentence.split(' ').filter((w) => /\w/.test(w)).length;

/** The texts of a page or of a module that are more than a word or two, with their lines. */
function read(source: string): Text[] {
	return textsOf(parse(source, { modern: true }) as unknown as Node)
		.map((t) => ({ at: source.slice(0, t.at).split('\n').length, text: t.text.trim() }))
		.filter((t) => /[a-z,] [a-z]+ [a-z]/.test(t.text));
}

const files = readdirSync(src, { recursive: true, encoding: 'utf8' }).filter(
	(f) => /\.(svelte|ts)$/.test(f) && !/\.(test|d)\.ts$/.test(f) && !(f in EXCEPT)
);

it('no sentence on a page is longer than 20 words', () => {
	let seen = 0;
	const long: string[] = [];
	for (const file of files) {
		const text = readFileSync(src + file, 'utf8');
		for (const { at, text: t } of read(
			file.endsWith('.ts') ? `<script lang="ts">${text}\n</script>` : text
		)) {
			seen++;
			for (const s of sentences(t))
				if (words(s) > MOST) long.push(`src/${file}:${at}: ${words(s)} words: ${s}`);
		}
	}
	expect(seen).toBeGreaterThan(1500);
	expect(long, 'Make two sentences of each').toEqual([]);
});

it('a text is found in the markup, in an attribute and in the code', () => {
	const page = `<script lang="ts">
	const said = one ? 'it is as it was' : \`there are \${n} of them\` + ' in the list';
</script>
<p title="the name of {it} here">The first <b>of these</b> is {n}.{#if a} Then it goes on{:else} There it ends{/if}</p>
<Panel>{#snippet foot()}<small>and this is below</small>{/snippet}</Panel>`;
	expect(read(page).map((t) => `${t.at} ${t.text}`)).toEqual([
		'2 it is as it was',
		'2 there are X of them in the list',
		'2 in the list',
		'4 the name of X here',
		'4 The first of these is X. Then it goes on',
		'4 The first of these is X. There it ends',
		'5 and this is below'
	]);
	expect(sentences('It failed: X. Look at 1.5 of them. flo waits.')).toEqual([
		'It failed:',
		'X.',
		'Look at 1.5 of them.',
		'flo waits.'
	]);
});
