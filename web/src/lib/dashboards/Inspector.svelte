<script lang="ts">
	/** The form of one panel. The panel itself is the preview: it follows each change. */
	import { offered } from '../entity/byserver.ts';
	import Check from '../forms/Check.svelte';
	import Field from '../forms/Field.svelte';
	import Icon from '../frame/Icon.svelte';
	import type { Draft } from './draft.svelte.ts';
	import {
		fieldName,
		fieldsFor,
		look,
		LOOKS,
		lookOf,
		measuresFor,
		withChange,
		withLook,
		type Look,
		type LookId,
		type Panel
	} from './looks.ts';
	import { MOST_NAME } from './file.ts';
	import { COLUMNS, MOST_HEIGHT } from './panels.ts';
	import PanelTraffic from './PanelTraffic.svelte';

	interface Props {
		draft: Draft;
		panel: Panel;
		onclose: () => void;
	}
	let { draft, panel: p, onclose }: Props = $props();
	const WITH = [
		{ value: 'day-before', name: 'The same hours the day before' },
		{ value: 'week-before', name: 'The same hours a week before' },
		{ value: 'previous', name: 'The time just before, as long' }
	];
	const WALL = [
		{ value: 'auto', name: 'Where it fits' },
		{ value: 'strip', name: 'In the low strip' },
		{ value: 'own-page', name: 'On a page of its own' },
		{ value: 'hide', name: 'Not at all' }
	];
	const WORDS = ['By', 'And by', 'And then by'];
	const now = $derived(lookOf(p));
	const q = $derived(p.query);
	const numbers = (n: number): { value: string; name: string }[] =>
		Array.from({ length: n }, (_, i) => ({ value: String(i + 1), name: String(i + 1) }));

	const set = (change: Partial<Panel>, step = ''): void =>
		draft.update({ ...p, ...change }, step && `${step} ${p.id}`);
	const ask = (change: Partial<NonNullable<Panel['query']>>): void => {
		draft.update(withChange(p, change));
	};
	/** A field that is chosen twice says nothing. The other one takes its place. */
	function group(at: number, field: string): void {
		const was = q?.group_by ?? [];
		const next = field === '' ? was.slice(0, at) : [...was];
		if (field !== '') {
			const twin = was.indexOf(field);
			if (twin >= 0 && was[at]) next[twin] = was[at];
			next[at] = field;
		}
		ask({ group_by: next });
	}
	interface Option {
		value: string;
		name: string;
	}
	/** A panel from a file can have a value that is not in the list. It stays one of the choices. */
	const withOwn = (list: Option[], has: string | undefined, name: string): Option[] =>
		!has || list.some((o) => o.value === has) ? list : [{ value: has, name }, ...list];
	/** The field at one place can be any that goes with the others. */
	const choicesFor = (l: Look, at: number): Option[] => {
		const { group_by = [], ...asks } = q ?? {};
		const has = group_by[at];
		const all = fieldsFor(l).map(([id, name]) => ({ id, name }));
		const others = { ...asks, group_by: group_by.filter((_, i) => i !== at) };
		return withOwn(
			offered(all, others).map(({ id, name }) => ({ value: id, name })),
			has,
			fieldName(has ?? '')
		);
	};
	const measures = $derived(now && q ? measuresFor(now, q.group_by) : []);
	const groups = $derived.by(() => {
		if (!now?.kind || now.most === 0) return [];
		const have = q?.group_by ?? [];
		return Array.from({ length: Math.min(now.most, have.length + 1) }, (_, i) => ({
			label: WORDS[i] ?? '',
			value: have[i] ?? '',
			options: [
				...(i < now.least
					? []
					: [{ value: '', name: i === 0 ? 'Nothing: all together' : 'Nothing more' }]),
				...choicesFor(now, i)
			]
		}));
	});
	/** The keyboard goes to the form, which stands behind all panels. */
	const begin = (form: HTMLElement): void =>
		form.querySelector('input')?.focus({ preventScroll: true });
</script>

<aside class="t-panel" aria-label="Change {p.title}" {@attach begin}>
	<header>
		<h2>Change the panel</h2>
		<button class="icon-button" onclick={onclose}>
			<Icon name="close" /><span class="sr-only">Close the form</span>
		</button>
	</header>
	<Field
		label="Title"
		required
		maxlength={MOST_NAME}
		bind:value={() => p.title, (title) => set({ title }, 'title')}
	/>
	<Field
		label="Look"
		options={LOOKS.map((l) => ({ value: l.id, name: l.name }))}
		bind:value={() => now?.id ?? '', (id) => draft.update(withLook(p, look(id as LookId)))}
	/>
	{#each groups as g, i (i)}
		<Field label={g.label} options={g.options} bind:value={() => g.value, (f) => group(i, f)} />
	{/each}
	{#if q && measures.length > 0}
		<Field
			label="Measure"
			options={measures.map(([value, name]) => ({ value, name }))}
			bind:value={
				() => q.measure ?? 'bytes', (m) => ask({ measure: m as NonNullable<typeof q.measure> })
			}
		/>
	{/if}
	{#if now?.kind === 'cross' && !(q?.group_by ?? []).includes('hour')}
		<Field
			label="The largest of each"
			options={withOwn(
				['5', '8', '10', '15', '20'].map((n) => ({ value: n, name: n })),
				String(q?.limit ?? 8),
				String(q?.limit)
			)}
			bind:value={() => String(q?.limit ?? 8), (n) => ask({ limit: Number(n) })}
		/>
	{/if}
	{#if now?.id === 'changed' || now?.id === 'whole'}
		<Field
			label="Against"
			options={withOwn(
				now.id === 'whole' ? [{ value: '', name: 'Nothing' }, ...WITH] : WITH,
				q?.compare?.with,
				'Another period'
			)}
			bind:value={
				() => q?.compare?.with ?? '',
				(w) => {
					if (!q) return;
					const rest = { ...q };
					delete rest.compare;
					set({ query: w === '' ? rest : { ...rest, compare: { with: w as 'previous' } } });
				}
			}
		/>
	{/if}
	{#if now?.id === 'text'}
		<Field
			label="Text"
			rows={6}
			maxlength={4000}
			bind:value={() => p.text ?? '', (text) => set({ text }, 'text')}
		/>
	{/if}
	{#if now?.id === 'area'}
		<Check
			label="Two charts, in and out apart"
			bind:checked={
				() => p.options?.['split'] === true, (split) => set({ options: { ...p.options, split } })
			}
		/>
	{/if}
	{#if q}
		<PanelTraffic panel={p} onchange={(next) => draft.update(next)} />
	{/if}
	<div class="two">
		<Field
			label="Columns"
			options={numbers(COLUMNS)}
			bind:value={() => String(p.width), (w) => draft.resize(p.id, Number(w), p.height)}
		/>
		<Field
			label="Height"
			options={numbers(MOST_HEIGHT)}
			bind:value={() => String(p.height), (h) => draft.resize(p.id, p.width, Number(h))}
		/>
	</div>
	<Field
		label="On a wall screen"
		options={WALL}
		bind:value={() => p.wall ?? 'auto', (wall) => set({ wall: wall as NonNullable<Panel['wall']> })}
	/>
</aside>

<style>
	aside {
		display: grid;
		gap: 14px;
		padding: 12px 16px 18px;
		border-radius: min(var(--radius-small), 8px);
	}
	header {
		display: flex;
		align-items: center;
		justify-content: space-between;
	}
	h2 {
		margin: 0;
		font: 600 15px/20px var(--font-body);
		letter-spacing: 0;
	}
	.two {
		display: grid;
		grid-template-columns: 1fr 1fr;
		gap: 12px;
	}
</style>
