<script lang="ts">
	/**
	 * Adds or changes what flo itself says about one range. Each field has three answers: a value, nothing, and "none", which
	 * clears what another source says.
	 */
	import { untrack } from 'svelte';
	import { api, type Schema } from '../api/client.ts';
	import { useGet } from '../ask/ask.ts';
	import Field from '../forms/Field.svelte';
	import Editor from './Editor.svelte';
	import { useSites } from './lists.ts';
	import { lines, pairs, type Choice } from './words.ts';

	interface Props {
		entry?: Schema['RangeEntry'] | undefined;
		/** For a new one. */
		prefix?: string;
		onclose: () => void;
	}
	let { entry, prefix: first = '', onclose }: Props = $props();
	const old = untrack(() => entry);
	const sites = useSites();
	const organizations = useGet(
		() => ['organizations', 'choices'],
		(signal) => api.GET('/organizations', { params: { query: { limit: 1000 } }, signal })
	);
	let prefix = $state(untrack(() => old?.prefix ?? first));
	let site = $state(old?.site ?? '');
	let scope = $state(old?.scope ?? '');
	let kind = $state(old?.class ?? '');
	let organization = $state(old?.organization ?? '');
	let use = $state(old?.function ?? '');
	let tags = $state(lines(old?.tags));
	let overrule = $state<string>(old?.overrule || 'no');
	let expires = $state(old?.expires ?? '');
	let reason = $state(old?.reason ?? '');

	const open: Choice[] = [
		{ value: '', name: 'Not said: another source or the range around it says' },
		{ value: 'none', name: 'None, on purpose' }
	];
	/** What is stored stays a choice, also when it is disabled or the list is not here yet. */
	const withNow = (all: Choice[], now: string): Choice[] => [
		...open,
		...(now === '' || now === 'none' || all.some((c) => c.value === now)
			? []
			: [{ value: now, name: now }]),
		...all
	];
	const siteChoices = $derived(
		withNow(
			(sites.data?.items ?? []).map((s) => ({ value: s.code, name: `${s.code} ${s.name}` })),
			site
		)
	);
	const organizationChoices = $derived(
		withNow(
			(organizations.data?.items ?? []).map((o) => ({
				value: o.code,
				name: `${o.name} (${o.code})`
			})),
			organization
		)
	);
	const SCOPES: Choice[] = [
		{ value: 'private', name: 'Private' },
		{ value: 'registered-internal', name: 'Registered, used inside' },
		{ value: 'registered-no-nat', name: 'Registered, passes without NAT' },
		{ value: 'firewall-nat', name: 'NAT addresses of the firewall' },
		{ value: 'internet', name: 'Outside the firewall, whatever it looks like' }
	];
	const parsed = $derived(pairs(tags));
</script>

<Editor
	title={old ? `Change ${old.prefix}` : 'Add a range'}
	said="{prefix} is saved."
	{onclose}
	stop={parsed.bad !== null}
	send={(dry_run) => {
		const body: Schema['RangeEntryInput'] = {
			prefix: prefix.trim(),
			site,
			scope,
			class: kind,
			organization,
			function: use.trim(),
			tags: parsed.map,
			overrule: overrule as NonNullable<Schema['RangeEntryInput']['overrule']>,
			...(expires ? { expires } : {}),
			...(reason.trim() ? { reason: reason.trim() } : {})
		};
		return old
			? api.PUT('/range-entries/{id}', {
					params: { path: { id: old.id }, query: { revision: old.revision, dry_run } },
					body
				})
			: api.POST('/range-entries', { params: { query: { dry_run } }, body });
	}}
>
	{#snippet children(wrong)}
		<Field
			label="Range"
			required
			maxlength={100}
			bind:value={prefix}
			error={wrong.of('prefix')}
			help="A prefix such as 192.0.2.0/24, or a first and a last address with a dash."
		/>
		<Field label="Site" bind:value={site} options={siteChoices} error={wrong.of('site')} />
		<Field
			label="Organization"
			bind:value={organization}
			options={organizationChoices}
			error={wrong.of('organization')}
		/>
		<Field
			label="Scope"
			bind:value={scope}
			options={withNow(SCOPES, scope)}
			error={wrong.of('scope')}
			help="How the range reaches the Internet."
		/>
		<Field
			label="Class"
			bind:value={kind}
			options={withNow(
				[
					{ value: 'internal', name: 'Enterprise' },
					{ value: 'extranet', name: 'Partner (extranet)' }
				],
				kind
			)}
			error={wrong.of('class')}
			help="Watched and threat ranges have their own list, under Insight, Security."
		/>
		<Field
			label="Use"
			maxlength={64}
			bind:value={use}
			error={wrong.of('function')}
			help="Such as voice or dns."
		/>
		<Field
			label="Tags"
			rows={2}
			bind:value={tags}
			error={parsed.bad === null ? wrong.of('tags') : `Line ${parsed.bad} is not name=value.`}
			help="One name=value on each line."
		/>
		<Field
			label="Over smaller ranges of other sources"
			bind:value={overrule}
			options={[
				{ value: 'no', name: 'The smaller range wins' },
				{ value: 'fields', name: 'This one wins for each field that it fills in' },
				{ value: 'all', name: 'This one hides all that they say' }
			]}
			error={wrong.of('overrule')}
		/>
		<Field
			label="Ends on"
			type="date"
			bind:value={expires}
			error={wrong.of('expires')}
			help="Then other sources say what the range is."
		/>
		<Field label="Reason" maxlength={500} bind:value={reason} error={wrong.of('reason')} />
	{/snippet}
</Editor>
