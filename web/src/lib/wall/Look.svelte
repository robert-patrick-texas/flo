<script lang="ts">
	/** The open alerts that need a look first. */
	import { NONE_HERE, RULELESS, ruleless, UNCHECKED, unchecked } from '../alerts/alerts.ts';
	import { useStatus } from '../ask/ask.ts';
	import { plural } from '../format.ts';
	import Icon from '../frame/Icon.svelte';
	import { troubleOf } from '../frame/states.ts';
	import { length } from '../time.ts';
	import { useNeedsALook } from './data.ts';

	let { now }: { now: number } = $props();
	const look = useNeedsALook();
	const status = useStatus();
	const blind = $derived(unchecked(status.data));
	const since = (t: string): string => length(Math.max(0, now - Date.parse(t)) / 1000);
</script>

<h3>
	Needs a look
	{#if look.data && look.data.open > look.data.needs_a_look.length}
		<small>{look.data.needs_a_look.length} of {plural(look.data.open, 'alert')}</small>
	{/if}
</h3>
{#if look.error}<p class="doubt">▲ The alerts are not known. {troubleOf(look.error).title}</p>
{:else if !look.data}<p>Reading the alerts</p>
{:else}
	<ul>
		{#if blind}<li><Icon name="bell" size={21} /><b>▲ {UNCHECKED}</b></li>{/if}
		{#each look.data.needs_a_look as n, i (i)}
			<li class={n.severity}>
				<Icon name={n.severity === 'critical' ? 'shield' : 'bell'} size={21} />
				<span>
					<b>
						<span class="sr-only">
							{n.severity === 'critical' ? 'Critical: ' : 'Warning: '}
						</span>{n.title}
					</b>
					<small>{n.why}</small>
				</span>
				<time>{since(n.opened_at)}</time>
			</li>
		{:else}
			{#if !blind}<li class="none">
					<Icon name="bell" size={21} /><b>{ruleless(status.data) ? RULELESS : NONE_HERE}</b>
				</li>{/if}
		{/each}
	</ul>
{/if}

<style>
	h3 {
		display: flex;
		justify-content: space-between;
	}
	ul {
		margin: 0;
		padding: 0;
		list-style: none;
	}
	li {
		display: grid;
		grid-template-columns: auto minmax(0, 1fr) auto;
		gap: 11px;
		align-items: start;
		padding: 9px 0;
		border-top: 1px solid var(--edge-control);
		color: var(--ink-warning);
	}
	.critical {
		color: var(--ink-error);
	}
	.none {
		color: var(--ink-muted);
	}
	b {
		display: block;
		color: var(--ink);
		font-size: 16px;
		font-weight: 600;
		line-height: 21px;
	}
	small {
		color: var(--ink-muted);
		font-weight: 400;
	}
	li small {
		display: -webkit-box;
		overflow: hidden;
		color: var(--ink-secondary);
		font-size: 13px;
		line-height: 18px;
		-webkit-box-orient: vertical;
		-webkit-line-clamp: 2;
		line-clamp: 2;
	}
	time {
		color: var(--ink-secondary);
		font-size: 13px;
		font-variant-numeric: tabular-nums;
		line-height: 21px;
	}
</style>
