<script lang="ts">
	/** Takes a file and lets the API check it. Nothing changes before a person has seen the plan. */
	import { goto } from '$app/navigation';
	import type { Schema } from '../api/client.ts';
	import { saveCsv } from '../api/file.ts';
	import Buttons from '../forms/Buttons.svelte';
	import Check from '../forms/Check.svelte';
	import Field from '../forms/Field.svelte';
	import { Wrong } from '../forms/wrong.svelte.ts';
	import { count } from '../format.ts';
	import { focus } from '../state/focus.svelte.ts';
	import { send } from '../define/import.ts';
	import { rooted } from '../root.ts';
	import { KINDS } from './imports.ts';
	import { size } from './words.ts';

	const wrong = new Wrong();
	const asked = focus.option('kind');
	let kind = $state<string>(KINDS.find((k) => k.value === asked)?.value ?? 'ranges');
	let file = $state.raw<File | null>(null);
	let bad = $state('');
	let replace = $state(false);
	let over = $state(false);
	const about = $derived(KINDS.find((k) => k.value === kind));
	const id = $props.id();

	function take(files: FileList | null | undefined): void {
		file = files?.[0] ?? null;
		bad = '';
	}
	async function check(e: SubmitEvent): Promise<void> {
		e.preventDefault();
		if (!file) return void (bad = 'Choose a file first.');
		const chosen = file;
		let made: Schema['Import'] | undefined;
		const done = await wrong.during(async () => {
			made = await send(kind as Schema['ImportInput']['kind'], chosen, replace && !!about?.columns);
		});
		if (done && made) await goto(rooted(`/admin/imports/${made.id}`));
	}
</script>

<form onsubmit={check}>
	<Field label="What is in the file" bind:value={kind} options={KINDS} error={wrong.of('kind')} />
	{#if about?.columns}<p class="columns">
			Columns: <code>{about.columns}</code>
			<button type="button" class="quiet" onclick={() => saveCsv(kind)}>
				Save what flo has now
			</button>
		</p>{/if}
	<div>
		<label
			class={['drop', { over }]}
			for={id}
			ondragover={(e) => (e.preventDefault(), (over = true))}
			ondragleave={() => (over = false)}
			ondrop={(e) => (e.preventDefault(), (over = false), take(e.dataTransfer?.files))}
		>
			{#if file}<b>{file.name}</b> {size(file.size)}{:else}Drop a file here, or <b>
					choose one
				</b>{/if}
		</label>
		<input
			class="sr-only"
			{id}
			type="file"
			accept=".csv,.txt,.json,.xml"
			aria-describedby={bad ? `${id}-bad` : undefined}
			onchange={(e) => take(e.currentTarget.files)}
		/>
		{#if bad || wrong.of('content')}<p id="{id}-bad" class="bad" role="alert">
				▲ {bad || wrong.of('content')}
			</p>{/if}
	</div>
	{#if about?.columns}<Check
			label="Remove what is not in the file"
			bind:checked={replace}
			help="Without it a file only adds and changes."
		/>{/if}
	<Buttons main="Check the file" working="Checking" {wrong} />
	<p>
		{count(200_000)} rows and 32 MB at most; quotes and line ends count twice. Nothing changes until you
		say so.
	</p>
</form>

<style>
	form {
		display: grid;
		gap: 14px;
	}
	form > :global(*) {
		max-width: 620px;
	}
	form > .columns {
		max-width: none;
	}
	p {
		margin: 0;
		color: var(--ink-secondary);
		font-size: 13px;
	}
	.drop {
		display: block;
		padding: 26px 16px;
		border: 1.5px dashed var(--edge-control);
		border-radius: var(--corner);
		text-align: center;
		cursor: pointer;
	}
	.drop:hover,
	.over {
		background: var(--tint);
	}
	div:has(input:focus-visible) .drop {
		outline: 2px solid var(--focus-ring);
		outline-offset: 2px;
	}
	.bad {
		margin-top: 5px;
		color: var(--ink-error);
	}
</style>
