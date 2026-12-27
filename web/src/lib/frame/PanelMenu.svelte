<script lang="ts">
	/** The menu of a panel: its picture, its numbers, its full size, and where the numbers come from. */
	import type { Schema } from '../api/client.ts';
	import { exportAll } from '../ask/exports.ts';
	import { csv, fileName, save } from '../csv.ts';
	import { takePicture } from '../picture.ts';
	import { notices } from '../state/notices.svelte.ts';
	import { session } from '../state/session.svelte.ts';
	import { toCells, type Numbers } from '../table/numbers.ts';
	import { ACTIONS, OTHER, PIN, type PanelPin } from './actions.ts';
	import Explain from './Explain.svelte';
	import Icon from './Icon.svelte';
	import Pop from './Pop.svelte';
	import { captionOf } from './states.ts';

	interface Props {
		title: string;
		question?: Schema['Query'] | undefined;
		/** What the numbers on show are about: the question before, while the next answer is on its way. */
		asked?: Schema['Query'] | undefined;
		pin?: PanelPin | undefined;
		full?: string | undefined;
		node: HTMLElement | undefined;
		info?: Schema['Info'] | undefined;
		numbers?: (() => Numbers | null) | undefined;
	}
	let { title, question, asked, pin, full, node, info, numbers }: Props = $props();
	let explain = $state(false);
	const actions = $derived(ACTIONS.filter((a) => session.may(a.role) && !(pin && a.name === PIN)));

	async function attempt(what: () => Promise<void> | void): Promise<void> {
		try {
			await what();
		} catch (e) {
			notices.say(e instanceof Error ? e.message : 'This did not work. Try again.', { bad: true });
		}
	}
	/** A picture has a line that says so. A file of numbers has only its name for it. */
	const file = $derived(fileName(session.version?.demo ? `demo ${title}` : title));
	const picture = (asFile: boolean): Promise<void> =>
		attempt(async () => {
			if (!node) return;
			const how = await takePicture(node, file, captionOf(asked ?? pin?.ask(), info), asFile);
			notices.say(
				how === 'copied' ? 'The picture is on the clipboard.' : 'The picture is in your downloads.'
			);
		});
	/** The times of the answer on show are pinned, and not "the last hour" of another moment. */
	const keep = ({ source, visual = 'table', ask }: PanelPin): Promise<void> =>
		attempt(() => {
			const time = info && { time: { from: info.from, to: info.to } };
			return OTHER.pin?.({ title, visual, source, ask: { ...ask(), ...time } });
		});
	function table(): void {
		const n = numbers?.();
		if (n) save(new Blob([csv(toCells(n))], { type: 'text/csv;charset=utf-8' }), `${file}.csv`);
	}
</script>

<Pop kind="menu" look="icon-button" label="Menu: {title}" caret={false}>
	{#snippet icon()}<Icon name="more" size={16} />{/snippet}
	{#snippet children(close)}
		<button class="item" onclick={() => (close(), void picture(false))}>Copy as picture</button>
		<button class="item" onclick={() => (close(), void picture(true))}>Save as picture</button>
		{#if numbers}
			<button class="item" onclick={() => (table(), close())}>Save these numbers as CSV</button>
		{/if}
		{#if question}
			<button class="item" onclick={() => (void exportAll({ query: question }), close())}>
				Save all rows as CSV
			</button>
		{/if}
		{#if full}<a class="item" href={full} onclick={close}>Open at full size</a>{/if}
		{#if asked}
			{#each actions as a (a.name)}
				<button
					class="item"
					onclick={() => (
						close(),
						void attempt(() => a.run({ title, question: asked, ...(info ? { info } : {}) }))
					)}
				>
					{a.name}
				</button>
			{/each}
		{/if}
		{#if pin && session.may('operator')}
			<button class="item" onclick={() => (close(), void keep(pin))}>
				{PIN}
			</button>
		{/if}
		{#if asked && info}
			<hr />
			<button class="item" onclick={() => (close(), (explain = true))}>
				Explain these numbers
			</button>
		{/if}
	{/snippet}
</Pop>
{#if explain && asked && info}
	<Explain {title} question={asked} {info} onclose={() => (explain = false)} />
{/if}
