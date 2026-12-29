<script lang="ts">
	/** Adds or changes a site. */
	import { untrack } from 'svelte';
	import { api, type Schema } from '../api/client.ts';
	import { useGet } from '../ask/ask.ts';
	import Check from '../forms/Check.svelte';
	import Field from '../forms/Field.svelte';
	import { Again } from './again.svelte.ts';
	import CountAgain from './CountAgain.svelte';
	import Editor from './Editor.svelte';
	import { choices, idOf, siteName, useSites } from './lists.ts';
	import Supplied from './Supplied.svelte';
	import { SITE_KINDS } from './words.ts';

	let { site, onclose }: { site?: Schema['Site'] | undefined; onclose: () => void } = $props();
	const old = untrack(() => site);
	const regions = useGet(
		() => ['regions', 'choices'],
		(signal) => api.GET('/regions', { params: { query: { limit: 1000 } }, signal })
	);
	let code = $state(old?.code ?? '');
	let name = $state(old?.name ?? '');
	let kind = $state<string>(old?.kind ?? 'field');
	let region = $state(old?.region_id == null ? '' : String(old.region_id));
	const sites = useSites();
	const lies = old?.behind_id == null ? '' : String(old.behind_id);
	let behind = $state(lies);
	const again = new Again();
	/** Its addresses can come after its gateway, so the past can be counted again later too. */
	const walled = $derived(old !== undefined && (behind !== '' || lies !== ''));
	/** A site that lies behind another one, or behind itself, is no choice. */
	const gateways = $derived({
		items: sites.data?.items.filter((s) => s.id !== old?.id && s.behind_id == null) ?? []
	});
	let latitude = $state(old?.latitude == null ? '' : String(old.latitude));
	let longitude = $state(old?.longitude == null ? '' : String(old.longitude));
	let enabled = $state(old?.enabled ?? true);

	/** Degrees, or why not. */
	const degrees = (text: string, most: number): string | undefined =>
		text.trim() === '' || Math.abs(Number(text)) <= most
			? undefined
			: `Give a number from -${most} to ${most}.`;
	const half = $derived((latitude.trim() === '') !== (longitude.trim() === ''));
	const wrongs = $derived({
		latitude: degrees(latitude, 90) ?? (half ? 'Give both, or none.' : undefined),
		longitude: degrees(longitude, 180)
	});
	const number = (text: string): number | null => (text.trim() === '' ? null : Number(text));
</script>

<Editor
	title={old ? `Change ${old.code}` : 'Add a site'}
	said="{code} is saved."
	{onclose}
	stop={wrongs.latitude !== undefined ||
		wrongs.longitude !== undefined ||
		(walled && again.wrong !== undefined)}
	send={(dry_run) => {
		const body = {
			code: code.trim(),
			name: name.trim(),
			kind: kind as Schema['SiteInput']['kind'],
			region_id: idOf(region),
			behind_id: idOf(behind),
			latitude: number(latitude),
			longitude: number(longitude),
			enabled
		};
		const since = !walled || again.since === undefined ? {} : { rebuild_from: again.since };
		return old
			? api.PUT('/sites/{id}', {
					params: {
						path: { id: old.id },
						query: { revision: old.revision, dry_run, ...since }
					},
					body
				})
			: api.POST('/sites', { params: { query: { dry_run } }, body });
	}}
>
	{#snippet children(wrong)}
		<Supplied source={old?.source} />
		<Field
			label="Code"
			required
			maxlength={32}
			bind:value={code}
			error={wrong.of('code')}
			help="What people type, and what a CSV file names."
		/>
		<Field label="Name" required maxlength={120} bind:value={name} error={wrong.of('name')} />
		<Field label="Kind" bind:value={kind} options={SITE_KINDS} error={wrong.of('kind')} />
		<Field
			label="Region"
			bind:value={region}
			options={choices(
				regions.data,
				(r) => r.name,
				'None',
				old?.region && { id: Number(old.region.id), name: old.region.name }
			)}
			error={wrong.of('region_id')}
			help={old ? 'The past traffic of the site moves with it.' : ''}
		/>
		<Field
			label="DMZ or VPN at the firewall of"
			bind:value={behind}
			options={choices(
				gateways,
				siteName,
				'None: an ordinary site',
				old?.behind && { id: Number(old.behind.id), name: old.behind.name }
			)}
			error={wrong.of('behind_id')}
			help="Only for a DMZ, or for people on a VPN, on the far side of a firewall. What they send then counts only as it arrives from there. It does not say how a site reaches the Internet."
		/>
		{#if walled}<CountAgain {again} error={wrong.of('rebuild_from')} />{/if}
		<Field
			label="Latitude"
			inputmode="decimal"
			bind:value={latitude}
			error={wrongs.latitude ?? wrong.of('latitude')}
			help="For the map. North is above 0."
		/>
		<Field
			label="Longitude"
			inputmode="decimal"
			bind:value={longitude}
			error={wrongs.longitude ?? wrong.of('longitude')}
			help="East is above 0."
		/>
		{#if old}<Check label="In use" bind:checked={enabled} />{/if}
	{/snippet}
</Editor>
