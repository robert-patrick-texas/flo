<script lang="ts">
	/** Puts a chart on a dashboard. It stands outside the page that opened it, so it asks the API itself. */
	import { answer, api } from '../api/client.ts';
	import type { Question } from '../ask/ask.ts';
	import { plural } from '../format.ts';
	import Buttons from '../forms/Buttons.svelte';
	import Check from '../forms/Check.svelte';
	import Dialog from '../forms/Dialog.svelte';
	import Field from '../forms/Field.svelte';
	import { Wrong } from '../forms/wrong.svelte.ts';
	import { apiProblem } from './problem.ts';
	import Waiting from '../frame/Waiting.svelte';
	import { rooted } from '../root.ts';
	import { notices } from '../state/notices.svelte.ts';
	import { session } from '../state/session.svelte.ts';
	import type { Term } from '../state/terms.ts';
	import { asInput, store } from './boards.svelte.ts';
	import { kept, look, looksFor, type LookId, type Panel } from './looks.ts';
	import { MOST_NAME } from './file.ts';
	import { freshId, MOST_PANELS, without } from './panels.ts';

	interface Props {
		title: string;
		question: Question;
		/** What the page had selected. */
		page: readonly Term[];
		onclose: () => void;
	}
	let { title, question, page, onclose }: Props = $props();
	const MOST = 1000;
	const NEW = 'new';
	// The window is about one chart, which stays the same.
	// svelte-ignore state_referenced_locally
	const looks = looksFor(question);
	const wrong = new Wrong();
	// svelte-ignore state_referenced_locally
	let name = $state(title);
	let chosen = $state<string>(looks[0]?.id ?? 'table');
	let to = $state(NEW);
	let fresh = $state('');
	let own = $state(false);

	/** Those that the person may change: their own, and shared ones that do not come with flo. */
	let cut = $state(0);
	const boards = answer(api.GET('/dashboards', { params: { query: { limit: MOST } } })).then(
		(p) => {
			if (p.next) cut = p.total - p.items.length;
			return p.items.filter((d) => !d.builtin && (d.mine || d.shared || session.may('admin')));
		}
	);
	boards.then(
		(all) => (to = String((all.find((d) => d.mine) ?? all[0])?.id ?? NEW)),
		() => undefined
	);

	function panelFor(id: string): Panel {
		const l = look(chosen as LookId);
		return {
			id,
			title: name.trim(),
			visual: l.visual,
			width: l.size[0],
			height: l.size[1],
			query: kept(l, own ? question : without(question, page)),
			...(own ? { own_focus: true } : {})
		};
	}
	async function add(): Promise<void> {
		if (to === NEW) {
			const made = await store(null, 0, {
				name: fresh.trim(),
				shared: false,
				enabled: true,
				content: { focus: { time: { last: '24h' } }, panels: [panelFor('p1')] }
			});
			return said(made.id, made.name);
		}
		// The newest one: someone may have changed it since the list was made.
		const id = Number(to);
		const d = await answer(api.GET('/dashboards/{id}', { params: { path: { id } } }));
		const { panels } = d.content;
		if (panels.length >= MOST_PANELS)
			throw apiProblem(
				`${d.name} has ${MOST_PANELS} panels, and no more fit.`,
				'Choose another one.'
			);
		await store(
			id,
			d.revision,
			asInput(d, { content: { ...d.content, panels: [...panels, panelFor(freshId(panels))] } })
		);
		said(id, d.name);
	}
	const said = (id: number, board: string): void =>
		void notices.say(`${name.trim()} is on ${board}.`, {
			link: { href: rooted(`/dashboards/${id}`), text: 'Open it' }
		});
	async function submit(e: SubmitEvent): Promise<void> {
		e.preventDefault();
		if (await wrong.during(add)) onclose();
	}
</script>

<Dialog title="Add to dashboard" {onclose}>
	{#if looks.length === 0}
		<p>A dashboard cannot draw this chart. Pin it to an investigation instead.</p>
	{:else}
		{#await boards}<Waiting rows={3} />
		{:then all}
			<form onsubmit={submit}>
				<Field
					label="Dashboard"
					options={[
						...all.map((d) => ({ value: String(d.id), name: d.name })),
						{ value: NEW, name: 'A new one' }
					]}
					{...cut > 0
						? { help: `${plural(cut, 'dashboard')} more have no room in this list.` }
						: {}}
					bind:value={to}
				/>
				{#if to === NEW}
					<Field
						label="Name of the new one"
						required
						maxlength={MOST_NAME}
						bind:value={fresh}
						error={wrong.of('name')}
					/>
				{/if}
				<Field label="Title of the panel" required maxlength={MOST_NAME} bind:value={name} />
				{#if looks.length > 1}
					<Field
						label="Look"
						options={looks.map((l) => ({ value: l.id, name: l.name }))}
						bind:value={chosen}
					/>
				{/if}
				<Check
					label="Keeps the current selection and period"
					help="Else it follows the selection of the dashboard."
					bind:checked={own}
				/>
				<Buttons main="Add" working="Adding" {wrong} oncancel={onclose} />
			</form>
		{:catch e}
			<p role="alert">
				{e instanceof Error ? e.message : 'The list of dashboards did not load. Try again.'}
			</p>
		{/await}
	{/if}
</Dialog>

<style>
	form {
		display: grid;
		gap: 16px;
	}
	p {
		margin: 0;
		color: var(--ink-secondary);
	}
</style>
