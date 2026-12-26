<script lang="ts">
	/** Where the numbers of a chart come from: which flows, which period, what was read, and what is missing. */
	import type { Schema } from '../api/client.ts';
	import { covered } from '../format.ts';
	import { chipText } from '../state/names.svelte.ts';
	import { length, period } from '../time.ts';
	import Dialog from '../forms/Dialog.svelte';
	import { missing } from './states.ts';

	interface Props {
		title: string;
		question: Schema['Query'];
		info: Schema['Info'];
		onclose: () => void;
	}
	let { title, question, info, onclose }: Props = $props();

	const VIEWS: Record<Schema['Query']['view'], string> = {
		counted: 'Each flow once, at the router where it entered the network.',
		interface: 'What the chosen routers or interfaces saw. It is not a total of the enterprise.',
		outside: 'What was seen outside the firewall. Addresses are translated there.'
	};
	const READ: Record<Schema['Info']['resolution'], string> = {
		records: 'the flow records themselves',
		minute: 'sums by the minute',
		'5-minutes': 'sums by 5 minutes',
		hour: 'sums by the hour'
	};
	const lines = $derived(missing(info));
	const facts = $derived<[string, string][]>([
		['Flows', VIEWS[question.view]],
		[
			'Selection',
			(question.selection ?? [])
				.map((t) => {
					const c = chipText(t);
					return `${c.kind} ${c.value}`;
				})
				.join('; ') || 'Everything'
		],
		['Period', period(Date.parse(info.from), Date.parse(info.to))],
		['Read from', READ[info.resolution]],
		[
			'Average over',
			`${length(info.seconds_in)} in, ${length(info.seconds_out)} out. A gap is left out.`
		],
		[
			'Coverage',
			info.coverage.status === 'complete'
				? 'Complete: nothing is known to be missing.'
				: `${covered(info.coverage.share)}. ${lines.join(' ')}`
		],
		['Newest data', `${length(info.age_seconds)} old`]
	]);
</script>

<Dialog title="{title}: these numbers" {onclose}>
	<dl>
		{#each facts as [name, text] (name)}<dt>{name}</dt>
			<dd>{text}</dd>{/each}
	</dl>
</Dialog>

<style>
	dl {
		display: grid;
		grid-template-columns: 110px minmax(0, 1fr);
		gap: 10px 16px;
		margin: 0;
	}
	dt {
		color: var(--ink-muted);
	}
	dd {
		margin: 0;
	}
</style>
