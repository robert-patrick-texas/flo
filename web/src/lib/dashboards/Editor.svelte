<script lang="ts">
	/** Makes a dashboard, or changes one. The panels show real data all the time. */
	import { beforeNavigate, goto } from '$app/navigation';
	import { page } from '$app/state';
	import { onDestroy, tick } from 'svelte';
	import { ApiProblem } from '../api/client.ts';
	import Check from '../forms/Check.svelte';
	import Field from '../forms/Field.svelte';
	import { Wrong } from '../forms/wrong.svelte.ts';
	import Icon from '../frame/Icon.svelte';
	import { periodName } from '../frame/periods.ts';
	import Pop from '../frame/Pop.svelte';
	import { focus } from '../state/focus.svelte.ts';
	import { need } from '../state/names.svelte.ts';
	import { notices } from '../state/notices.svelte.ts';
	import { Arrange } from './arrange.svelte.ts';
	import Board from './Board.svelte';
	import { mayHide, store, type Dashboard } from './boards.svelte.ts';
	import Conflict from './Conflict.svelte';
	import { Draft } from './draft.svelte.ts';
	import { MOST_NAME, type Input } from './file.ts';
	import Inspector from './Inspector.svelte';
	import { LOOKS } from './looks.ts';
	import { AS_NOW, opensWith, useTyped } from './open.svelte.ts';
	import { MOST_PANELS, resolved, sameFocus } from './panels.ts';
	import { inPanels } from './problem.ts';
	import PanelBar from './PanelBar.svelte';
	import Sure from './Sure.svelte';

	interface Props {
		/** What it begins with. */
		from: Pick<Input, 'name' | 'shared' | 'content'>;
		/** The stored one that it changes. Without it, saving makes a new one. */
		of?: Dashboard;
	}
	let { from, of }: Props = $props();
	// The page makes another editor for another dashboard.
	// svelte-ignore state_referenced_locally
	const draft = new Draft(from);
	const arrange = new Arrange();
	const wrong = new Wrong();
	let board = $state<HTMLElement>();
	let conflict = $state(false);
	/** Where the person wants to go without saving. */
	let leaving = $state<string | null>(null);
	let free = false;
	/** Nothing changes while it is saved: what is on the page then is what was sent. */
	let saving = $state(false);
	let here = true;
	onDestroy(() => (here = false));

	const chosen = $derived(draft.panels.find((p) => p.id === draft.chosen));
	const opens = $derived(draft.content.focus);
	$effect(() => need(opens.selection ?? []));
	const slot = (id: string): HTMLElement | null | undefined =>
		board?.querySelector<HTMLElement>(`[data-panel="${id}"]`);
	/** The panel that the form is about has to be seen. */
	$effect(() => {
		if (chosen) slot(chosen.id)?.scrollIntoView({ block: 'nearest' });
	});
	function close(): void {
		const id = draft.chosen;
		draft.chosen = null;
		if (id) slot(id)?.querySelector<HTMLElement>('[data-part="change"]')?.focus();
	}
	const typed = useTyped(() => opens.search ?? '');
	const own = $derived(!typed.terms || sameFocus(resolved(opens, typed.terms), focus.ask()));
	/** Someone who may not stop the sharing would only have the save refused. */
	const fixed = $derived(of !== undefined && of.shared && !mayHide(of));
	const back = $derived(of ? `/dashboards/${of.id}` : '/dashboards');

	/** The editor stays while only the selection changes. Another template under the same address is another editor. */
	const place = ({
		pathname,
		searchParams
	}: Pick<typeof page.url, 'pathname' | 'searchParams'>): string =>
		[pathname, searchParams.get('from'), searchParams.get('copy')].join(' ');
	beforeNavigate(({ to, cancel, willUnload }) => {
		if (free || !draft.dirty || (to && place(to.url) === place(page.url))) return;
		cancel();
		if (!willUnload && to) leaving = to.url.pathname + to.url.search;
	});
	async function go(to: string): Promise<void> {
		free = true;
		await goto(to);
	}
	/** Over the stored one, which can be newer than `of`: what this person did not touch stays as it is there. Or as a new one. */
	async function save(over?: Dashboard, name = draft.name): Promise<void> {
		saving = true;
		try {
			const saved = await store(over?.id ?? null, over?.revision ?? 0, {
				name: name.trim(),
				shared: over && draft.shared === of?.shared ? over.shared : draft.shared,
				content: draft.content,
				enabled: over?.enabled ?? true
			});
			draft.settle();
			notices.say(`${saved.name} is saved.`);
			if (here) await go(focus.href(`/dashboards/${saved.id}`, AS_NOW));
		} catch (e) {
			if (!(e instanceof ApiProblem)) throw e;
			const { problem, id } = inPanels(e, draft.panels);
			if (id) draft.chosen = id;
			throw problem;
		} finally {
			saving = false;
		}
	}
	async function submit(e: SubmitEvent): Promise<void> {
		e.preventDefault();
		const had = document.activeElement;
		const done = await wrong.during(async () => {
			try {
				await save(of);
			} catch (error) {
				if (!of || !(error instanceof ApiProblem) || error.problem.status !== 409) throw error;
				conflict = true;
			}
		});
		// The page was locked, and that took the keyboard away.
		await tick();
		if (!done && had instanceof HTMLElement) had.focus();
	}
</script>

<div inert={saving}>
	<form class="top" onsubmit={submit}>
		<div class="name">
			<Field
				label="Name"
				required
				maxlength={MOST_NAME}
				bind:value={draft.name}
				error={wrong.of('name')}
			/>
		</div>
		<Check
			label="Shared: everyone can open it"
			disabled={fixed}
			{...fixed ? { help: 'Its owner or an admin can stop that.' } : {}}
			bind:checked={draft.shared}
		/>
		<div class="end">
			<button
				type="button"
				class="control"
				aria-disabled={!draft.canUndo}
				onclick={() => draft.undo()}
			>
				<Icon name="back" size={16} />Undo
			</button>
			<Pop kind="menu" text="Add a panel">
				{#snippet children(close)}
					{#if draft.full}<p class="full">A dashboard has {MOST_PANELS} panels at most.</p>{:else}
						{#each LOOKS as l (l.id)}
							<button type="button" class="item" onclick={() => (close(), draft.add(l.id))}>
								{l.name}
							</button>
						{/each}
					{/if}
				{/snippet}
			</Pop>
			<a class="control" href={focus.href(back)}>Cancel</a>
			<button class="main t-primary" disabled={wrong.busy}>{wrong.busy ? 'Saving' : 'Save'}</button>
		</div>
	</form>
	{#if wrong.rest}<p class="bad" role="alert">
			<span aria-hidden="true">▲</span>
			{wrong.rest}
		</p>{/if}
	<p class="opens">
		Opens with: <b>{opensWith(opens)}</b>, {periodName(opens.time).toLowerCase()}.
		{#if !own}
			<button class="quiet" onclick={() => draft.opensWith(focus.ask())}>
				Open with what is selected now
			</button>
		{/if}
	</p>
	<p class="sr-only" aria-live="polite">{draft.said}</p>

	<div class={['work', { open: chosen }]}>
		<div class="canvas">
			{#if draft.panels.length === 0}
				<p class="empty">No panels yet. Choose one under "Add a panel".</p>
			{/if}
			<Board panels={draft.panels} {arrange} chosen={draft.chosen} bind:node={board}>
				{#snippet edit(panel, at)}<PanelBar {panel} {at} {draft} {arrange} {board} />{/snippet}
			</Board>
		</div>
		{#if chosen}
			<div class="side">
				{#key chosen.id}<Inspector {draft} panel={chosen} onclose={close} />{/key}
			</div>
		{/if}
	</div>
</div>

{#if conflict && of}
	<Conflict
		id={of.id}
		name={draft.name}
		onclose={() => (conflict = false)}
		replace={(newest) => save(newest)}
		copy={(name) => save(undefined, name)}
		reload={() => (draft.settle(), go(focus.href(back)))}
	/>
{/if}
{#if leaving !== null}
	{const to = $derived(leaving)}
	<Sure
		title="Leave without saving?"
		main="Leave"
		danger
		run={() => go(to)}
		onclose={() => (leaving = null)}
	>
		<p>Your changes to {draft.name || 'this dashboard'} are lost then.</p>
	</Sure>
{/if}

<style>
	.top {
		display: flex;
		flex-wrap: wrap;
		align-items: end;
		gap: 12px 20px;
	}
	.name {
		flex: 0 1 380px;
		min-width: 220px;
	}
	.top > :global(.check) {
		min-height: max(36px, var(--touch));
	}
	.end {
		display: flex;
		flex-wrap: wrap;
		gap: 8px;
		margin-left: auto;
	}
	.end > :is(.control, .main),
	.end :global(.pop > .control) {
		height: max(36px, var(--touch));
		text-decoration: none;
	}
	.main {
		padding: 0 18px;
		border: 0;
		border-radius: min(var(--radius-small), 7px);
		font-weight: 600;
	}
	.opens {
		margin: 10px 0 16px;
		color: var(--ink-secondary);
		font-size: 13px;
	}
	.bad {
		margin: 10px 0 0;
		color: var(--ink-error);
	}
	.full {
		margin: 6px 10px;
	}
	.empty {
		margin: 0;
		padding: 64px 16px;
		border: 1px dashed var(--edge-control);
		border-radius: 8px;
		color: var(--ink-secondary);
		text-align: center;
	}
	.work.open {
		display: grid;
		grid-template-columns: minmax(0, 1fr) 320px;
		gap: 20px;
		align-items: start;
	}
	.side {
		position: sticky;
		top: 12px;
		max-height: calc(100vh - 24px);
		margin-top: 32px;
		overflow: auto;
	}
	@media (max-width: 1080px) {
		.work.open {
			display: block;
			padding-bottom: 56vh;
		}
		.side {
			position: fixed;
			z-index: 15;
			inset: auto 0 0;
			max-height: 54vh;
			box-shadow: var(--shadow);
		}
	}
</style>
