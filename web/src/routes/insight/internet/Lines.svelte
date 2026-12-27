<script lang="ts">
	/** The circuits to the Internet against their rate. */
	import { api } from '#lib/api/client.ts';
	import { useAnswer, useGet } from '#lib/ask/ask.ts';
	import { everyPage, PAGE } from '#lib/define/all.ts';
	import ChartPanel from '#lib/explore/ChartPanel.svelte';
	import { together } from '#lib/explore/pages.svelte.ts';
	import UseBars from '#lib/explore/UseBars.svelte';
	import { count, words } from '#lib/format.ts';
	import Said from '#lib/frame/Said.svelte';
	import { focus } from '#lib/state/focus.svelte.ts';
	import { points } from '#lib/time.ts';
	import { internetLines, linesOf, ofLines, type Line } from './internet.ts';

	/** `length` is how long the period of the page is, in ms: it decides how long a mean is. */
	let { length }: { length: number | null } = $props();
	const SHOWN = 4;
	const list = useGet(
		() => ['circuits', 'all'],
		(signal) =>
			everyPage((cursor) =>
				api.GET('/circuits', { params: { query: { limit: PAGE, ...cursor } }, signal })
			)
	);
	const circuits = $derived(internetLines(list.data?.items ?? [], focus.terms));
	const question = $derived(ofLines(circuits, length));
	const traffic = useAnswer(() => (circuits.length > 0 && length !== null ? question : null));
	const ask = together(traffic, list);
	const detail = (l: Line): string =>
		[
			l.circuit.site?.name,
			l.circuit.carrier,
			l.circuit.backup ? 'backup' : '',
			l.rate ? '' : 'rate not known'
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
		question={circuits.length > 0 ? question : undefined}
		table={(a) => ({
			columns: [
				{ name: 'Circuit' },
				{ name: 'Site' },
				...(['in', 'out'] as const).flatMap((d) =>
					['rate', '95th percentile', 'highest'].map((n) => ({
						name: `${n}, ${d}`,
						measure: 'bits_per_second' as const
					}))
				)
			],
			rows: linesOf(a, circuits).map((l) => ({
				href: focus.href('/explore/line', { is: `circuit:${l.circuit.id}` }),
				cells: [
					l.circuit.name,
					l.circuit.site?.name ?? '',
					...(['in', 'out'] as const).flatMap((d) => [l.rate?.[d] ?? null, l[d].p95, l[d].peak])
				]
			}))
		})}
	>
		{#snippet children(a)}
			{const lines = $derived(linesOf(a, circuits))}
			<ul>
				{#each lines.slice(0, SHOWN) as l (l.circuit.id)}
					<li>
						<p>
							<button
								class="link"
								onclick={() => focus.toggle('circuit', String(l.circuit.id), l.circuit.name)}
							>
								{l.circuit.name}
							</button>
							<small>{detail(l)}</small>
						</p>
						<UseBars up={l.in} down={l.out} rate={l.rate} />
					</li>
				{/each}
			</ul>
			<p class="foot">
				The bar is the 95th percentile of {points(a.info.step ?? 60)}, and the mark the highest one.
				{#if lines.length > SHOWN}{lines.length - SHOWN} more in the table, none of them as full{lines.some(
						(l) => !l.rate
					)
						? ', as far as their rate is known'
						: ''}.{/if}
			</p>
			{#if list.data?.cut}<p class="foot">
					flo looked at the first {count(list.data.items.length)} of {count(list.data.total)} circuits.
				</p>{/if}
			{#if a.rows.length === 0}<p class="foot">
					{words(a.info.coverage.status === 'complete' ? 0 : null)} on all of them.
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
