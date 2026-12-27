<script lang="ts">
	/** The four times of a flow, and how old the newest data is (R-11). Without them nobody knows why a page is a minute late. */
	import type { Schema } from '#lib/api/client.ts';
	import { milliseconds } from '#lib/admin/words.ts';
	import { at } from '#lib/time.ts';
	interface Props {
		/** null: no flow has come yet. */
		newest: string | null;
		/** "40 s old", from the server, or that there is none. */
		age: string;
		clocks: number;
		collector?: Schema['Collector'] | undefined;
	}
	let { newest, age, clocks, collector }: Props = $props();
	/** The collector gives 0 for a minute in which it stored nothing: then nobody measured a time. */
	const steps = $derived([
		{
			name: 'The traffic passed',
			text: 'The router keeps a long flow for its active timeout, 60 seconds as a rule.'
		},
		{
			name: 'The router sent the record',
			text:
				clocks === 0
					? 'No clock of a router is known to be wrong.'
					: `${clocks === 1 ? 'One router has' : `${clocks} routers have`} a wrong clock. flo moves their flows to the right time.`
		},
		{
			name: 'flo received it',
			text: collector?.write_ms
				? `flo writes down when each packet came, and stores it within ${milliseconds(collector.write_ms)}.`
				: 'flo writes down when each packet came.'
		},
		{
			name: 'A search finds it',
			text:
				(collector?.searchable_ms
					? `${milliseconds(collector.searchable_ms)} after it came. `
					: '') + (newest ? `The newest is ${age}.` : `${age}.`)
		}
	]);
</script>

<ol>
	{#each steps as s (s.name)}
		<li><b>{s.name}</b><span>{s.text}</span></li>
	{/each}
</ol>
<p>Newest data: {at(newest, 'none yet')}. No page can be fresher than about a minute.</p>

<style>
	ol {
		display: grid;
		grid-template-columns: repeat(4, minmax(0, 1fr));
		gap: 0;
		margin: 4px 0 10px;
		padding: 0;
		counter-reset: step;
		list-style: none;
	}
	li {
		position: relative;
		padding: 18px 16px 0 0;
		border-top: 2px solid var(--action);
		counter-increment: step;
	}
	li::before {
		content: '';
		position: absolute;
		top: -6px;
		left: 0;
		width: 10px;
		height: 10px;
		border-radius: 50%;
		background: var(--action);
	}
	b,
	span {
		display: block;
	}
	span,
	p {
		color: var(--ink-secondary);
		font-size: 13px;
	}
	p {
		margin: 0;
	}
	@media (max-width: 760px) {
		ol {
			grid-template-columns: minmax(0, 1fr);
		}
		li {
			padding: 0 0 14px 18px;
			border-top: 0;
			border-left: 2px solid var(--action);
		}
		li::before {
			top: 4px;
			left: -6px;
		}
	}
</style>
