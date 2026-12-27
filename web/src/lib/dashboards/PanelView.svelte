<script lang="ts">
	/**
	 * One panel of a dashboard, in the size that its place gives it. A wall can give it another height than the stored one.
	 *
	 *     <PanelView {panel} height={heightOf(panel.height)} />
	 */
	import type { Asked } from '../ask/ask.ts';
	import Panel from '../frame/Panel.svelte';
	import Said from '../frame/Said.svelte';
	import CircuitPanel from './CircuitPanel.svelte';
	import { lookOf, type Panel as Stored } from './looks.ts';
	import { heightOf } from './panels.ts';
	import QueryPanel from './QueryPanel.svelte';

	interface Props {
		panel: Stored;
		/** In pixels, without the gap below it. */
		height?: number;
		/** A finger needs higher rows, so fewer fit. */
		finger?: boolean;
		/** The page with this panel alone. */
		full?: string;
	}
	let { panel, height = heightOf(panel.height), finger = false, full }: Props = $props();
	const look = $derived(lookOf(panel));
	/** Another question has another kind of answer, and the old one cannot stay until it is here. */
	const shape = $derived(
		JSON.stringify([look?.id, panel.query?.group_by, panel.query?.measure, panel.query?.compare])
	);
	/** A panel that asks nothing, in the same frame as the others. */
	const said: Asked<string> = $derived({
		data: panel.text ?? '',
		error: null,
		isFetching: false,
		isPlaceholderData: false,
		refetch: () => undefined
	});
</script>

{#if look?.id === 'text'}
	<Panel title={panel.title} ask={said}>
		{#snippet children(text)}<p>{text}</p>{/snippet}
	</Panel>
{:else if look?.id === 'circuits'}
	<CircuitPanel {panel} {height} {...full ? { full } : {}} />
{:else if look}
	{#key shape}
		<QueryPanel {panel} {look} {height} {finger} {...full ? { full } : {}} />
	{/key}
{:else}
	<Panel title={panel.title} ask={said}>
		<Said
			nothing="This version of flo cannot draw a panel of this kind on a dashboard. An operator can choose another look for it."
		/>
	</Panel>
{/if}

<style>
	p {
		margin: 0;
		color: var(--ink-secondary);
		font-size: 14px;
		overflow-wrap: anywhere;
		white-space: pre-wrap;
	}
</style>
