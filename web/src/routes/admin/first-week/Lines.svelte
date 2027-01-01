<script lang="ts">
	/** What to type on a router, for two makers: flo does not know which one it is of. */
	import type { Schema } from '#lib/api/client.ts';
	import { copyText } from '#lib/copy.ts';
	import { notices } from '#lib/state/notices.svelte.ts';

	let { lines, about }: { lines: Schema['RouterLines']; about: string } = $props();
	const MAKERS = [
		{ id: 'ios-xe', name: 'Cisco IOS XE' },
		{ id: 'junos', name: 'Junos' }
	] as const;
	let maker = $state<'ios-xe' | 'junos'>('ios-xe');
	let field = $state<HTMLTextAreaElement>();
	async function copy(): Promise<void> {
		const done = await copyText(lines[maker], field);
		notices.say(done ? 'The lines are copied.' : 'The browser did not copy them. Select them.');
	}
</script>

<div class="seg" role="group" aria-label="Maker of the router: {about}">
	{#each MAKERS as m (m.id)}<button
			type="button"
			aria-pressed={maker === m.id}
			onclick={() => (maker = m.id)}
		>
			{m.name}
		</button>{/each}
</div>
<textarea
	readonly
	spellcheck="false"
	aria-label="Lines to type: {about}"
	rows={lines[maker].split('\n').length}
	value={lines[maker]}
	bind:this={field}></textarea>
<button type="button" class="control" onclick={() => void copy()}>
	Copy<span class="sr-only"> the lines: {about}</span>
</button>

<style>
	.seg {
		width: fit-content;
	}
	textarea {
		box-sizing: border-box;
		width: 100%;
		margin: 8px 0;
		padding: 10px 12px;
		overflow-x: auto;
		border: 1px solid var(--border);
		border-radius: var(--corner);
		background: var(--surface-alt);
		color: var(--ink);
		font:
			12.5px/18px ui-monospace,
			monospace;
		white-space: pre;
		resize: vertical;
	}
</style>
