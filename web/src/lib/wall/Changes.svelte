<script lang="ts">
	/** Which applications changed most since the day before. */
	import { chart, useAnswer } from '../ask/ask.ts';
	import { changeOf, shareWords } from '../charts/change.ts';
	import { colorOf, ranked } from '../charts/series.ts';
	import { signed } from '../format.ts';
	import { slight, troubleOf, unsure } from '../frame/states.ts';

	const MOST = 3;
	const changes = useAnswer(() =>
		chart({
			kind: 'ranking',
			group_by: ['app'],
			limit: MOST,
			order: 'change',
			compare: { with: 'day-before' }
		})
	);
	const doubt = $derived(changes.data && unsure(changes.data.info, changes.data.before));
</script>

<h3>Changed most since the day before</h3>
{#if changes.error}<p class="doubt">▲ Not known. {troubleOf(changes.error).title}</p>
{:else if !changes.data}<p>Reading both days</p>
{:else}
	{const rows = $derived(ranked(changes.data))}
	{#each rows as r (r.id)}
		{const c = $derived(changeOf(r))}
		<p class="change">
			<i style:background={colorOf(r)}></i>
			<b>{r.name}</b>
			{#if c.by === null}<small>not known</small>
			{:else}
				{const [n, u] = $derived(signed(c.by).split(' '))}
				<strong>{n}<small>&nbsp;{u}</small></strong>
				<small class="share">{shareWords(c)}</small>
			{/if}
		</p>
	{/each}
	{#if doubt}
		<p class={{ doubt: !slight(changes.data.info, changes.data.before) }}>
			▲ {rows.length > 0 ? 'Not sure' : 'Not known'}: {doubt}
		</p>
	{:else if rows.length === 0}<p>Nothing changed</p>{/if}
{/if}

<style>
	.change {
		display: grid;
		grid-template-columns: auto minmax(0, 1fr) auto 58px;
		gap: 10px;
		align-items: baseline;
		padding: 7px 0;
		border-top: 1px solid var(--edge-control);
	}
	i {
		width: 10px;
		height: 10px;
		border-radius: 2px;
	}
	b {
		overflow: hidden;
		color: var(--ink);
		font-size: 16px;
		font-weight: 600;
		line-height: 21px;
		text-overflow: ellipsis;
		white-space: nowrap;
	}
	strong {
		color: var(--ink);
		font-size: 20px;
		font-weight: 600;
		font-variant-numeric: tabular-nums;
	}
	small {
		color: var(--ink-muted);
		font-weight: 400;
	}
	.share {
		text-align: right;
		white-space: nowrap;
	}
</style>
