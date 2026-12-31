<script lang="ts">
	/** The routers that recorded one conversation, in the order of the path, and which record counts. */
	import type { Schema } from '../api/client.ts';
	import Dialog from '../forms/Dialog.svelte';
	import { plural, words } from '../format.ts';
	import { pageOf } from '../entity/open.ts';
	import { when } from '../time.ts';
	import { appOf, lasted, MARKS, STARTED, toPair } from './records.ts';

	let { talk, onclose }: { talk: Schema['Conversation']; onclose: () => void } = $props();
	const WAYS = [
		['out', '↓ Outbound, from here'],
		['in', '↑ Inbound, to here']
	] as const;
	const name = (e: Schema['FlowEnd']): string => e.name.split('.')[0] || e.address;
</script>

{#snippet line(of: Schema['Ref'])}
	{#if pageOf(of)}<a href={pageOf(of)}>{of.name}</a>{:else}not known{/if}
{/snippet}

<Dialog title="{name(talk.near)} and {name(talk.far)}" {onclose}>
	<p>
		<b>{appOf(talk)}</b>. Began {when(Date.parse(talk.start))}, lasted {lasted(talk)}. Started: {STARTED[
			talk.initiator
		]}.
	</p>
	{#each WAYS as [way, title] (way)}
		{const rows = $derived(talk.seen_by.filter((s) => s.direction === way))}
		<h3>{title}</h3>
		{#if rows.length > 0}
			<ol>
				{#each rows as s, i (i)}
					<li>
						<span class="who">
							<a href={pageOf(s.router)}>{s.router.name}</a>
							<small>{s.site.name}</small>
						</span>
						<span class={{ counted: s.mark === 'counted' }}>{MARKS[s.mark]}</span>
						<span class="line">
							{@render line(s.in_interface)} to {@render line(s.out_interface)}
						</span>
						<span class="line right">
							{words(s.bytes, 'bytes')}, {plural(s.packets, 'packet')}, {plural(
								s.records,
								'record'
							)}
						</span>
					</li>
				{/each}
			</ol>
		{:else}
			<p>No router saw this direction. Either nothing was sent, or it went by another router.</p>
		{/if}
	{/each}
	<p>
		Each direction counts once, at the router where it entered the network. The amounts of several
		routers are never added up.
	</p>
	{#snippet foot()}
		<button
			class="control"
			onclick={() => (toPair(talk.near.address, talk.far.address, '/insight/path'), onclose())}
		>
			Show the path
		</button>
		<button
			class="control"
			onclick={() => (toPair(talk.near.address, talk.far.address), onclose())}
		>
			Show only these two
		</button>
	{/snippet}
</Dialog>

<style>
	h3 {
		margin: 12px 0 2px;
		font: 600 13px/20px var(--font-body);
	}
	ol {
		margin: 0;
		padding: 0;
		list-style: none;
	}
	li {
		display: grid;
		grid-template-columns: minmax(0, 1fr) auto;
		gap: 0 12px;
		padding: 7px 0;
		border-bottom: 1px solid var(--border);
		font-size: 13.5px;
	}
	small,
	.line,
	p {
		color: var(--ink-secondary);
		font-size: 12.5px;
	}
	.right {
		text-align: right;
	}
	.counted {
		font-weight: 600;
	}
	p {
		margin: 6px 0 0;
	}
	@media (max-width: 760px) {
		li {
			grid-template-columns: minmax(0, 1fr);
		}
		.right {
			text-align: left;
		}
	}
</style>
