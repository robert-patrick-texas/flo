<script lang="ts">
	/** Where the other tools are. Each page of a router or a site then has a link to them. */
	import { useQueryClient } from '@tanstack/svelte-query';
	import { answer, api, type Schema } from '../api/client.ts';
	import { useGet } from '../ask/ask.ts';
	import Buttons from '../forms/Buttons.svelte';
	import Field from '../forms/Field.svelte';
	import { Wrong } from '../forms/wrong.svelte.ts';
	import Panel from '../frame/Panel.svelte';
	import { notices } from '../state/notices.svelte.ts';

	type Key = Exclude<keyof Schema['ToolLinks'], 'revision'>;
	const FIELDS: readonly [Key, string][] = [
		['hirdir_router', 'A router in hirdir'],
		['hirdir_site', 'A site in hirdir'],
		['vakr_router', 'A router in vakr'],
		['vakr_interface', 'An interface in vakr'],
		['sunstone_site', 'A site in sunstone']
	];
	const client = useQueryClient();
	const wrong = new Wrong();
	const links = useGet(
		() => ['tool-links'],
		(signal) => api.GET('/tool-links', { signal })
	);
	/** Only what a person typed. All else shows what is stored. */
	let typed = $state<Partial<Record<Key, string>>>({});
	/** The one that the typing began with. */
	let revision = 0;
	const touched = $derived(Object.keys(typed).length > 0);
	function type(key: Key, text: string): void {
		if (!touched) revision = links.data?.revision ?? 0;
		typed[key] = text;
	}
	const value = (key: Key): string => typed[key] ?? links.data?.[key] ?? '';

	async function save(e: SubmitEvent): Promise<void> {
		e.preventDefault();
		const body: Schema['ToolLinks'] = {};
		for (const [key] of FIELDS) if (value(key).trim()) body[key] = value(key).trim();
		const done = await wrong.during(async () => {
			await answer(api.PUT('/tool-links', { params: { query: { revision } }, body }));
			await client.invalidateQueries({ queryKey: ['tool-links'] });
		});
		if (!done) return;
		typed = {};
		notices.say('The links are saved.');
	}
</script>

<Panel title="Links to the other tools" ask={links}>
	<form onsubmit={save}>
		<p>
			{'{name}'} stands for the name of the router, {'{interface}'} for the name of the interface, and
			{'{code}'} for the code of the site.
		</p>
		{#each FIELDS as [key, name] (key)}
			<Field
				label={name}
				type="url"
				maxlength={500}
				bind:value={() => value(key), (v) => type(key, v)}
				error={wrong.of(key)}
			/>
		{/each}
		<Buttons
			main="Save"
			{wrong}
			disabled={!touched}
			{...touched ? { oncancel: () => (typed = {}) } : {}}
		/>
	</form>
</Panel>

<style>
	form {
		display: grid;
		gap: 14px;
		max-width: 620px;
	}
	p {
		margin: 0;
		color: var(--ink-secondary);
	}
</style>
