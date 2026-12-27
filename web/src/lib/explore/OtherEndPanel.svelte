<script lang="ts">
	/** Where the other end is: in a data center, in a cloud, elsewhere on the Internet, or at a field site. */
	import { api } from '../api/client.ts';
	import { useGet, type Answered } from '../ask/ask.ts';
	import Waffle from '../charts/Waffle.svelte';
	import { words } from '../format.ts';
	import { isChosen } from '../state/terms.ts';
	import ChartPanel from './ChartPanel.svelte';
	import { measure } from './choices.ts';
	import { byNetwork, SITE } from './networks.ts';
	import { together, useNetworks } from './pages.svelte.ts';
	import { placesOf, stayed } from './where.ts';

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
	/** What stayed at the one site that the answer is about. */
	const local = $derived((a: Answered): number | null => {
		const near = (a.asked.selection ?? []).filter((t) => isChosen(t, 'near.site'));
		const [site, more] = near.flatMap((t) => t.values);
		return site && !more ? stayed(a, site) : null;
	});
</script>

<ChartPanel
	title="Where the other end is"
	span={4}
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
		{#if local(a)}<p>{words(local(a), a.measure)} of it never left the site.</p>{/if}
		{#if nowhere && nowhere.value !== 0}
			<p>Not in the squares: {words(nowhere.value, a.measure)} at no known place.</p>
		{/if}
	{/snippet}
</ChartPanel>

<style>
	p {
		margin: 10px 0 0;
		color: var(--ink-muted);
		font-size: 12.5px;
	}
</style>
