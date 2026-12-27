<script lang="ts" generics="T extends Stored, I extends Input">
	/**
	 * A page of definitions: the list, one place to look things up, and the open one beside it. The address says which one is
	 * open, `/labels#101` or `/labels#new`, so a link from any other page opens it.
	 */
	import { tick, untrack, type Snippet } from 'svelte';
	import { beforeNavigate, goto } from '$app/navigation';
	import { page } from '$app/state';
	import { useQueryClient } from '@tanstack/svelte-query';
	import { useGet } from '../ask/ask.ts';
	import type { Wrong } from '../forms/wrong.svelte.ts';
	import { count } from '../format.ts';
	import Panel from '../frame/Panel.svelte';
	import { session } from '../state/session.svelte.ts';
	import DataTable, { type Col } from '../table/DataTable.svelte';
	import type { NameOf } from './facts.ts';
	import type { Input, Kind, Stored } from './kinds.ts';
	import Thing from './Thing.svelte';
	import Unsaved from './Unsaved.svelte';

	interface Props {
		kind: Kind<T, I>;
		/** "Labels" */
		title: string;
		/** The answer after the title, such as "18% of the traffic has none". */
		headline?: string | undefined;
		lead: string;
		/** "label" */
		word: string;
		cols: readonly Col<T>[];
		name: NameOf;
		/** What the box looks up, and which rows it leaves. */
		look: string;
		find?: string;
		matches: (thing: T, text: string) => boolean;
		/** Its order in the list. */
		order?: string;
		arrange?: (all: T[]) => T[];
		form: Snippet<[draft: I, wrong: Wrong, thing: T | undefined]>;
		about?: Snippet<[thing: T]>;
		actions?: Snippet;
		/** Under the box. */
		found?: Snippet;
		foot?: Snippet<[all: T[]]>;
		side?: Snippet;
		below?: Snippet;
	}
	let {
		kind,
		title,
		headline,
		lead,
		word,
		cols,
		name,
		look,
		find = $bindable(''),
		matches,
		order = $bindable(''),
		arrange = (all) => all,
		form,
		about,
		actions,
		found,
		foot,
		side,
		below
	}: Props = $props();

	const client = useQueryClient();
	const list = useGet(
		() => [kind.path],
		(signal) => kind.list(signal)
	);
	const STATES = ['All', 'In use', 'Disabled'] as const;
	let which = $state<(typeof STATES)[number]>('All');
	const shown = $derived((all: T[]) =>
		arrange(all).filter(
			(t) =>
				(which === 'All' || t.enabled === (which === 'In use')) &&
				(find.trim() === '' || matches(t, find.trim()))
		)
	);

	/** The one that is open. The address asks for one, and a change that is not saved holds it back. */
	let at = $state('');
	let dirty = $state(false);
	let leave = $state.raw<{ go: () => void } | null>(null);
	const id = $derived(/^\d+$/.test(at) ? Number(at) : null);
	const isOpen = $derived(id !== null || (at === 'new' && session.may(kind.role)));
	const open = (to: string, replace = false): Promise<void> =>
		goto(page.url.pathname + page.url.search + (to && `#${to}`), { replace, reset: false });
	$effect(() => {
		const to = page.url.hash.slice(1);
		untrack(() => {
			if (to === at) return;
			if (dirty) leave = { go: () => (at = to) };
			else at = to;
		});
	});
	beforeNavigate(({ to, cancel, willUnload }) => {
		if (!dirty || to?.url.pathname === page.url.pathname) return;
		cancel();
		// Without a page to go to, the tab closes, and the browser asks by itself.
		const url = to?.url;
		if (url) leave = { go: () => (willUnload ? location.assign(url) : void goto(url)) };
	});
	function stay(): void {
		leave = null;
		void open(at, true);
	}
	function leaveIt(): void {
		const go = leave?.go;
		dirty = false;
		leave = null;
		go?.();
	}
	async function close(): Promise<void> {
		const was = at;
		dirty = false;
		await open('');
		await tick();
		// Back to the row that opened it.
		document.querySelector<HTMLElement>(`main a[href="#${was}"]`)?.focus();
	}
	/** A definition reaches names, shares and charts on every page. */
	async function done(): Promise<void> {
		// The form goes first, or it would check again what it has just saved.
		await close();
		void client.invalidateQueries();
	}
</script>

<svelte:head><title>{title} · flo</title></svelte:head>
<main>
	<div class="top">
		<div>
			<h1>
				{#if headline}<span class="of">{title}:</span> {headline}{:else}{title}{/if}
			</h1>
			<p class="lead">{lead}</p>
		</div>
		<div class="actions">
			{@render actions?.()}
			{#if session.may(kind.role)}
				<a class="new t-primary" href="#new">New {word}</a>
			{/if}
		</div>
	</div>
	<div class="bar">
		<label>
			<span class="sr-only">{look}</span>
			<input
				type="search"
				placeholder={look}
				autocomplete="off"
				spellcheck="false"
				bind:value={find}
			/>
		</label>
		<div class="seg" role="group" aria-label="Which ones">
			{#each STATES as s (s)}
				<button aria-pressed={which === s} onclick={() => (which = s)}>{s}</button>
			{/each}
		</div>
	</div>
	{@render found?.()}
	<div class={['define', { two: isOpen || side }]}>
		<div class="list">
			<Panel {title} ask={list} note={list.data && `${count(list.data.total)} in all`}>
				{#snippet children(all)}
					<DataTable
						caption="All {title.toLowerCase()}"
						{cols}
						rows={shown(all.items)}
						key={(t) => String(t.id)}
						bind:order
						chosen={(t) => t.id === id}
						nothing={all.items.length > 0
							? 'Nothing matches. Clear the box, or choose All.'
							: session.may(kind.role)
								? `There is no ${word} yet. Make the first one.`
								: `There is no ${word} yet.`}
					/>
					{#if all.cut}<p>
							Only the first {count(all.items.length)} of {count(all.total)} are here.
						</p>{/if}
					{@render foot?.(all.items)}
				{/snippet}
			</Panel>
			{@render below?.()}
		</div>
		{#if isOpen}
			<div class="open">
				{#key at}
					<Thing
						{kind}
						{id}
						{word}
						{name}
						{form}
						{about}
						bind:dirty
						onclose={close}
						ondone={done}
					/>
				{/key}
			</div>
		{:else if side}<div class="side">{@render side()}</div>{/if}
	</div>
</main>
{#if leave}<Unsaved onstay={stay} onleave={leaveIt} />{/if}

<style>
	.top {
		display: grid;
		grid-template-columns: minmax(0, 1fr) auto;
		gap: 12px 32px;
		align-items: start;
		margin-bottom: 18px;
	}
	.actions {
		display: flex;
		flex-wrap: wrap;
		gap: 8px;
		padding-top: 6px;
	}
	.new {
		display: inline-flex;
		align-items: center;
		height: max(34px, var(--touch));
		padding: 0 14px;
		border-radius: var(--corner);
		font-size: 13.5px;
		font-weight: 600;
		text-decoration: none;
	}
	.bar {
		display: flex;
		flex-wrap: wrap;
		gap: 10px 16px;
		align-items: center;
		margin-bottom: 14px;
	}
	label {
		flex: 0 1 520px;
	}
	input {
		width: 100%;
		height: max(38px, var(--touch));
		padding: 0 12px;
		border: 1px solid var(--edge-control);
		border-radius: var(--corner);
		background: var(--surface);
		color: var(--ink);
	}
	.define {
		display: grid;
		grid-template-columns: minmax(0, 1fr);
		gap: 16px;
		align-items: start;
	}
	.two {
		grid-template-columns: minmax(0, 1fr) minmax(340px, 440px);
	}
	.list,
	.side {
		display: grid;
		gap: 16px;
		min-width: 0;
	}
	.list p {
		color: var(--ink-secondary);
	}
	/* The mark of the open row stands at its edge, and not on its words. */
	.list :global(tr.t-selected > td:first-child) {
		padding-left: 10px;
	}
	@media (max-width: 1080px) {
		.two {
			grid-template-columns: minmax(0, 1fr);
		}
		.open {
			order: -1;
			min-width: 0;
		}
	}
	@media (max-width: 760px) {
		.top {
			grid-template-columns: minmax(0, 1fr);
		}
	}
</style>
