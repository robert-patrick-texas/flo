<script lang="ts">
	/** Adds or changes a published server: which inside address answers for a public one. */
	import { untrack } from 'svelte';
	import { api, type Schema } from '../api/client.ts';
	import Field from '../forms/Field.svelte';
	import { toInput } from '../time.ts';
	import Editor from './Editor.svelte';
	import { choices, idOf, siteName, useSites } from './lists.ts';
	import { hasPorts, moment, PROTOCOL } from './words.ts';

	let { server, onclose }: { server?: Schema['PublishedServer'] | undefined; onclose: () => void } =
		$props();
	const old = untrack(() => server);
	const sites = useSites();
	const time = (t: string | undefined): string => (t ? toInput(Date.parse(t)) : '');
	/** The field has no seconds, and one hour of the year comes twice. So a time that nobody changed goes back as it came. */
	const kept = (text: string, stored: string | undefined): string | undefined =>
		stored && text === time(stored) ? stored : moment(text);
	const PROTOCOLS = Object.entries(PROTOCOL).map(([value, name]) => ({ value, name }));
	let name = $state(old?.name ?? '');
	let protocol = $state(String(old?.protocol ?? 6));
	let publicAddress = $state(old?.public_address ?? '');
	let publicPort = $state(String(old?.public_port ?? 443));
	let serverAddress = $state(old?.server_address ?? '');
	let serverPort = $state(String(old?.server_port ?? 443));
	let site = $state(old?.site_id == null ? '' : String(old.site_id));
	let from = $state(time(old?.from));
	let to = $state(time(old?.to));
	const ports = $derived(hasPorts(Number(protocol)));
	const protocols = $derived(
		PROTOCOLS.some((p) => p.value === protocol)
			? PROTOCOLS
			: [...PROTOCOLS, { value: protocol, name: `Protocol ${protocol}` }]
	);
</script>

<Editor
	title={old ? `Change ${old.name}` : 'Add a published server'}
	said="{name} is saved."
	{onclose}
	send={(dry_run) => {
		const [a, b] = [kept(from, old?.from), kept(to, old?.to)];
		const body = {
			name: name.trim(),
			protocol: Number(protocol),
			public_address: publicAddress.trim(),
			public_port: ports ? Number(publicPort) : 0,
			server_address: serverAddress.trim(),
			server_port: ports ? Number(serverPort) : 0,
			site_id: idOf(site),
			...(a ? { from: a } : {}),
			...(b ? { to: b } : {})
		};
		return old
			? api.PUT('/published-servers/{id}', {
					params: { path: { id: old.id }, query: { revision: old.revision, dry_run } },
					body
				})
			: api.POST('/published-servers', { params: { query: { dry_run } }, body });
	}}
>
	{#snippet children(wrong)}
		<Field
			label="Application"
			required
			maxlength={120}
			bind:value={name}
			error={wrong.of('name')}
		/>
		<Field
			label="Protocol"
			bind:value={protocol}
			options={protocols}
			error={wrong.of('protocol')}
		/>
		<Field
			label="Public address"
			required
			maxlength={45}
			bind:value={publicAddress}
			error={wrong.of('public_address')}
		/>
		{#if ports}<Field
				label="Public port"
				required
				type="number"
				min={0}
				max={65535}
				bind:value={() => publicPort, (v) => (publicPort = String(v ?? ''))}
				error={wrong.of('public_port')}
				help="0 means all of them."
			/>{/if}
		<Field
			label="Server address, inside"
			required
			maxlength={45}
			bind:value={serverAddress}
			error={wrong.of('server_address')}
		/>
		{#if ports}<Field
				label="Server port"
				required
				type="number"
				min={0}
				max={65535}
				bind:value={() => serverPort, (v) => (serverPort = String(v ?? ''))}
				error={wrong.of('server_port')}
			/>{/if}
		<Field
			label="Site"
			bind:value={site}
			options={choices(sites.data, siteName, 'Not said', {
				id: old?.site_id,
				name: old?.site?.name
			})}
			error={wrong.of('site_id')}
		/>
		<Field
			label="Since"
			type="datetime-local"
			bind:value={from}
			error={wrong.of('from')}
			help="Older flows keep the server that they had then."
		/>
		<Field label="Until" type="datetime-local" bind:value={to} error={wrong.of('to')} />
	{/snippet}
</Editor>
