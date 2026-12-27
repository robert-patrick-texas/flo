<script lang="ts">
	/** The hosts of a line or of a router: those of its site, and those that they talk to. */
	import type { Schema } from '../api/client.ts';
	import type { Measure } from '../format.ts';
	import { atSite } from './line.ts';
	import RankPanel from './RankPanel.svelte';

	interface Props {
		site: Schema['Ref'];
		span?: number;
		height?: number;
		of?: Measure;
	}
	let { site, ...look }: Props = $props();
	const { also, note } = $derived(atSite(site));
</script>

<RankPanel title="Hosts at {site.name}" field="near.host" name="Host" {note} {also} {...look} />
<RankPanel title="Hosts that {site.name} talks to" field="far.host" name="Host" {also} {...look} />
