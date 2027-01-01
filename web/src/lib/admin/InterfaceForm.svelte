<script lang="ts">
	/** Changes one interface: its role, where it is measured, whose traffic enters there, its own addresses, and the class of what arrives. */
	import { untrack } from 'svelte';
	import { api, type Schema } from '../api/client.ts';
	import Field from '../forms/Field.svelte';
	import { day } from '../time.ts';
	import Editor from './Editor.svelte';
	import { MEASURED, measuredHelp } from './measured.ts';
	import SitesPick from './SitesPick.svelte';
	import { listOf, roleChoices } from './words.ts';

	let { interface: old, onclose }: { interface: Schema['Interface']; onclose: () => void } =
		$props();
	const first = untrack(() => old);
	let role = $state<string>(first.role);
	let measured = $state<string>(first.measured);
	let description = $state(first.description);
	let extranet = $state(first.class === '' ? 'none' : first.class);
	let addresses = $state((first.addresses ?? []).join('\n'));
	const before = first.only_sites ?? [];
	let only = $state.raw<number[]>(before);
	/** With another role any source enters. */
	const facing = $derived(role === 'hosts' || role === 'cloud');
	const chosen = $derived(facing ? only : []);
	/** The API takes an empty description for one that nobody gave, so it cannot be cleared. */
	const cleared = $derived(first.description !== '' && description.trim() === '');
	/** Only what differs is sent. An empty field changes nothing (contract/openapi/routers.yaml). */
	const body = $derived<Schema['InterfaceInput']>({
		...(role === first.role ? {} : { role: role as Schema['InterfaceRole'] }),
		...(measured === first.measured ? {} : { measured: measured as Schema['Measured'] }),
		...(description === first.description ? {} : { description: description.trim() }),
		...(extranet === (first.class || 'none') ? {} : { class: extranet }),
		...(chosen.toSorted().join() === before.toSorted().join() ? {} : { only_sites: chosen }),
		...(addresses === (first.addresses ?? []).join('\n') ? {} : { addresses: listOf(addresses) })
	});
</script>

<Editor
	title="Change {old.router.name} {old.name}"
	said="{old.router.name} {old.name} is saved."
	{onclose}
	stop={cleared || Object.keys(body).length === 0}
	send={(dry_run) =>
		api.PUT('/interfaces/{id}', {
			params: { path: { id: first.id }, query: { revision: first.revision, dry_run } },
			body
		})}
>
	{#snippet children(wrong)}
		<Field
			label="On the far side is"
			bind:value={role}
			options={roleChoices}
			error={wrong.of('role')}
			help={first.suggested_why}
		/>
		<Field
			label="What arrives here is measured"
			bind:value={measured}
			options={MEASURED}
			error={wrong.of('measured')}
			help={measuredHelp}
		/>
		{#if facing}
			<SitesPick
				label="Traffic enters here from"
				bind:ids={only}
				now={first.only}
				field="only_sites"
				none="Any source"
				error={wrong.of('only_sites')}
				help="Name sites only where traffic crosses that has counted already, such as between data centers. Another source then does not count here: it must count where it entered."
			/>
		{/if}
		{#if first.source === 'csv'}<Field
				label="Description"
				maxlength={500}
				bind:value={description}
				error={cleared ? 'A description can be changed, not cleared.' : wrong.of('description')}
			/>{/if}
		<Field
			label="Its own addresses"
			rows={3}
			bind:value={addresses}
			error={wrong.of('addresses')}
			help="One on each line, also link-local and shared ones (HSRP, VRRP). A site with two routers needs them, or traffic between the two counts twice."
		/>
		<Field
			label="What arrives belongs to"
			bind:value={extranet}
			options={[
				{ value: 'none', name: 'No class of its own' },
				{ value: 'extranet', name: 'A partner (extranet)' }
			]}
			error={wrong.of('class')}
		/>
		{#if first.indexes.length > 1}<p>
				Its index was
				{first.indexes.map((i) => `${i.index} from ${day(Date.parse(i.from))}`).join(', ')}.
			</p>{/if}
	{/snippet}
</Editor>

<style>
	p {
		margin: 0;
		color: var(--ink-secondary);
		font-size: 13px;
	}
</style>
