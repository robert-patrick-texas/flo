<script lang="ts">
	/** The circuits to the Internet against their rate. */
	import { api, type Schema } from '#lib/api/client.ts';
	import { useGet } from '#lib/ask/ask.ts';
	import { moreOf, ofCircuits } from '#lib/dashboards/circuits.ts';
	import { everyPage, PAGE } from '#lib/define/all.ts';
	import ChartPanel from '#lib/explore/ChartPanel.svelte';
	import { together } from '#lib/explore/pages.svelte.ts';
	import { MEANS, rateOf, wayOf } from '#lib/explore/use.ts';
	import UseBars from '#lib/explore/UseBars.svelte';
	import { count } from '#lib/format.ts';
	import Said from '#lib/frame/Said.svelte';
	import { focus } from '#lib/state/focus.svelte.ts';
	import { internetLines } from './internet.ts';

	const SHOWN = 4;
	const list = useGet(
		() => ['circuits', 'all'],
		(signal) =>
			everyPage((cursor) =>
				api.GET('/circuits', { params: { query: { limit: PAGE, ...cursor } }, signal })
			)
	);
	const circuits = $derived(internetLines(list.data?.items ?? [], focus.terms));
	/** All of each line, whatever else is chosen: a part of it would make a full line look empty. */
	const body = $derived({
		time: focus.time,
		selection: [{ field: 'circuit', op: 'is' as const, values: circuits.map((c) => String(c.id)) }]
	});
	const uses = useGet(
		() => ['capacity', 'circuits', body],
		(signal) => api.POST('/capacity/circuits', { body, signal }),
		() => circuits.length > 0
	);
	const ask = together(uses, list);
	const detail = (u: Schema['CircuitUse']): string =>
		[
			u.site.name,
			u.circuit.carrier,
			u.circuit.backup ? 'backup' : '',
			rateOf(u) ? '' : 'rate not known',
			u.from_counters || u.coverage.status === 'none' ? '' : 'from flows: the line carries more'
		]
			.filter(Boolean)
			.join(', ');
</script>

{#if list.data && circuits.length === 0}
	<section class="t-panel none" aria-label="Circuits to the Internet">
		<h2>Circuits to the Internet</h2>
		<Said
			nothing={focus.picked('site').length > 0
				? 'No circuit at this site leads to the Internet.'
				: 'No circuit is marked as one to the Internet. An admin marks it in the list of circuits.'}
		/>
	</section>
{:else}
	<ChartPanel
		title="Circuits to the Internet"
		note={focus.terms.length > 0
			? 'All traffic of each line. Only the site of the selection counts here'
			: 'All traffic of each line'}
		span={4}
		height={380}
		{ask}
		pin={{ source: 'listCircuitUse', ask: () => ({ ...body }) }}
		table={(a) => ofCircuits(a.items)}
	>
		{#snippet children(a)}
			<ul>
				{#each a.items.slice(0, SHOWN) as u (u.circuit.id)}
					<li>
						<p>
							<button
								class="link"
								onclick={() => focus.toggle('circuit', String(u.circuit.id), u.circuit.name)}
							>
								{u.circuit.name}
							</button>
							<small>{detail(u)}</small>
						</p>
						<UseBars up={wayOf(u, 'in')} down={wayOf(u, 'out')} rate={rateOf(u)} />
					</li>
				{/each}
			</ul>
			<p class="foot">
				{MEANS}
				{#if a.items.length > SHOWN}In the table: {moreOf(a.items.slice(SHOWN))}.{/if}
			</p>
			{#if list.data?.cut}<p class="foot">
					flo looked at the first {count(list.data.items.length)} of {count(list.data.total)} circuits.
				</p>{/if}
		{/snippet}
	</ChartPanel>
{/if}

<style>
	.none {
		grid-column: span 4;
		padding: 12px 16px 14px;
		border-radius: min(var(--radius-small), 8px);
	}
	h2 {
		margin: 0;
		font: 600 15px/28px var(--font-body);
	}
	ul {
		display: grid;
		gap: 20px;
		margin: 4px 0 0;
		padding: 0;
		list-style: none;
	}
	li p {
		margin: 0 0 6px;
	}
	.link {
		padding: 0;
		border: 0;
		background: none;
		color: var(--ink);
		font: inherit;
		font-weight: 600;
	}
	.link:hover {
		text-decoration: underline;
	}
	small,
	.foot {
		color: var(--ink-secondary);
		font-size: 12.5px;
	}
	.foot {
		margin: 14px 0 0;
	}
	@media (max-width: 1080px) {
		.none {
			grid-column: span 12;
		}
	}
</style>
