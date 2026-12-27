<script lang="ts">
	/** Every earlier version of a dashboard. One opens on the page before anything is put back. */
	import Dialog from '../forms/Dialog.svelte';
	import Said from '../frame/Said.svelte';
	import { troubleOf } from '../frame/states.ts';
	import Waiting from '../frame/Waiting.svelte';
	import type { Schema } from '../api/client.ts';
	import { full } from '../time.ts';
	import { plural } from '../format.ts';
	import { useVersions } from './boards.svelte.ts';
	import { inputOf } from './file.ts';

	interface Props {
		id: number;
		/** The one that holds now. */
		revision: number;
		onlook: (revision: number) => void;
		onclose: () => void;
	}
	let { id, revision, onlook, onclose }: Props = $props();
	const all = useVersions(
		() => id,
		() => true
	);
	/** null: a version that this page cannot read. */
	function read(s: Schema['Saved']): string | null {
		try {
			const { name, content } = inputOf(s.content);
			return `${name}, ${plural(content.panels.length, 'panel')}`;
		} catch {
			return null;
		}
	}
</script>

<Dialog title="Versions" {onclose}>
	{#if all.error}<Said trouble={troubleOf(all.error)} again={() => void all.refetch()} />
	{:else if !all.data}<Waiting rows={4} />
	{:else}
		<ol>
			{#each all.data.items.toSorted((a, b) => b.revision - a.revision) as s (s.revision)}
				{const what = $derived(read(s))}
				<li>
					<div>
						<b>Version {s.revision}</b>{s.revision === revision ? ', in use now' : ''}
						<small>{what ?? 'This page cannot read it'}</small>
						<small>{full(Date.parse(s.at))}, {s.by}</small>
					</div>
					{#if what !== null && s.revision !== revision}
						<button class="control" onclick={() => onlook(s.revision)}>
							Look at it<span class="sr-only">: version {s.revision}</span>
						</button>
					{/if}
				</li>
			{:else}<li>Nothing is saved yet.</li>
			{/each}
		</ol>
		{#if all.data.next}<p>Older ones exist too. This list has the newest.</p>{/if}
	{/if}
</Dialog>

<style>
	ol {
		display: grid;
		margin: 0;
		padding: 0;
		list-style: none;
	}
	li {
		display: flex;
		align-items: center;
		justify-content: space-between;
		gap: 12px;
		padding: 10px 0;
		border-top: 1px solid var(--border);
	}
	small {
		display: block;
		color: var(--ink-secondary);
		font-size: 12.5px;
		line-height: 18px;
	}
</style>
