<script lang="ts">
	/** Each published version of the settings, and the way back to it. */
	import { api, type Schema } from '../api/client.ts';
	import type { Col } from '../table/DataTable.svelte';
	import Badge from './Badge.svelte';
	import Editor from './Editor.svelte';
	import Listing from './Listing.svelte';
	import { usePages } from './lists.ts';
	import { at } from './words.ts';

	type Row = Schema['SettingsVersion'];
	let going = $state.raw<Row | null>(null);
	const versions = usePages(
		() => ['settings-versions'],
		(page, signal) => api.GET('/settings-versions', { params: { query: page }, signal })
	);
	const cols: Col<Row>[] = [
		{ id: 'version', name: 'Version', cell: version, right: true },
		{ id: 'at', name: 'When', text: (r) => at(r.at) },
		{ id: 'by', name: 'By', text: (r) => r.by },
		{ id: 'summary', name: 'What', cell: summary },
		{ id: 'do', name: 'Do', cell: act }
	];
</script>

{#snippet version(r: Row)}{r.version}{/snippet}
{#snippet summary(r: Row)}
	{r.summary}
	{#if r.loaded}<Badge tone="good" text="The collector uses it" />{/if}
	{#if r.restores}<small>The same as version {r.restores}</small>{/if}
{/snippet}
{#snippet act(r: Row)}
	{#if r.can_restore && !r.loaded}<button class="quiet" onclick={() => (going = r)}>
			Go back<span class="sr-only"> to version {r.version}</span>
		</button>{/if}
{/snippet}

<Listing
	title="Published settings"
	ask={versions}
	{cols}
	key={(r) => String(r.version)}
	nothing="Nothing is published yet."
/>
{#if going}
	{const r = $derived(going)}
	<Editor
		title="Go back to version {r.version}?"
		main="Go back"
		said="The settings are those of version {r.version} again."
		onclose={() => (going = null)}
		send={(dry_run) =>
			api.POST('/settings-versions/{id}/restore', {
				params: { path: { id: r.version }, query: { dry_run } }
			})}
	>
		<p>
			flo makes a new version with the address data, routers, interfaces and definitions of
			{at(r.at)}. Users, tokens and dashboards stay as they are.
		</p>
	</Editor>
{/if}

<style>
	small {
		display: block;
		color: var(--ink-muted);
	}
	p {
		margin: 0;
	}
</style>
