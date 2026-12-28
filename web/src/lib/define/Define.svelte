<script module lang="ts">
	const STATES = ['All', 'In use', 'Disabled'] as const;
	export type Which = (typeof STATES)[number];
</script>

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
	import Head from './Head.svelte';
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
		which?: Which;
		matches: (thing: T, text: string) => boolean;
		/** Its order in the list. */
		order?: string;
		arrange?: (all: T[]) => T[];
		/** The page has a change of its own that is not saved. */
		pending?: boolean;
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
		which = $bindable('All'),
		matches,
		order = $bindable(''),
		arrange = (all) => all,
		pending = false,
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
	/** The person said yes to leaving the page. */
	let going = false;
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
		if (going || !(dirty || pending) || to?.url.pathname === page.url.pathname) return;
		cancel();
		// Without a page to go to, the tab closes, and the browser asks by itself.
		const url = to?.url;
		if (url)
			leave = {
				go: () => {
					going = true;
					if (willUnload) location.assign(url);
					else void goto(url);
				}
			};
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
		// Back to the row that opened it, or to the box when the row is gone.
		const row = document.querySelector<HTMLElement>(`main a[href="#${was}"]`);
		(row ?? document.querySelector<HTMLElement>('main input[type="search"]'))?.focus();
	}
	/** The cross of the panel asks first when something typed would go. Who presses Cancel wants that. */
	function dismiss(): void {
		if (dirty) leave = { go: () => void close() };
		else void close();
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
	<Head {title} {headline} {lead}>
		{@render actions?.()}
		{#if session.may(kind.role)}<a class="new t-primary" href="#new">New {word}</a>{/if}
	</Head>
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
					{#if foot}<div class="foot">{@render foot(all.items)}</div>{/if}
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
						oncancel={close}
						onclose={dismiss}
						ondone={done}
					/>
				{/key}
			</div>
		{:else if side}<div class="side">{@render side()}</div>{/if}
	</div>
</main>
{#if leave}<Unsaved onstay={stay} onleave={leaveIt} />{/if}

<style>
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
	/* No grid: a panel takes 12 columns, and what stands under it would get one. */
	.list,
	.side {
		display: flex;
		flex-direction: column;
		gap: 16px;
		min-width: 0;
	}
	.list p,
	.foot {
		color: var(--ink-secondary);
	}
	.foot :global(p) {
		max-width: 120ch;
		margin: 12px 0 0;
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
</style>
