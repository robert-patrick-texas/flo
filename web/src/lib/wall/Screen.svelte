<script lang="ts">
	/**
	 * A dashboard that fills the window and turns its pages. Nobody stands before it with a mouse, so it asks again by itself
	 * what failed, and says when its numbers are old.
	 */
	import { fade } from 'svelte/transition';
	import { prefersReducedMotion } from 'svelte/motion';
	import { goto } from '$app/navigation';
	import type { Dashboard } from '../dashboards/boards.svelte.ts';
	import Said from '../frame/Said.svelte';
	import Waiting from '../frame/Waiting.svelte';
	import { focus } from '../state/focus.svelte.ts';
	import { learn, need } from '../state/names.svelte.ts';
	import { session } from '../state/session.svelte.ts';
	import { useWallNames } from './data.ts';
	import EverySite from './EverySite.svelte';
	import Foot from './Foot.svelte';
	import Head from './Head.svelte';
	import Keys from './Keys.svelte';
	import { alone, pagesOf, unitOf, upright, type Page } from './layout.ts';
	import Place from './Place.svelte';
	import Today from './Today.svelte';
	import { Turns } from './turns.svelte.ts';

	interface Props {
		of: Dashboard;
		back?: string | undefined;
	}
	let { of, back }: Props = $props();
	const EDGE = { x: 28, y: 20 };
	const HEAD = 34;
	const FOOT = 30;
	const BETWEEN = 12;
	/** The pointer and the buttons go after so many seconds without a move. */
	const REST = 4;
	/** The dashboard of flo that has two pages of its own before its panels. */
	const NETWORK = 'network-today';

	let width = $state(1920);
	let height = $state(1080);
	let now = $state(Date.now());
	let moved = $state(0);
	const unit = $derived(unitOf({ w: width, h: height }));
	const screen = $derived({ w: width / unit, h: height / unit });
	const room = $derived({
		w: screen.w - 2 * EDGE.x,
		h: screen.h - 2 * EDGE.y - HEAD - FOOT - 2 * BETWEEN
	});
	const only = $derived(of.content.panels.find((p) => p.id === focus.option('panel')));
	const pages = $derived.by((): Page[] => {
		if (only) return [{ key: only.id, name: only.title, boxes: alone(only, room) }];
		const own = pagesOf(of.content.panels, room);
		// What these two say is about the whole network, so they go when something is selected.
		if (of.key !== NETWORK || !focus.empty) return own;
		return [
			{ key: 'today', name: 'Network today', boxes: [] },
			{ key: 'sites', name: 'Every site', boxes: [] },
			...own
		];
	});
	const display = $derived(session.me?.display === true);
	const names = useWallNames(
		() => of.id,
		() => display
	);
	$effect(() => {
		if (!display) need(focus.terms);
		for (const { kind, id, name, detail } of names.data?.names ?? [])
			learn(kind, id, kind === 'site' && detail ? `${name} ${detail}` : name);
	});
	const turns = new Turns(() => pages.length);
	const idle = $derived(now - moved > REST * 1000);

	$effect(() => {
		const timer = setInterval(() => {
			now = Date.now();
			turns.tick();
		}, 1000);
		return () => clearInterval(timer);
	});
	function key(e: KeyboardEvent): void {
		if (e.ctrlKey || e.metaKey || e.altKey || (e.target as Element).closest('theme-menu')) return;
		const onButton = (e.target as Element).closest('button, a') !== null;
		if (e.key === 'ArrowRight' || e.key === 'PageDown') turns.go(1);
		else if (e.key === 'ArrowLeft' || e.key === 'PageUp') turns.go(-1);
		else if (e.key === ' ' && !onButton) turns.pause();
		else if (e.key === 'Escape' && back) void goto(back);
		else return;
		e.preventDefault();
	}
	const stir = (): void => void (moved = Date.now());
</script>

<svelte:window
	bind:innerWidth={width}
	bind:innerHeight={height}
	onkeydown={key}
	onpointermove={stir}
	onpointerdown={stir}
/>
<main
	class={{ idle }}
	style:zoom={unit}
	style:width="{screen.w}px"
	style:height="{screen.h}px"
	style:padding="{EDGE.y}px {EDGE.x}px"
	style:gap="{BETWEEN}px"
	style:grid-template-rows="{HEAD}px {room.h}px {FOOT}px"
>
	<Head name={of.name} {now} />
	<div class="pages">
		{#if display && names.isPending}<Waiting height={room.h} />{/if}
		{#each display && names.isPending ? [] : pages as p, i (p.key)}
			{#if i === turns.at || i === turns.next}
				<div
					class={['page', { ahead: i !== turns.at }]}
					role="group"
					aria-label={p.name}
					out:fade={{ duration: prefersReducedMotion.current ? 0 : 240 }}
				>
					{#if p.key === 'today'}<Today {room} {now} />
					{:else if p.key === 'sites'}<EverySite {room} turn={turns.round} />
					{:else}
						{#each p.boxes as box (box.panel.id)}<Place {box} />{/each}
					{/if}
				</div>
			{/if}
		{/each}
		{#if pages.length === 0}
			<Said nothing="This dashboard has no panel for a wall screen." height={room.h} />
		{/if}
	</div>
	<Foot {turns} names={pages.map((p) => p.name)} {now} narrow={upright(screen)} />
</main>
<Keys {turns} {back} {idle} {unit} />

<style>
	/* A chart stands on the surface, never on the page (yellow is too faint there). */
	main {
		/* Out of the flow: what stands after it in the page, such as the words for a screen reader, makes no scroll bar. */
		position: fixed;
		top: 0;
		left: 0;
		display: grid;
		grid-template-columns: minmax(0, 1fr);
		overflow: hidden;
		background: var(--surface);
	}
	.idle {
		cursor: none;
	}
	.pages {
		position: relative;
		min-width: 0;
	}
	/* The charts read the pointer in pixels of the screen, and a unit is more than one. A wall is for looking at. */
	.page {
		position: absolute;
		inset: 0;
		/* One page covers the other while they change. */
		background: var(--surface);
		pointer-events: none;
		opacity: 1;
		transition: opacity 240ms var(--ease);
	}
	/* Drawn already, for the turn to come. */
	.ahead {
		visibility: hidden;
		opacity: 0;
	}
</style>
