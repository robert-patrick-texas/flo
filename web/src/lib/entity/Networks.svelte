<script lang="ts">
	/** Networks that a host contacts for the first time, as far back as the records go. */
	import type { Schema } from '../api/client.ts';
	import { plural } from '../format.ts';
	import { at } from '../time.ts';
	import { narrow } from '../explore/pick.ts';

	let { list, since }: { list: readonly Schema['Ref'][]; since?: string | undefined } = $props();
	const show = (r: Schema['Ref']): void =>
		narrow([{ field: `far.${r.kind}`, id: r.id, name: r.name }]);
</script>

{#if !since}
	<p>
		flo has no records from before this period, so nobody knows what is new. Choose a shorter
		period.
	</p>
{:else if list.length === 0}
	<p>None. It contacted every network of this period before. flo looked back to {at(since)}.</p>
{:else}
	<ul>
		{#each list as r (r.kind + r.id)}
			<li>
				<button class="quiet" title="Show only {r.name}" onclick={() => show(r)}>{r.name}</button>
				{#if r.detail}<small>{r.detail}</small>{/if}
			</li>
		{/each}
	</ul>
	<p>{plural(list.length, 'network')} that it did not contact since {at(since)}.</p>
{/if}

<style>
	ul {
		max-height: 280px;
		margin: 0;
		padding: 0;
		overflow: auto;
		list-style: none;
	}
	li {
		display: flex;
		align-items: baseline;
		gap: 8px;
		padding: 2px 0;
	}
	li + li {
		border-top: 1px solid var(--border);
	}
	.quiet {
		margin-left: -6px;
		font-size: 13.5px;
	}
	small,
	p {
		color: var(--ink-muted);
		font-size: 12.5px;
	}
	p {
		margin: 8px 0 0;
	}
</style>
