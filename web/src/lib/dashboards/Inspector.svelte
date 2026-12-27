<script lang="ts">
	/** The form of one panel. The panel itself is the preview: it follows each change. */
	import Check from '../forms/Check.svelte';
	import Field from '../forms/Field.svelte';
	import Icon from '../frame/Icon.svelte';
	import { focus } from '../state/focus.svelte.ts';
	import { chipText, need } from '../state/names.svelte.ts';
	import { sameTerm, type Term } from '../state/terms.ts';
	import { periodName } from '../frame/periods.ts';
	import type { Draft } from './draft.svelte.ts';
	import {
		fieldName,
		fieldsFor,
		look,
		LOOKS,
		lookOf,
		measuresFor,
		withLook,
		type Look,
		type LookId,
		type Panel
	} from './looks.ts';
	import { COLUMNS, MOST_HEIGHT } from './panels.ts';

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
	const terms = $derived(q?.selection ?? []);
	$effect(() => need(terms));
	const numbers = (n: number): { value: string; name: string }[] =>
		Array.from({ length: n }, (_, i) => ({ value: String(i + 1), name: String(i + 1) }));

	const set = (change: Partial<Panel>, step = ''): void =>
		draft.update({ ...p, ...change }, step && `${step} ${p.id}`);
	const ask = (change: Partial<NonNullable<Panel['query']>>): void => {
		if (q) set({ query: { ...q, ...change } });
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
		// The look knows what goes with these fields, such as the small lines.
		if (q && now) set(withLook({ ...p, query: { ...q, group_by: next } }, now));
	}
	/** A panel from a file can be grouped by a field that is not in the list. It stays one of the choices. */
	const offered = (l: Look, has: string | undefined): { value: string; name: string }[] => {
		const list = fieldsFor(l).map(([value, name]) => ({ value, name }));
		return !has || list.some((o) => o.value === has)
			? list
			: [{ value: has, name: fieldName(has) }, ...list];
	};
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
				...offered(now, have[i])
			]
		}));
	});
	/** The keyboard goes to the form, which stands behind all panels. */
	const begin = (form: HTMLElement): void =>
		form.querySelector('input')?.focus({ preventScroll: true });
	const own = (selection: Term[]): void => ask({ selection });
	function take(): void {
		const f = focus.ask();
		if (p.own_focus) return ask({ ...f });
		own([...terms, ...(f.selection ?? []).filter((t) => !terms.some((m) => sameTerm(m, t)))]);
	}
	/** A panel that begins to keep its own takes the page as it is now. */
	function keepOwn(on: boolean): void {
		if (!q) return;
		const { direction, time } = focus.ask();
		set({
			own_focus: on,
			...(on ? { query: { ...q, time, direction: direction ?? 'both' } } : {})
		});
	}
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
		maxlength={120}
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
	{#if now && q && measuresFor(now).length > 0}
		<Field
			label="Measure"
			options={measuresFor(now).map(([value, name]) => ({ value, name }))}
			bind:value={
				() => q.measure ?? 'bytes',
				(m) => {
					const measure = m as NonNullable<typeof q.measure>;
					set(withLook({ ...p, query: { ...q, measure } }, now));
				}
			}
		/>
	{/if}
	{#if now?.kind === 'cross' && !(q?.group_by ?? []).includes('hour')}
		<Field
			label="The largest of each"
			options={['5', '8', '10', '15', '20'].map((n) => ({ value: n, name: n }))}
			bind:value={() => String(q?.limit ?? 8), (n) => ask({ limit: Number(n) })}
		/>
	{/if}
	{#if now?.id === 'changed' || now?.id === 'whole'}
		<Field
			label="Against"
			options={now.id === 'whole' ? [{ value: '', name: 'Nothing' }, ...WITH] : WITH}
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
		<fieldset>
			<legend>Traffic</legend>
			<Check
				label="Keeps its own selection and time"
				help="Else it follows the page: its search, its period and each click."
				bind:checked={() => p.own_focus === true, keepOwn}
			/>
			{#if terms.length > 0}
				<ul aria-label="Always narrowed to">
					{#each terms as t (t.field + (t.op ?? 'is') + t.values.join())}
						{const chip = $derived(chipText(t))}
						<li>
							<span>{chip.kind} <b>{chip.value}</b></span>
							<button class="icon-button" onclick={() => own(terms.filter((x) => x !== t))}>
								<Icon name="close" size={13} /><span class="sr-only">
									Remove {chip.kind}
									{chip.value}
								</span>
							</button>
						</li>
					{/each}
				</ul>
			{/if}
			{#if p.own_focus}<p>Period: {periodName(q.time)}</p>{/if}
			<button class="control" aria-disabled={focus.empty && !p.own_focus} onclick={take}>
				{p.own_focus
					? 'Take selection and period of the page'
					: 'Always narrow it to the selection of the page'}
			</button>
		</fieldset>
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
	fieldset {
		display: grid;
		gap: 10px;
		min-width: 0;
		margin: 0;
		padding: 0;
		border: 0;
	}
	legend {
		margin-bottom: 6px;
		padding: 0;
		font-size: 13px;
		font-weight: 600;
	}
	ul {
		display: grid;
		gap: 4px;
		margin: 0;
		padding: 0;
		list-style: none;
	}
	li {
		display: flex;
		align-items: center;
		justify-content: space-between;
		padding-left: 9px;
		border: 1px solid var(--border);
		border-radius: 6px;
		font-size: 13px;
	}
	p {
		margin: 0;
		color: var(--ink-secondary);
		font-size: 13px;
	}
	.control {
		height: auto;
		min-height: max(32px, var(--touch));
		padding-block: 5px;
		text-align: left;
		white-space: normal;
	}
	.two {
		display: grid;
		grid-template-columns: 1fr 1fr;
		gap: 12px;
	}
</style>
