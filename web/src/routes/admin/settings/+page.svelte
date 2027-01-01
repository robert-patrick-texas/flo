<script lang="ts">
	/** The options of the server, the published versions, the limits of checks, and the links to other tools. */
	import Links from '#lib/admin/Links.svelte';
	import Options from '#lib/admin/Options.svelte';
	import Tabs from '#lib/admin/Tabs.svelte';
	import Title from '#lib/admin/Title.svelte';
	import Versions from '#lib/admin/Versions.svelte';
	import Limits from './Limits.svelte';
	import { focus } from '#lib/state/focus.svelte.ts';
	import { session } from '#lib/state/session.svelte.ts';
	import { zoneName } from '#lib/time.ts';

	const show = $derived(focus.option('show') ?? 'versions');
</script>

<Title
	title="Settings"
	lead="flo {session.version?.version}. All pages show the time of {zoneName().replaceAll(
		'_',
		' '
	)}."
/>
<Tabs
	label="What to show"
	options={[
		{ value: 'versions', name: 'Versions' },
		{ value: 'options', name: 'Options' },
		{ value: 'limits', name: 'Limits' },
		{ value: 'links', name: 'Links' }
	]}
/>
{#if show === 'options'}<Options />{:else if show === 'limits'}<Limits
	/>{:else if show === 'links'}<Links />{:else}<Versions />{/if}
