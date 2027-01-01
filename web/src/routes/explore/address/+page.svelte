<script lang="ts">
	/** One address, or two and what went between them. The addresses come from the selection, never from this page's own. */
	import AddressCard from '#lib/explore/AddressCard.svelte';
	import AddressWays from '#lib/explore/AddressWays.svelte';
	import ConversationsPanel from '#lib/explore/ConversationsPanel.svelte';
	import { some } from '#lib/explore/fields.ts';
	import OtherEndPanel from '#lib/explore/OtherEndPanel.svelte';
	import RankPanel from '#lib/explore/RankPanel.svelte';
	import { subjectOf } from '#lib/explore/subject.ts';
	import TrafficPanel from '#lib/explore/TrafficPanel.svelte';
	import Said from '#lib/frame/Said.svelte';
	import { focus } from '#lib/state/focus.svelte.ts';

	const subject = $derived(subjectOf(focus.terms));
	const [service] = some('service');
</script>

{#if subject.kind === 'pair'}
	<div class="grid">
		<AddressWays address={subject.near} />
		<AddressWays address={subject.far} />
		<TrafficPanel span={8} />
		<div class="stack">
			<AddressCard address={subject.near} />
			<AddressCard address={subject.far} />
		</div>
		<ConversationsPanel />
	</div>
{:else if subject.kind === 'address'}
	<div class="grid">
		<AddressWays address={subject.address} />
		<TrafficPanel span={8} />
		<div class="stack">
			<AddressCard address={subject.address} />
			<OtherEndPanel />
		</div>
		<RankPanel
			title="Who it talks to"
			field="far.host"
			name="Host"
			span={6}
			start={12}
			height={360}
		/>
		{#if service}
			<RankPanel
				title="By service"
				note="Protocol, and port of the side that answered"
				field={service.id}
				name={service.name}
				span={6}
				start={12}
				height={360}
			/>
		{/if}
		<ConversationsPanel />
	</div>
{:else}
	<Said
		nothing="Type an address in the search box, such as 192.0.2.77. For the traffic between two, type 192.0.2.77 <-> 198.51.100.14."
		height={320}
	/>
{/if}
