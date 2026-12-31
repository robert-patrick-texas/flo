<script lang="ts">
	/** What an enterprise server is: its addresses with what flo knows of each, and who changed it last. */
	import { isRange, knownOf, outsideOf, serviceOf, type Server } from '../admin/enterprise.ts';
	import { systemName } from '../admin/sources.ts';
	import type { Asked } from '../ask/ask.ts';
	import { count } from '../format.ts';
	import Panel from '../frame/Panel.svelte';
	import { at } from '../time.ts';
	import { toHost } from './open.ts';

	let { name, ask }: { name: string; ask: Asked<{ server: Server }> } = $props();
	/** More stay behind a button. */
	const SHOWN = 8;
	let all = $state(false);
	const facts = (s: Server): [string, string][] =>
		(
			[
				['Note', s.note ?? ''],
				['Since', at(s.from, '')],
				['Until', at(s.to, '')],
				['Source', systemName(s.source)],
				['Changed', at(s.changed_at, '')],
				['By', s.updated_by ?? '']
			] satisfies [string, string][]
		).filter(([, v]) => v);
</script>

<Panel title={name} span={4} height={220} {ask}>
	{#snippet children({ server: s })}
		<h3>Inside</h3>
		<ul>
			{#each all ? s.entries : s.entries.slice(0, SHOWN) as e, i (i)}
				<li>
					{#if isRange(e.range)}{e.range}{:else}<button
							class="quiet"
							title="Open the page of this address"
							onclick={() => toHost(e.range, '/servers')}
						>
							{e.range}
						</button>{/if}<span>, {serviceOf(e)}</span>
					{#if e.public === 'other'}<small class="second">Public at {outsideOf(e)}, by NAT</small>
					{:else if e.public === 'same'}<small class="second">
							Public at this address, without NAT
						</small>{/if}
					{#if knownOf(e)}<small class="second">{knownOf(e)}</small>{/if}
				</li>
			{:else}<li>No address</li>{/each}
		</ul>
		{#if s.entries.length > SHOWN}<button
				class="quiet more"
				aria-expanded={all}
				onclick={() => (all = !all)}
			>
				{all ? 'Fewer' : `${count(s.entries.length - SHOWN)} more`}<span class="sr-only">
					addresses
				</span>
			</button>{/if}
		<dl>
			{#each facts(s) as [what, text] (what)}<dt>{what}</dt>
				<dd>{text}</dd>{/each}
		</dl>
	{/snippet}
</Panel>

<style>
	h3 {
		margin: 0 0 4px;
		color: var(--ink-muted);
		font: 400 13px/20px var(--font-body);
		letter-spacing: 0;
	}
	ul {
		display: grid;
		gap: 6px;
		margin: 0;
		padding: 0;
		font-size: 13.5px;
		list-style: none;
		overflow-wrap: anywhere;
	}
	li .quiet {
		display: inline;
		min-height: max(20px, var(--touch));
		padding: 0;
		font-size: inherit;
		white-space: normal;
	}
	.more {
		justify-self: start;
		margin-left: -6px;
	}
	dl {
		display: grid;
		grid-template-columns: 72px minmax(0, 1fr);
		gap: 5px 12px;
		margin: 12px 0 0;
		font-size: 13.5px;
	}
	dt {
		color: var(--ink-muted);
	}
	dd {
		margin: 0;
		overflow-wrap: anywhere;
	}
</style>
