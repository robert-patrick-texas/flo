<script lang="ts">
	/** Shares of the whole, one square for each percent. */
	import OtherEndPanel from '#lib/explore/OtherEndPanel.svelte';
	import { some } from '#lib/explore/fields.ts';
	import SharePanel from '#lib/explore/SharePanel.svelte';

	const PARTS = some(
		'initiator',
		'near.site',
		'near.organization',
		'near.label',
		'far.provider',
		'group',
		'app',
		'protocol'
	);
</script>

<div class="grid">
	<OtherEndPanel />
	{#each PARTS as by (by.id)}<SharePanel {by} />{/each}
</div>
