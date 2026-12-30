<script lang="ts">
	/** One import: its plan, and the yes or the way back. */
	import { page } from '$app/state';
	import { api } from '#lib/api/client.ts';
	import { take } from '#lib/api/file.ts';
	import { useGet } from '#lib/ask/ask.ts';
	import Apply from '#lib/admin/Apply.svelte';
	import Badge from '#lib/admin/Badge.svelte';
	import { kindName, stateOf } from '#lib/admin/imports.ts';
	import Plan from '#lib/admin/Plan.svelte';
	import Remove from '#lib/admin/Remove.svelte';
	import Title from '#lib/admin/Title.svelte';
	import { LONGEST } from '#lib/define/import.ts';
	import Said from '#lib/frame/Said.svelte';
	import { troubleOf } from '#lib/frame/states.ts';
	import Waiting from '#lib/frame/Waiting.svelte';
	import { rooted } from '#lib/root.ts';
	import { at } from '#lib/time.ts';

	const id = $derived(Number(page.params.id));
	const path = $derived({ path: { id } });
	const made = useGet(
		() => ['imports', id],
		(signal) => api.GET('/imports/{id}', { params: path, signal })
	);
	const x = $derived(made.data);
	let taking = $state(false);
	const saveFile = (name: string): Promise<void> =>
		take(api.GET('/imports/{id}/file', { params: path, parseAs: 'blob' }), name);
	/** While flo reads the file the page asks again. It stops after a while, and then says so. */
	const EVERY = 1000;
	let since = $state(performance.now());
	let late = $state(false);
	$effect(() => {
		if (x?.state !== 'checking' || late || made.isFetching) return;
		const timer = setTimeout(() => {
			late = performance.now() - since > LONGEST;
			if (!late) void made.refetch();
		}, EVERY);
		return () => clearTimeout(timer);
	});
</script>

{#if made.error}<Said
		trouble={troubleOf(made.error)}
		height={320}
		again={() => void made.refetch()}
	/>
{:else if !x}<Waiting height={320} />
{:else}
	<Title title={x.name} lead="{kindName(x.kind)}, by {x.by}, {at(x.at)}">
		{#if x.has_file}<button class="control" onclick={() => void saveFile(x.name)}>
				Save the file
			</button>{/if}
		<a class="control" href={rooted('/admin/imports')}>All imports</a>
	</Title>
	<p class="state">
		<Badge tone={stateOf(x).tone} text={stateOf(x).name} />
		{#if x.applied_at}Applied {at(x.applied_at)}{x.settings_version
				? `, as version ${x.settings_version} of the settings`
				: ''}{/if}
	</p>
	{#if x.state === 'checking'}
		{#if !late}<Waiting height={200} reading="the file" />
		{:else}<Said
				nothing="flo is still reading the file. A large one takes minutes. Look at Jobs: the worker may not run."
				height={200}
			/>
			<button class="control" onclick={() => ((since = performance.now()), (late = false))}>
				Look again
			</button>{/if}
	{:else}
		{#if x.plan}{#if x.state === 'planned'}<Apply made={x} plan={x.plan} />{:else}<Plan
					plan={x.plan}
				/>{/if}{:else}<Said
				nothing="{x.kind === 'source'
					? 'The plan of this import is'
					: 'The file and the plan of this import are'} gone: flo keeps those of the newest 20 of each source and kind."
			/>{/if}
		{#if x.state === 'applied' && x.settings_version}<p>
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
</style>
