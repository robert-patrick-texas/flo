<script lang="ts">
	/** A CSV file, from choosing it to applying it. It shows every change and every mistake with its line first. */
	import Apply from '../admin/Apply.svelte';
	import Plan from '../admin/Plan.svelte';
	import type { Schema } from '../api/client.ts';
	import Buttons from '../forms/Buttons.svelte';
	import Check from '../forms/Check.svelte';
	import Dialog from '../forms/Dialog.svelte';
	import { Wrong } from '../forms/wrong.svelte.ts';
	import Waiting from '../frame/Waiting.svelte';
	import { noPlan, planned, read, send, type Import } from './import.ts';

	interface Props {
		kind: Schema['ImportInput']['kind'];
		title: string;
		/** The columns of its first line. */
		columns: string;
		example: string;
		/** What "replace" takes away, such as "Labels that are not in the file go away." */
		removes: string;
		onclose: () => void;
	}
	let { kind, title, columns, example, removes, onclose }: Props = $props();
	const wrong = new Wrong();
	const gone = new AbortController();
	$effect(() => () => gone.abort());

	let files = $state<FileList>();
	let replace = $state(false);
	let got = $state.raw<Import | null>(null);

	const check = (e: SubmitEvent): void => {
		e.preventDefault();
		const file = files?.[0];
		if (file)
			void wrong.during(async () => {
				const at = await planned(await send(kind, file, replace), (id) => read(id, gone.signal));
				if (!at.plan || !['planned', 'refused'].includes(at.state)) throw noPlan(at);
				got = at;
			});
	};
</script>

<Dialog {title} {onclose}>
	{#if got?.plan}
		{#if got.state === 'refused'}<Plan plan={got.plan} />
		{:else}<Apply made={got} plan={got.plan} onapplied={onclose} />{/if}
		<button class="control again" onclick={() => ((got = null), (files = undefined))}>
			Choose another file
		</button>
	{:else}
		<form class="part" onsubmit={check}>
			<p>The first line names the columns: <code>{columns}</code>. For example:</p>
			<pre>{example}</pre>
			<label>
				<b>CSV file</b>
				<input type="file" accept=".csv,text/csv" required bind:files />
			</label>
			<Check label="Remove what the file does not name" help={removes} bind:checked={replace} />
			{#if wrong.busy}<Waiting rows={2} reading="the file" />{/if}
			<Buttons main="Check the file" working="Checking" {wrong} oncancel={onclose} />
		</form>
	{/if}
</Dialog>

<style>
	.part {
		display: grid;
		gap: 14px;
	}
	.again {
		margin-top: 12px;
	}
	p,
	pre {
		margin: 0;
	}
	pre {
		overflow: auto;
		padding: 10px 12px;
		border-radius: var(--corner);
		background: var(--tint);
		font-size: 12.5px;
	}
	label {
		display: grid;
		gap: 6px;
		font-size: 13px;
	}
	input::file-selector-button {
		height: max(30px, var(--touch));
		margin-right: 10px;
		padding: 0 12px;
		border: 1px solid var(--edge-control);
		border-radius: var(--corner);
		background: var(--surface);
		color: var(--ink);
		font: inherit;
	}
	input {
		width: 100%;
		min-height: max(32px, var(--touch));
		color: var(--ink);
	}
</style>
