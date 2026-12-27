<script lang="ts">
	/** Gives address ranges to an organization, or takes them from all. It counts as an entry of the CSV file. */
	import { useQueryClient } from '@tanstack/svelte-query';
	import { answer, api, type Schema } from '../api/client.ts';
	import Field from '../forms/Field.svelte';
	import { plural } from '../format.ts';
	import { notices } from '../state/notices.svelte.ts';
	import Checked from './Checked.svelte';
	import Kept from './Kept.svelte';
	import Listed from './Listed.svelte';
	import { readRanges } from './ranges.ts';

	interface Props {
		organizations: readonly Schema['Organization'][];
		/** The one to begin with. */
		to?: number | undefined;
		onclose: () => void;
	}
	let { organizations, to, onclose }: Props = $props();
	const client = useQueryClient();
	const NONE = 'none';
	// svelte-ignore state_referenced_locally
	let chosen = $state(to === undefined ? '' : String(to));
	let ranges = $state<string[]>([]);
	const typed = $derived(ranges.length > 0);
	const body = $derived({ ranges, organization_id: chosen === NONE ? null : Number(chosen) });
	const send = (dry: { dry_run?: true }) =>
		answer(api.POST('/organizations/assign', { params: { query: dry }, body }));
	async function save(): Promise<void> {
		await send({});
		notices.say(`${plural(ranges.length, 'range is', 'ranges are')} assigned.`);
		void client.invalidateQueries();
		onclose();
	}
</script>

<Kept title="Assign ranges" dirty={typed} {onclose}>
	<Checked
		text={JSON.stringify(body)}
		idle={chosen === '' || !typed}
		check={() => send({ dry_run: true })}
		{save}
		main="Assign"
		oncancel={onclose}
	>
		{#snippet fields(wrong)}
			<Field
				label="Organization"
				bind:value={chosen}
				error={wrong.of('organization_id')}
				options={[
					{ value: '', name: 'Choose one' },
					...organizations
						.filter((o) => o.enabled)
						.map((o) => ({ value: String(o.id), name: `${o.name} (${o.code})` })),
					{ value: NONE, name: 'No organization' }
				]}
			/>
			<Listed
				label="Ranges, one on each line"
				rows={6}
				required
				read={readRanges}
				help="IPv4 and IPv6. The smallest range around an address decides"
				error={wrong.of('ranges')}
				bind:value={ranges}
			/>
		{/snippet}
	</Checked>
</Kept>
