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
	/** undefined: it is no time yet. While a person types a year, it is 2, then 20, then 202. */
	const read = (text: string): string | undefined => {
		const at = /^[1-9]\d{3}-/.test(text) ? fromInput(text) : null;
		return at === null || at < 0 ? undefined : new Date(at).toISOString();
	};
	/** The text stays as typed. Written back from the time, each key would change the rest of the field. */
	const typed = $state(untrack(() => ({ from: shown(from), to: shown(to) })));
	const bad = (text: string): string | undefined =>
		text !== '' && read(text) === undefined
			? 'A year has four digits, and it is 1970 or later.'
			: undefined;
	const LAST = '9999-12-31T23:59';
	const early = $derived(from && to && Date.parse(to) <= Date.parse(from));
</script>

<details open={untrack(() => Boolean(from ?? to))}>
	<summary>Only for a period</summary>
	<div>
		<Field
			label="From"
			type="datetime-local"
			max={LAST}
			error={bad(typed.from) ?? wrong.of('from')}
			bind:value={
				() => typed.from,
				(text) => {
					typed.from = text;
					from = read(text);
				}
			}
		/>
		<Field
			label="To"
			type="datetime-local"
			max={LAST}
			help="Time zone: {zoneName()}"
			error={bad(typed.to) ?? (early ? 'The end comes before the start.' : wrong.of('to'))}
			bind:value={
				() => typed.to,
				(text) => {
					typed.to = text;
					to = read(text);
				}
			}
		/>
	</div>
</details>

<style>
	div {
		display: grid;
		/* Narrower than this, the date does not fit into its field. */
		grid-template-columns: repeat(auto-fit, minmax(min(220px, 100%), 1fr));
		align-items: start;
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
