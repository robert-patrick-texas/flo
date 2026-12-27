<script lang="ts">
	/** Where the other end is: in a data center, in a cloud, elsewhere on the Internet, or at another site. */
	import { api } from '../api/client.ts';
	import { useGet } from '../ask/ask.ts';
	import Waffle from '../charts/Waffle.svelte';
	import { words } from '../format.ts';
	import Panel from '../frame/Panel.svelte';
	import { measure } from './choices.ts';
	import { byNetwork, SITE } from './networks.ts';
	import { together, useNetworks } from './pages.svelte.ts';
	import { placesOf } from './where.ts';

	let { span = 4 }: { span?: number } = $props();
	const question = $derived(
		byNetwork({ kind: 'ranking', group_by: [SITE], limit: 500, measure: measure() })
	);
	const networks = useNetworks(() => question);
	const sites = useGet(
		() => ['sites', 'all'],
		(signal) => api.GET('/sites', { params: { query: { limit: 1000 } }, signal })
	);
	const kinds = $derived(new Map(sites.data?.items.map((s) => [String(s.id), s.kind])));
	/** Without the list of sites nobody knows which one is a data center. */
	const ask = together(networks, sites);
</script>

<Panel
	title="Where the other end is"
	{span}
	height={180}
	{ask}
	{question}
	empty={(a) => a.rows.length === 0}
	table={(a) => ({
		columns: [{ name: 'Other end' }, { name: 'Traffic', measure: a.measure }],
		rows: placesOf(a, kinds).map((p) => ({ cells: [p.name, p.value] }))
	})}
>
	{#snippet children(a)}
		{const parts = $derived(placesOf(a, kinds))}
		{const nowhere = $derived(parts.find((p) => p.id === 'nowhere'))}
		<Waffle parts={parts.filter((p) => p !== nowhere)} measure={a.measure} />
		{#if nowhere && nowhere.value !== 0}
			<p>Not in the squares: {words(nowhere.value, a.measure)} at no known place.</p>
		{/if}
	{/snippet}
</Panel>

<style>
	p {
		margin: 10px 0 0;
		color: var(--ink-muted);
		font-size: 12.5px;
	}
</style>
