<script lang="ts">
	/** Adds or changes a region, or a location in a site: both are little more than a name. */
	import { untrack } from 'svelte';
	import { api, type Schema } from '../api/client.ts';
	import Check from '../forms/Check.svelte';
	import Field from '../forms/Field.svelte';
	import Editor from './Editor.svelte';
	import { choices, siteName, useSites } from './lists.ts';

	interface Props {
		kind: 'region' | 'location';
		region?: Schema['Region'] | undefined;
		location?: Schema['Location'] | undefined;
		onclose: () => void;
	}
	let { kind, region, location, onclose }: Props = $props();
	const old = untrack(() => region ?? location);
	const isRegion = $derived(kind === 'region');
	const sites = useSites();
	let name = $state(old?.name ?? '');
	let code = $state(untrack(() => region?.code ?? ''));
	const stored = untrack(() => location?.site_id);
	let site = $state(stored === undefined ? '' : String(stored));
	let enabled = $state(old?.enabled ?? true);

	function send(dry_run: boolean) {
		const with_ = old && { path: { id: old.id }, query: { revision: old.revision, dry_run } };
		const query = { query: { dry_run } };
		if (isRegion) {
			const body = { name: name.trim(), ...(code.trim() ? { code: code.trim() } : {}), enabled };
			return with_
				? api.PUT('/regions/{id}', { params: with_, body })
				: api.POST('/regions', { params: query, body });
		}
		const body = { name: name.trim(), site_id: Number(site), enabled };
		return with_
			? api.PUT('/locations/{id}', { params: with_, body })
			: api.POST('/locations', { params: query, body });
	}
</script>

<Editor
	title={old ? `Change ${old.name}` : `Add a ${kind}`}
	said="{name} is saved."
	{onclose}
	{send}
>
	{#snippet children(wrong)}
		<Field label="Name" required maxlength={120} bind:value={name} error={wrong.of('name')} />
		{#if isRegion}<Field label="Code" maxlength={32} bind:value={code} error={wrong.of('code')} />
		{:else}<Field
				label="Site"
				required
				bind:value={site}
				options={choices(sites.data, siteName, 'Choose a site', { id: stored })}
				error={wrong.of('site_id')}
				help="It only says where a router stands. No report uses it."
			/>{/if}
		{#if old}<Check label="In use" bind:checked={enabled} />{/if}
	{/snippet}
</Editor>
