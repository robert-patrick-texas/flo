<script lang="ts" generics="T extends Stored, I extends Input">
	/** The versions of a definition: who changed what, and when. Restoring one fills the form, and is then checked like any change. */
	import { api, type Schema } from '../api/client.ts';
	import { useGet } from '../ask/ask.ts';
	import { count } from '../format.ts';
	import Said from '../frame/Said.svelte';
	import { troubleOf } from '../frame/states.ts';
	import Waiting from '../frame/Waiting.svelte';
	import { full } from '../time.ts';
	import Differences from './Differences.svelte';
	import { differences, type NameOf } from './facts.ts';
	import type { Input, Kind, Stored } from './kinds.ts';

	interface Props {
		kind: Kind<T, I>;
		thing: T;
		name: NameOf;
		/** Without it nobody can restore. */
		onrestore?: ((input: I, revision: number) => void) | undefined;
	}
	let { kind, thing, name, onrestore }: Props = $props();
	let open = $state(false);
	const saved = useGet(
		() => ['history', kind.kind, thing.id, thing.revision],
		(signal) =>
			api.GET('/history/{kind}/{id}', {
				params: { path: { kind: kind.kind, id: thing.id } },
				signal
			}),
		() => open
	);
	/** A version of an older release can lack a field. */
	const inputOf = (v: Schema['Saved']): I =>
		kind.input({ ...kind.blank(), ...v.content } as unknown as I);
	const facts = (v: Schema['Saved']) => kind.facts(inputOf(v), name);
	const versions = $derived(
		(saved.data?.items ?? []).map((v, i, all) => {
			const older = all[i + 1];
			return { v, differs: older ? differences(facts(older), facts(v)) : [], first: !older };
		})
	);
	const missing = $derived((saved.data?.total ?? 0) - versions.length);
</script>

<details bind:open>
	<summary>Versions</summary>
	{#if saved.error}<Said
			trouble={troubleOf(saved.error)}
			again={() => void saved.refetch()}
		/>{:else if !saved.data}<Waiting rows={3} reading="the versions" />{:else}
		<ol>
			{#each versions as { v, differs, first } (v.revision)}
				<li>
					<p>
						<b>Version {v.revision}</b>
						<small>{full(Date.parse(v.at))}, {v.by}</small>
						{#if v.revision === thing.revision}<small class="now">Now</small>
						{:else if onrestore}
							<button type="button" class="quiet" onclick={() => onrestore(inputOf(v), v.revision)}>
								Restore<span class="sr-only">&nbsp;version {v.revision}</span>
							</button>
						{/if}
					</p>
					{#if first && missing <= 0}<small>The first version</small>
					{:else if first}<small>{count(missing)} older versions are not shown</small>
					{:else if differs.length === 0}<small>Nothing that this page shows</small>
					{:else}<Differences {differs} />{/if}
				</li>
			{:else}
				<li>No version was kept.</li>
			{/each}
		</ol>
	{/if}
</details>

<style>
	summary {
		min-height: var(--touch);
		font-size: 13px;
		font-weight: 600;
		cursor: pointer;
	}
	ol {
		display: grid;
		gap: 12px;
		margin: 10px 0 0;
		padding: 0;
		list-style: none;
	}
	li {
		padding-left: 12px;
		border-left: 2px solid var(--border);
	}
	p {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: 0 8px;
		margin: 0 0 4px;
	}
	small {
		color: var(--ink-secondary);
		font-size: 12.5px;
	}
	.now {
		font-weight: 600;
	}
	.quiet {
		margin-left: auto;
	}
</style>
