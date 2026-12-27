<script lang="ts">
	/** Sites and data centers on the map, and which data center carries the traffic of each site. */
	import { api } from '../api/client.ts';
	import { viewFor } from '../api/view.ts';
	import { chart, useAnswer, useGet } from '../ask/ask.ts';
	import SiteMap from '../charts/SiteMap.svelte';
	import { both, whole } from '../format.ts';
	import Panel from '../frame/Panel.svelte';
	import { focus } from '../state/focus.svelte.ts';
	import type { Numbers } from '../table/numbers.ts';
	import { linkOf } from '../links.ts';
	import { measure } from './choices.ts';
	import { together, watch } from './pages.svelte.ts';
	import { pickOf } from './pick.ts';

	let {
		span = 7,
		height = 500,
		full
	}: { span?: number; height?: number; full?: string } = $props();
	const MOST = 500;
	let zoom = $state(1);
	const places = useGet(
		() => ['sites', 'all'],
		(signal) => api.GET('/sites', { params: { query: { limit: 1000 } }, signal })
	);
	const question = $derived(
		chart(
			{ kind: 'ranking', group_by: ['near.site'], limit: MOST, measure: measure() },
			'near.site'
		)
	);
	const traffic = useAnswer(() => question);
	/** Which data center is on the way is seen by the hubs. A chosen router is another one, so then there are no lines. */
	const routed = $derived(viewFor('counted', focus.terms) === 'interface');
	const hubs = useAnswer(() =>
		routed
			? null
			: chart({
					kind: 'ranking',
					view: 'interface',
					group_by: ['near.site', 'data_center'],
					limit: MOST,
					measure: measure()
				})
	);
	const rows = $derived(new Map(traffic.data?.rows.map((r) => [r.key[0]?.id ?? '', r])));
	/** A site that is not in a whole answer had no traffic. When rows were cut, or there is no answer, nobody knows. */
	const none = $derived(traffic.data && traffic.data.rest.count === 0 ? 0 : null);
	const value = $derived((id: number): number | null => {
		const row = rows.get(String(id));
		return row ? whole(row) : none;
	});
	const lines = $derived(
		(routed ? [] : (hubs.data?.rows ?? [])).map((r) => ({
			from: r.key[0]?.id ?? '',
			to: r.key[1]?.id ?? '',
			value: both(r)
		}))
	);
	const numbers = $derived((items: { id: number; code: string; name: string }[]): Numbers => {
		const unit = traffic.data?.measure ?? measure();
		return {
			columns: [
				{ name: 'Site' },
				{ name: 'Name' },
				{ name: 'In', measure: unit },
				{ name: 'Out', measure: unit }
			],
			rows: items.map((s) => {
				const row = rows.get(String(s.id));
				return {
					href: linkOf('site', String(s.id)),
					cells: [s.code, s.name, row ? row.in : none, row ? row.out : none]
				};
			})
		};
	});
	const ask = together(places, traffic);
	watch(hubs);
</script>

<Panel
	title="Sites and data centers"
	{...hubs.error ? { note: 'The lines to the data centers are not known' } : {}}
	{span}
	{height}
	{ask}
	{question}
	steps={[1, 1.5, 2.25, 3.4, 5]}
	bind:step={zoom}
	stepNames={['Zoom out', 'Zoom in']}
	empty={(p) => p.items.length === 0}
	table={(p) => numbers(p.items)}
	{...full ? { full } : {}}
>
	{#snippet children(p)}
		<SiteMap
			sites={p.items.map((s) => ({
				id: String(s.id),
				name: s.code,
				detail: s.name,
				kind: s.kind,
				internet: s.kind === 'gateway',
				longitude: s.longitude,
				latitude: s.latitude,
				value: value(s.id)
			}))}
			measure={traffic.data?.measure ?? measure()}
			picked={focus.picked('site')}
			{lines}
			bind:zoom
			onpick={pickOf('near.site')}
		/>
	{/snippet}
</Panel>
