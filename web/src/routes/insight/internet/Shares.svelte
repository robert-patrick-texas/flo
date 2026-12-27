<script lang="ts">
	/** Which cloud each site depends on: each provider's part of what the site has with the Internet. */
	import { useAnswer } from '#lib/ask/ask.ts';
	import { heatOf } from '#lib/charts/heat.ts';
	import { UNSEEN } from '#lib/charts/known.ts';
	import { REST } from '#lib/charts/series.ts';
	import ChartPanel from '#lib/explore/ChartPanel.svelte';
	import { narrow } from '#lib/explore/pick.ts';
	import { percent, words } from '#lib/format.ts';
	import { pageAt } from '#lib/entity/open.ts';
	import { focus } from '#lib/state/focus.svelte.ts';
	import { ofShares, online, PROVIDER, sharesOf } from './internet.ts';

	let most = $state(12);
	const question = $derived(
		online({ kind: 'cross', group_by: ['near.site', PROVIDER], limit: 50 }, PROVIDER)
	);
	const answer = useAnswer(() => question);
	const picked = $derived(focus.picked(PROVIDER));
</script>

<ChartPanel
	title="Each provider’s share by site"
	note={answer.data && answer.data.info.coverage.status !== 'complete'
		? 'Of what was seen of the site with the Internet'
		: 'Of the Internet traffic of the site'}
	height={380}
	ask={answer}
	{question}
	empty={(a) => a.rows.length === 0}
	steps={[6, 12, 20, 50]}
	bind:step={most}
	table={(a) => ofShares(sharesOf(a, 50))}
>
	{#snippet children(a)}
		{const s = $derived(sharesOf(a, most))}
		{const heat = $derived(heatOf(s.value, true))}
		<!-- svelte-ignore a11y_no_noninteractive_tabindex -->
		<div class="scroll" tabindex="0" role="region" aria-label="Shares, a row for each site">
			<table>
				<caption class="sr-only">
					Each provider’s share of the Internet traffic of each site
				</caption>
				<thead>
					<tr>
						<th scope="col">Site</th>
						{#each s.cols as c (c.id)}<th scope="col">{c.name}</th>{/each}
						<th scope="col" class="all">In all</th>
					</tr>
				</thead>
				<tbody>
					{#each s.rows as r, i (r.id)}
						<tr>
							<th scope="row"><a href={pageAt('site', r.id)}>{r.name}</a></th>
							{#each s.cols as c, k (c.id)}
								{const v = $derived(s.value[i]?.[k])}
								<td class={{ dim: picked.length > 0 && !picked.includes(c.id) }}>
									{#if v === undefined}<span class="cell" title="{r.name}, {c.name}: {UNSEEN}">
											<span class="sr-only">{UNSEEN}</span>
										</span>
									{:else if v === null}<span
											class="cell hatched"
											title="{r.name}, {c.name}: no data"
										>
											<span class="sr-only">no data</span>
										</span>
									{:else if v === 0}<span class="cell none"><span class="sr-only">0%</span></span>
									{:else if c.id === REST || c.id === '0'}<span
											class="cell"
											style:background="var(--heat-{heat.step(v)})"
											style:color="var(--heat-{heat.step(v)}-on)"
										>
											{percent(v)}
										</span>
									{:else}<button
											class="cell"
											title="{r.name}, {c.name}: {percent(v)}"
											style:background="var(--heat-{heat.step(v)})"
											style:color="var(--heat-{heat.step(v)}-on)"
											onclick={() =>
												narrow([
													{ field: 'site', id: r.id, name: r.name },
													{ field: PROVIDER, id: c.id, name: c.name }
												])}
										>
											{percent(v)}
										</button>{/if}
								</td>
							{/each}
							<td class="all">{words(r.all, a.measure)}</td>
						</tr>
					{/each}
				</tbody>
			</table>
		</div>
		{const lacks = $derived((x: null | undefined) => s.value.some((row) => row.includes(x)))}
		{#if lacks(null) || lacks(undefined)}<p>
				{#if lacks(null)}<span><i class="hatched"></i> no data</span>{/if}
				{#if lacks(undefined)}<span>Empty: {UNSEEN}</span>{/if}
			</p>{/if}
	{/snippet}
</ChartPanel>

<style>
	.scroll {
		position: relative;
		overflow-x: auto;
	}
	.scroll:focus-visible {
		outline: 2px solid var(--focus-ring);
	}
	table {
		width: 100%;
		border-collapse: separate;
		border-spacing: 2px;
		background: none;
		font-size: 12.5px;
	}
	th,
	td {
		padding: 0;
		border: 0;
		background: none;
		font-weight: 400;
	}
	thead th {
		padding: 0 4px 2px;
		color: var(--ink-secondary);
		font-size: 12px;
		white-space: nowrap;
	}
	th:first-child {
		padding-right: 10px;
		text-align: left;
		white-space: nowrap;
	}
	th a {
		color: var(--ink);
		text-decoration: none;
	}
	th a:hover {
		text-decoration: underline;
	}
	.cell {
		display: grid;
		place-items: center;
		width: 100%;
		min-width: 52px;
		height: max(25px, var(--touch));
		padding: 0;
		border: 0;
		border-radius: 3px;
		font: inherit;
		font-weight: 600;
		font-variant-numeric: tabular-nums;
	}
	.none::after {
		content: '';
		width: 3px;
		height: 3px;
		border-radius: 50%;
		background: var(--chart-axis);
	}
	/* A provider that is not chosen loses its colors and keeps its numbers. */
	.dim .cell {
		background: var(--surface-alt) !important;
		color: var(--ink-muted) !important;
	}
	p {
		display: flex;
		gap: 12px;
		margin: 8px 0 0;
		color: var(--ink-secondary);
		font-size: 12px;
	}
	i {
		display: inline-block;
		width: 14px;
		height: 9px;
	}
	.all {
		padding-left: 10px;
		text-align: right;
		font-variant-numeric: tabular-nums;
		white-space: nowrap;
	}
</style>
