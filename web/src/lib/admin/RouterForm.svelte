<script lang="ts">
	/** Adds or changes a router. */
	import { untrack } from 'svelte';
	import { api, type Schema } from '../api/client.ts';
	import { useGet } from '../ask/ask.ts';
	import Check from '../forms/Check.svelte';
	import Field from '../forms/Field.svelte';
	import Editor from './Editor.svelte';
	import { choices, idOf, siteName, useSites } from './lists.ts';
	import Supplied from './Supplied.svelte';
	import { NAMERS, POSITIONS } from './words.ts';

	let { router, onclose }: { router?: Schema['Router'] | undefined; onclose: () => void } =
		$props();
	const old = untrack(() => router);
	const sites = useSites();
	const locations = useGet(
		() => ['locations', 'choices'],
		(signal) => api.GET('/locations', { params: { query: { limit: 1000 } }, signal })
	);
	const credentials = useGet(
		() => ['snmp-credentials', 'choices'],
		(signal) => api.GET('/snmp-credentials', { params: { query: { limit: 1000 } }, signal })
	);
	const text = (id: number | null | undefined): string => (id == null ? '' : String(id));

	let name = $state(old?.name ?? '');
	let address = $state(old?.address ?? '');
	let site = $state(text(old?.site_id));
	let location = $state(text(old?.location_id));
	let position = $state(old?.position ?? '');
	let from = $state<string>(old?.interfaces_from ?? 'snmp');
	let ask = $state(old?.snmp_address ?? '');
	let credential = $state(text(old?.snmp_credential_id));
	let note = $state(old?.note ?? '');
	let enabled = $state(old?.enabled ?? true);
	const here = $derived(
		locations.data && { items: locations.data.items.filter((l) => String(l.site_id) === site) }
	);
	/** The stored location, while the site is the stored one. The list may not have it: it can be disabled. */
	const stored = $derived(old && site === text(old.site_id) ? { id: old.location_id } : undefined);
	const places = $derived(choices(here, (l) => l.name, 'Not said', stored));
	/** A location belongs to one site, so another site takes it away. */
	const place = $derived(places.some((p) => p.value === location) ? location : '');
	const body = $derived<Schema['RouterInput']>({
		name: name.trim(),
		address: address.trim(),
		site_id: Number(site),
		location_id: idOf(place),
		position,
		interfaces_from: from as Schema['RouterInput']['interfaces_from'],
		...(ask.trim() ? { snmp_address: ask.trim() } : {}),
		snmp_credential_id: idOf(credential),
		note: note.trim(),
		enabled
	});
</script>

<Editor
	title={old ? `Change ${old.name}` : 'Add a router'}
	said="{name} is saved."
	{onclose}
	send={(dry_run) =>
		old
			? api.PUT('/routers/{id}', {
					params: { path: { id: old.id }, query: { revision: old.revision, dry_run } },
					body
				})
			: api.POST('/routers', { params: { query: { dry_run } }, body })}
>
	{#snippet children(wrong)}
		<Supplied source={old?.source} />
		<Field label="Name" required maxlength={120} bind:value={name} error={wrong.of('name')} />
		<Field
			label="Sending address"
			required
			maxlength={45}
			bind:value={address}
			error={wrong.of('address')}
			help="The address that its flows come from. No other router may have it."
		/>
		<Field
			label="Site"
			required
			bind:value={site}
			options={choices(
				sites.data,
				siteName,
				'Choose a site',
				old && { id: old.site_id, name: old.site.name }
			)}
			error={wrong.of('site_id')}
			help={old
				? 'Another site is for new flows only. Older ones keep the site that they have.'
				: ''}
		/>
		{#if places.length > 1}<Field
				label="Location in the site"
				bind:value={() => place, (v) => (location = v)}
				options={places}
				error={wrong.of('location_id')}
			/>{/if}
		<Field
			label="Position"
			bind:value={position}
			options={POSITIONS}
			error={wrong.of('position')}
			help="It helps to suggest the roles of its interfaces."
		/>
		<Field
			label="Names of its interfaces from"
			bind:value={from}
			options={NAMERS}
			error={wrong.of('interfaces_from')}
		/>
		{#if from === 'snmp'}
			<Field
				label="Credential"
				bind:value={credential}
				options={choices(credentials.data, (c) => c.name, 'The default one', {
					id: old?.snmp_credential_id
				})}
				error={wrong.of('snmp_credential_id')}
				help={credentials.data?.items.length === 0
					? 'There is none yet, so flo asks nothing. Add one under SNMP credentials.'
					: ''}
			/>
			<Field
				label="Address to ask"
				maxlength={45}
				bind:value={ask}
				error={wrong.of('snmp_address')}
				help="Without it flo asks the sending address."
			/>
		{/if}
		<Field label="Note" rows={2} maxlength={2000} bind:value={note} error={wrong.of('note')} />
		{#if old}<Check
				label="In use"
				bind:checked={enabled}
				help="A disabled router keeps its past flows. New ones are dropped."
			/>{/if}
	{/snippet}
</Editor>
