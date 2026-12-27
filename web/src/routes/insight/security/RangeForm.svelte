<script lang="ts">
	/** Adds or changes a watched or threat range. Its owner and its reason are asked for each time: an old entry must say why it is here. */
	import { untrack } from 'svelte';
	import Editor from '#lib/admin/Editor.svelte';
	import { api, type Schema } from '#lib/api/client.ts';
	import Check from '#lib/forms/Check.svelte';
	import Field from '#lib/forms/Field.svelte';
	import { session } from '#lib/state/session.svelte.ts';

	let { range, onclose }: { range?: Schema['WatchRange'] | undefined; onclose: () => void } =
		$props();
	const old = untrack(() => range);
	let prefix = $state(old?.prefix ?? '');
	let kind = $state<string>(old?.class ?? 'threat');
	let owner = $state(old?.owner ?? session.me?.name ?? '');
	let reason = $state(old?.reason ?? '');
	let expires = $state(old?.expires ?? '');
	let enabled = $state(old?.enabled ?? true);
	/** The first answer said that the range is inside the enterprise. The window lets nobody save before they say yes to that. */
	let sure = false;
</script>

<Editor
	title={old ? `Change ${old.prefix}` : 'Watch a range'}
	said={old
		? `${prefix} is saved.`
		: `${prefix} is on the list. flo now searches the stored flows for it.`}
	{onclose}
	send={async (dry_run) => {
		const body: Schema['WatchRangeInput'] = {
			prefix: prefix.trim(),
			class: kind === 'watched' ? 'watched' : 'threat',
			owner: owner.trim(),
			reason: reason.trim(),
			expires: expires || null,
			enabled,
			...(!dry_run && sure ? { confirm: true } : {})
		};
		const sent = await (old
			? api.PUT('/watch-ranges/{id}', {
					params: { path: { id: old.id }, query: { revision: old.revision, dry_run } },
					body
				})
			: api.POST('/watch-ranges', { params: { query: { dry_run } }, body }));
		if (dry_run) sure = !!(sent.data as Schema['Effect'] | undefined)?.needs_approval;
		return sent;
	}}
>
	{#snippet children(wrong)}
		<Field
			label="Range"
			required
			maxlength={50}
			bind:value={prefix}
			error={wrong.of('prefix')}
			help="One address, or a prefix such as 203.0.113.0/28 or 2001:db8:f::/48."
		/>
		<Field
			label="Kind"
			bind:value={kind}
			options={[
				{ value: 'threat', name: 'Threat: the firewall has to block it' },
				{ value: 'watched', name: 'Watched: allowed, and of interest' }
			]}
			error={wrong.of('class')}
		/>
		<Field
			label="Owner"
			required
			maxlength={120}
			bind:value={owner}
			error={wrong.of('owner')}
			help="Who can say whether it still belongs on the list."
		/>
		<Field
			label="Reason"
			required
			maxlength={500}
			bind:value={reason}
			error={wrong.of('reason')}
			help="Such as a ticket number."
		/>
		<Field
			label="Watch until"
			type="date"
			bind:value={expires}
			error={wrong.of('expires')}
			help="Threat addresses pass to innocent users. Without a day, it stays until somebody takes it off."
		/>
		{#if old}<Check label="In use" bind:checked={enabled} />{/if}
	{/snippet}
</Editor>
