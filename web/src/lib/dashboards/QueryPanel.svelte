<script lang="ts">
	/** A panel that asks about flows. */
	import { api } from '../api/client.ts';
	import { useAnswer, useGet } from '../ask/ask.ts';
	import Panel from '../frame/Panel.svelte';
	import { focus } from '../state/focus.svelte.ts';
	import { need } from '../state/names.svelte.ts';
	import type { Look, Panel as Stored } from './looks.ts';
	import { numbersOf } from './numbers.ts';
	import { noteOf, questionOf } from './panels.ts';
	import Visual from './Visual.svelte';

	interface Props {
		panel: Stored;
		look: Look;
		height: number;
		finger?: boolean;
		full?: string;
	}
	let { panel, look, height, finger = false, full }: Props = $props();
	let zoom = $state(1);
	/** Text can name a router, and then the panel is about what that router saw. */
	const text = $derived(panel.query?.search ?? '');
	const parsed = useGet(
		() => ['parse', text],
		(signal) => api.POST('/search/parse', { body: { text }, signal }),
		() => text !== ''
	);
	const question = $derived(
		text !== '' && !parsed.data && !parsed.error
			? null
			: questionOf(panel, focus.ask(), { height, finger, typed: parsed.data?.terms ?? [] })
	);
	const answer = useAnswer(() => question);
	const note = $derived(noteOf(panel, answer.data?.info));
	$effect(() => need(panel.query?.selection ?? []));
	const map = $derived(look.id === 'map' ? [1, 1.5, 2.25, 3.4, 5] : undefined);
	const lists = $derived(look.kind === 'ranking' || look.kind === 'cross');
</script>

<Panel
	title={panel.title}
	{note}
	ask={answer}
	{height}
	empty={(a) => lists && look.id !== 'count' && a.rows.length === 0}
	table={(a) => numbersOf(look, a)}
	stepNames={['Zoom out', 'Zoom in']}
	bind:step={zoom}
	{...map ? { steps: map } : {}}
	{...question ? { question } : {}}
	{...full ? { full } : {}}
>
	{#snippet children(a)}<Visual {panel} {look} answer={a} bind:zoom />{/snippet}
</Panel>
