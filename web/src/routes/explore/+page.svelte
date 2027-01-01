<script lang="ts">
	/** The overview: what the traffic is, what changed, where it is, and who talks to what. */
	import AddressWays from '#lib/explore/AddressWays.svelte';
	import ChangePanel from '#lib/explore/ChangePanel.svelte';
	import { explore } from '#lib/explore/choices.ts';
	import MapPanel from '#lib/explore/MapPanel.svelte';
	import NetworksPanel from '#lib/explore/NetworksPanel.svelte';
	import OtherEndPanel from '#lib/explore/OtherEndPanel.svelte';
	import RankPanel from '#lib/explore/RankPanel.svelte';
	import SankeyPanel from '#lib/explore/SankeyPanel.svelte';
	import { subjectOf } from '#lib/explore/subject.ts';
	import TrafficPanel from '#lib/explore/TrafficPanel.svelte';
	import { hasOutside } from '#lib/explore/ways.ts';
	import WaysPanel from '#lib/explore/WaysPanel.svelte';
	import { focus } from '#lib/state/focus.svelte.ts';

	const subject = $derived(subjectOf(focus.terms));
	/** A server that only answers sends to many hosts too, and contacts none. */
	const BEGAN = { field: 'initiator', op: 'is' as const, values: ['near'] };
</script>

<div class="grid">
	<TrafficPanel height={450} full={explore('/time')} />
	<ChangePanel />
	<MapPanel full={explore('/map')} />
	<RankPanel
		title="Busiest sites"
		field="near.site"
		name="Site"
		span={5}
		height={500}
		steps={[5, 10, 18, 30, 50]}
		start={18}
		trend
		full={explore('/rankings', { by: 'near.site' })}
	/>
	<SankeyPanel full={explore('/sankey')} />
	<div class="stack">
		<OtherEndPanel />
		<RankPanel
			title="Busiest hosts"
			field="near.host"
			name="Host"
			height={300}
			full={explore('/rankings', { by: 'near.host' })}
		/>
	</div>
	<RankPanel
		title="Hosts contacting the most hosts"
		field="near.host"
		name="Host"
		of="hosts"
		direction="out"
		order="out"
		also={BEGAN}
		steps={[5, 8, 12, 20, 50]}
		start={12}
		height={420}
		full={focus.hrefOf(
			'/explore/rankings',
			{ ...focus.ask(), selection: [...focus.terms, BEGAN] },
			{ options: { by: 'near.host', order: 'hosts' } }
		)}
	/>
	<NetworksPanel full={explore('/heatmap')} />
	{#if subject.kind === 'pair'}
		<AddressWays address={subject.near} />
		<AddressWays address={subject.far} />
	{:else if hasOutside(focus.terms)}
		<WaysPanel perhaps />
	{:else if subject.kind === 'address'}
		<AddressWays address={subject.address} />
	{/if}
</div>
