<script lang="ts">
	/**
	 * Which circuit needs to be larger, and when? Each circuit against its rate, how it grows, main beside backup, and whether the
	 * traffic is as usual. A click on a circuit chooses it: then the page shows it over time, and what uses it.
	 */
	import { api } from '#lib/api/client.ts';
	import Tiles from '#lib/admin/Tiles.svelte';
	import { useGet } from '#lib/ask/ask.ts';
	import { scopeOf } from '#lib/explore/subject.ts';
	import { barWords } from '#lib/explore/use.ts';
	import { plural } from '#lib/format.ts';
	import Panel from '#lib/frame/Panel.svelte';
	import Partial from '#lib/frame/Partial.svelte';
	import Said from '#lib/frame/Said.svelte';
	import { rooted } from '#lib/root.ts';
	import { focus } from '#lib/state/focus.svelte.ts';
	import { session } from '#lib/state/session.svelte.ts';
	import { isChosen } from '#lib/state/terms.ts';
	import { sorted } from '#lib/table/sort.ts';
	import Detail from './Detail.svelte';
	import Pairs from './Pairs.svelte';
	import UsualPanel from './UsualPanel.svelte';
	import { facts, headline, ofPairs, ofUses, ORDERS, PAIRS, pairs } from './use.ts';
	import UseTable from './UseTable.svelte';

	/** The list keeps its rows after a click on one of them, as every chart does. */
	const body = $derived(focus.ask('circuit'));
	const uses = useGet(
		() => ['capacity', 'circuits', body],
		(signal) => api.POST('/capacity/circuits', { body, signal })
	);
	const all = $derived(uses.data?.items ?? []);
	const info = $derived(uses.data?.info);
	const both = $derived(pairs(all));
	const chosen = $derived(focus.picked('circuit'));
	const one = $derived(chosen.length === 1 ? chosen[0] : undefined);
	/** The scope is that of the list, and not of the circuit that was chosen in it. */
	const scope = $derived(scopeOf(focus.terms.filter((t) => !isChosen(t, 'circuit'))));

	let grid = $state<HTMLElement>();
	/** The chosen circuit opens below the list, and that can be below the window. A page that opens with one stays at its headline. */
	let last: string | null | undefined = null;
	$effect(() => {
		// The first panel is the list, and the next one is the circuit over time.
		if (last !== null && one && one !== last)
			grid?.children[1]?.scrollIntoView({ block: 'nearest' });
		last = one;
	});

	const STEPS = [10, 25, 50, 100, 500, 2000];
	let rows = $state(10);
	/** The API gives the fullest first. */
	let order = $state('');
	const list = $derived.by(() => {
		const by = ORDERS[order.replace(/^-/, '')];
		return by ? sorted(all, by, order.startsWith('-')) : all;
	});
</script>

<svelte:head><title>Capacity · flo</title></svelte:head>
<main>
	<div class="hero">
		<div class={{ old: uses.isPlaceholderData }}>
			<h1>
				<span class="of">{scope}:</span>
				{#if uses.error}no answer{:else if uses.data}{headline(
						all,
						info?.coverage.status === 'complete'
					)}{/if}
			</h1>
			<p class="lead">
				Each way of a circuit has the whole rate for itself. {barWords()}
				{#if all.length > 0}Choose a circuit to see it over time.{/if}
			</p>
		</div>
	</div>
	<Partial {info} />
	{#if uses.data && all.length > 0}
		<div class="tiles"><Tiles tiles={facts(all, Date.parse(uses.data.info.to))} /></div>
	{/if}
	<div class="grid" bind:this={grid}>
		<Panel
			title="Circuits against their rate"
			note={uses.data
				? all.length > rows
					? `${rows} of ${plural(all.length, 'circuit')}`
					: plural(all.length, 'circuit')
				: undefined}
			ask={uses}
			pin={{ source: 'listCircuitUse', ask: () => ({ ...body }) }}
			height={320}
			table={(a) => ofUses(a.items)}
			steps={STEPS.filter((s, i) => s <= all.length || (STEPS[i - 1] ?? 0) < all.length)}
			bind:step={rows}
			stepNames={['Fewer circuits', 'More circuits']}
		>
			{#snippet children(a)}
				{#if a.items.length === 0}
					<Said
						nothing={focus.empty
							? 'No circuit yet. An admin adds them, with their rates, under Admin, Circuits.'
							: 'No circuit is here. Take a part of the selection away.'}
						height={200}
					/>
					{#if focus.empty && session.may('admin')}<p>
							<a href={rooted('/admin/circuits')}>Add circuits</a>
						</p>{/if}
				{:else}
					<UseTable all={list} {rows} bind:order {chosen} />
				{/if}
			{/snippet}
		</Panel>
		{#if one}<Detail id={one} />{/if}
		{#if both.length > 0}
			<Panel
				title="Main and backup"
				note="How much of the traffic the backup carries"
				span={5}
				ask={uses}
				pin={{ source: 'listCircuitUse', visual: PAIRS, ask: () => ({ ...body }) }}
				height={260}
				table={(a) => ofPairs(pairs(a.items))}
			>
				{#snippet children(a)}<Pairs rows={pairs(a.items)} />{/snippet}
			</Panel>
		{/if}
		<UsualPanel span={both.length > 0 ? 7 : 12} />
	</div>
</main>

<style>
	.tiles {
		margin-bottom: 16px;
	}
	.old {
		opacity: 0.55;
	}
	p {
		text-align: center;
	}
	.lead {
		text-align: left;
	}
</style>
