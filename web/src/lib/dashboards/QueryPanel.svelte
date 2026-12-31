<script lang="ts">
	/** A panel that asks about flows. `draw` is for a place that draws the answer in its own way, such as the map of a wall. */
	import type { Snippet } from 'svelte';
	import { chart, useAnswer, type Answered, type Asked } from '../ask/ask.ts';
	import Both from '../frame/Both.svelte';
	import { reachOf } from '../explore/reach.ts';
	import Panel from '../frame/Panel.svelte';
	import { focus } from '../state/focus.svelte.ts';
	import { need } from '../state/names.svelte.ts';
	import type { Look, Panel as Stored } from './looks.ts';
	import { numbersOf } from './numbers.ts';
	import { useTyped } from './open.svelte.ts';
	import { markOwn, noteOf, questionOf } from './panels.ts';
	import Visual from './Visual.svelte';

	interface Props {
		panel: Stored;
		look: Look;
		height: number;
		finger?: boolean;
		full?: string;
		draw?: Snippet<[Answered]>;
	}
	let { panel, look, height, finger = false, full, draw }: Props = $props();
	let zoom = $state(1);
	/** Text can name a router, and then the panel is about what that router saw. */
	const typed = useTyped(() => panel.query?.search ?? '');
	const question = $derived(
		typed.terms && questionOf(panel, focus.ask(), { height, finger, typed: typed.terms })
	);
	const answer = useAnswer(() => question);
	/** Without the terms of its text the panel asks nothing, and says why. */
	const ask = $derived.by((): Asked<Answered> => {
		const { failed } = typed;
		if (failed)
			return {
				data: undefined,
				error: failed.error,
				isFetching: failed.isFetching,
				isPlaceholderData: false,
				refetch: () => failed.refetch()
			};
		return {
			data: answer.data && { ...answer.data, asked: markOwn(answer.data.asked, panel) },
			error: answer.error,
			isFetching: answer.isFetching || question === null,
			isPlaceholderData: answer.isPlaceholderData,
			refetch: () => answer.refetch()
		};
	});
	/** The question behind the note of the page, so it is asked once for all. */
	const page = useAnswer(() => chart({ kind: 'series', direction: 'both' }));
	/** The page already says what it misses itself. */
	const gap = $derived.by(() => {
		const [own, all] = [answer.data?.info.coverage, page.data?.info.coverage];
		if (!own || own.status === 'complete') return false;
		return own.status !== all?.status || own.share !== all.share;
	});
	/** What else it knows less than the page. One with a period of its own begins when that does. */
	const reach = $derived.by(() => {
		if (page.isPending || page.isPlaceholderData || answer.isPlaceholderData)
			return { since: '', lines: [] };
		const less = reachOf(answer.data?.info, page.data?.info);
		return panel.own_focus ? { ...less, since: '' } : less;
	});
	const note = $derived(
		[reach.since, noteOf(panel, gap ? answer.data?.info : undefined)].filter(Boolean).join('. ')
	);
	$effect(() => need(panel.query?.selection ?? []));
	const map = $derived(look.id === 'map' ? [1, 1.5, 2.25, 3.4, 5] : undefined);
	const lists = $derived(look.kind === 'ranking' || look.kind === 'cross');
</script>

<Panel
	title={panel.title}
	{note}
	{ask}
	{height}
	empty={(a) => lists && look.id !== 'count' && a.rows.length === 0 && a.rest.count === 0}
	table={(a) => numbersOf(look, a)}
	stepNames={['Zoom out', 'Zoom in']}
	bind:step={zoom}
	{...map ? { steps: map } : {}}
	{...question ? { question } : {}}
	{...full ? { full } : {}}
>
	{#snippet children(a)}
		{#if draw}{@render draw(a)}{:else}<Visual
				{panel}
				{look}
				answer={a}
				{gap}
				{reach}
				bind:zoom
			/>{/if}
		<Both of={a} />
	{/snippet}
</Panel>
