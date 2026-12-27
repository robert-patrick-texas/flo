<script lang="ts">
	/** Pins a chart or a list that another route than /query answers. The menu of a panel has the entry for all others. */
	import type { Schema } from '../api/client.ts';
	import { session } from '../state/session.svelte.ts';
	import { OTHER, type OtherChart } from './actions.ts';

	interface Props {
		title: string;
		source: OtherChart['source'];
		/** What the route was asked. It is read at the click. */
		ask: () => OtherChart['ask'];
		/** Of the answer on show: its times are pinned, and not "the last hour" of another moment. */
		info?: Schema['Info'] | undefined;
	}
	let { title, source, ask, info }: Props = $props();
	const pin = (): void => {
		const time = info && { time: { from: info.from, to: info.to } };
		void OTHER.pin?.({ title, visual: 'table', source, ask: { ...ask(), ...time } });
	};
</script>

{#if session.may('operator')}
	<button class="control small" aria-label="Pin to an investigation: {title}" onclick={pin}>
		Pin
	</button>
{/if}
