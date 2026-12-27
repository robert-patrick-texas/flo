<script lang="ts">
	/** One import: its plan, and the yes or the way back. */
	import { page } from '$app/state';
	import { useQueryClient } from '@tanstack/svelte-query';
	import { answer, api } from '#lib/api/client.ts';
	import { useGet } from '#lib/ask/ask.ts';
	import Badge from '#lib/admin/Badge.svelte';
	import { Change } from '#lib/admin/change.svelte.ts';
	import { kindName, STATE } from '#lib/admin/imports.ts';
	import Plan from '#lib/admin/Plan.svelte';
	import Remove from '#lib/admin/Remove.svelte';
	import Title from '#lib/admin/Title.svelte';
	import { at } from '#lib/admin/words.ts';
	import Check from '#lib/forms/Check.svelte';
	import Said from '#lib/frame/Said.svelte';
	import { troubleOf } from '#lib/frame/states.ts';
	import Waiting from '#lib/frame/Waiting.svelte';
	import { notices } from '#lib/state/notices.svelte.ts';

	const id = $derived(Number(page.params.id));
	const path = $derived({ path: { id } });
	const made = useGet(
		() => ['imports', id],
		(signal) => api.GET('/imports/{id}', { params: path, signal })
	);
	const client = useQueryClient();
	const change = new Change();
	const x = $derived(made.data);
	let edits = $state(false);
	let approved = $state(false);
	let taking = $state(false);
	/** While flo reads the file the page asks again. It stops after a while, and then says so. */
	const EVERY = 1000;
	const MOST = 120;
	let tries = $state(0);
	$effect(() => {
		if (x?.state !== 'checking' || tries >= MOST || made.isFetching) return;
		const timer = setTimeout(() => (tries++, void made.refetch()), EVERY);
		return () => clearTimeout(timer);
	});
	const why = $derived(x?.needs_approval ?? x?.plan?.effect.needs_approval);
	const questions = $derived(x?.plan?.questions.length ?? 0);

	async function apply(): Promise<void> {
		const done = await change.during(async () => {
			await answer(
				api.POST('/imports/{id}/apply', {
					params: path,
					body: edits ? { replace_edits: true } : {}
				})
			);
		});
		if (!done) return;
		await client.invalidateQueries();
		notices.say(`${x?.name ?? 'The import'} is applied.`);
	}
</script>

{#if made.error}<Said
		trouble={troubleOf(made.error)}
		height={320}
		again={() => void made.refetch()}
	/>
{:else if !x}<Waiting height={320} />
{:else}
	<Title title={x.name} lead="{kindName(x.kind)}, by {x.by}, {at(x.at)}">
		<a class="control" href="/admin/imports">All imports</a>
	</Title>
	<p class="state">
		<Badge tone={STATE[x.state].tone} text={STATE[x.state].name} />
		{#if x.applied_at}Applied {at(x.applied_at)}{x.settings_version
				? `, as version ${x.settings_version} of the settings`
				: ''}{/if}
	</p>
	{#if x.state === 'checking'}
		{#if tries < MOST}<Waiting height={200} reading="the file" />
		{:else}<Said
				nothing="flo is still reading the file. A large one takes minutes. Look at Jobs: the worker may not run."
				height={200}
			/>
			<button class="control" onclick={() => (tries = 0)}>Look again</button>{/if}
	{:else}
		{#if x.state === 'planned' && x.plan}
			<div class="yes t-panel">
				{#if why}<Check label="I looked at this. Go on." help={why} bind:checked={approved} />{/if}
				{#if questions > 0}<Check
						label="Replace the edits made in flo too"
						help="Without it, those edits stay and all else is imported."
						bind:checked={edits}
					/>{/if}
				{#if change.rest}<p class="bad" role="alert">▲ {change.rest}</p>{/if}
				<button
					class="t-primary"
					disabled={change.busy || (why !== undefined && !approved)}
					onclick={() => void apply()}
				>
					{change.busy ? 'Applying' : 'Apply this import'}
				</button>
			</div>
		{/if}
		{#if x.plan}<Plan plan={x.plan} />{:else}<Said
				nothing="The plan of this import is not kept."
			/>{/if}
		{#if x.state === 'applied'}<p>
				<button class="control" onclick={() => (taking = true)}>Take it back</button>
			</p>{/if}
	{/if}
	{#if taking}<Remove
			name={x.name}
			main="Take back"
			said="{x.name} is taken back."
			onclose={() => (taking = false)}
			send={() => api.POST('/imports/{id}/rollback', { params: path })}
		>
			<p>
				What it added goes, and what it changed gets its old values. Flows that arrived in the
				meantime keep what they got.
			</p>
		</Remove>{/if}
{/if}

<style>
	.state {
		margin: 0 0 14px;
	}
	.yes {
		display: grid;
		gap: 12px;
		justify-items: start;
		margin-bottom: 16px;
		padding: 14px 16px;
		border-radius: min(var(--radius-small), 8px);
	}
	.t-primary {
		height: max(36px, var(--touch));
		padding: 0 16px;
		border: 0;
		border-radius: var(--corner);
		font-weight: 600;
	}
	.bad {
		margin: 0;
		color: var(--ink-error);
	}
</style>
