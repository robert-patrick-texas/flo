<script lang="ts">
	/** An optional start and end, in the time zone of flo. */
	import { untrack } from 'svelte';
	import Field from '../forms/Field.svelte';
	import type { Wrong } from '../forms/wrong.svelte.ts';
	import { fromInput, toInput, zoneName } from '../time.ts';
	interface Props {
		from: string | undefined;
		to: string | undefined;
		wrong: Wrong;
	}
	let { from = $bindable(), to = $bindable(), wrong }: Props = $props();
	const shown = (at: string | undefined): string => (at ? toInput(Date.parse(at)) : '');
	const read = (text: string): string | undefined => {
		const at = fromInput(text);
		return at === null ? undefined : new Date(at).toISOString();
	};
	const early = $derived(from && to && Date.parse(to) <= Date.parse(from));
</script>

<details open={untrack(() => Boolean(from ?? to))}>
	<summary>Only for a period</summary>
	<div>
		<Field
			label="From"
			type="datetime-local"
			error={wrong.of('from')}
			bind:value={() => shown(from), (text) => (from = read(text))}
		/>
		<Field
			label="To"
			type="datetime-local"
			help="Time zone: {zoneName()}"
			error={early ? 'The end comes before the start.' : wrong.of('to')}
			bind:value={() => shown(to), (text) => (to = read(text))}
		/>
	</div>
</details>

<style>
	div {
		display: grid;
		grid-template-columns: repeat(auto-fit, minmax(180px, 1fr));
		gap: 12px;
		padding-top: 10px;
	}
	summary {
		min-height: var(--touch);
		color: var(--ink-link);
		font-size: 13px;
		cursor: pointer;
	}
</style>
