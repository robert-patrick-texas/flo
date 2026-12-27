<script lang="ts">
	/** What a person can do with a dashboard, in the list and on its page. The API decides; a role only hides a row here. */
	import { ApiProblem } from '../api/client.ts';
	import { fileName, save } from '../csv.ts';
	import Icon from '../frame/Icon.svelte';
	import Pop from '../frame/Pop.svelte';
	import { notices } from '../state/notices.svelte.ts';
	import { session } from '../state/session.svelte.ts';
	import { asInput, removeBoard, store, type Dashboard } from './boards.svelte.ts';
	import { toFile, type Input } from './file.ts';
	import { editAddress } from './open.ts';
	import Sure from './Sure.svelte';

	interface Props {
		of: Dashboard;
		/** On the page of the dashboard, "Change" and "Copy" are buttons of their own. */
		onpage?: boolean;
		onversions?: () => void;
		ongone?: () => void;
	}
	let { of, onpage = false, onversions, ongone }: Props = $props();
	/** What the last change gave back. The list still has the revision before it, and a second change would be refused. */
	let newest = $state.raw<Dashboard>();
	const d = $derived(newest && newest.id === of.id && newest.revision > of.revision ? newest : of);
	let sure = $state(false);
	let busy = false;
	const may = $derived(session.may('operator') && !d.builtin);
	const mayHide = $derived(d.mine || session.may('admin'));

	async function change(what: Partial<Input>, said: string): Promise<void> {
		if (busy) return;
		busy = true;
		try {
			newest = await store(d.id, d.revision, asInput(d, what));
			notices.say(said);
		} catch (e) {
			if (!(e instanceof ApiProblem)) throw e;
			notices.say(e.message, { bad: true });
		} finally {
			busy = false;
		}
	}
	const file = (): void =>
		save(
			new Blob([toFile(d.name, d.content)], { type: 'application/json' }),
			`${fileName(d.name)}.json`
		);
</script>

<Pop kind="menu" look="icon-button" label="Menu: {d.name}" caret={false}>
	{#snippet icon()}<Icon name="more" size={16} />{/snippet}
	{#snippet children(close)}
		{#if session.may('operator') && !onpage}
			{#if may}<a class="item" href={editAddress(`/dashboards/${d.id}/edit`, d.content.focus)}>
					Change
				</a>{/if}
			<a
				class="item"
				href={editAddress('/dashboards/new', d.content.focus, { copy: String(d.id) })}
			>
				Make a copy
			</a>
		{/if}
		<button class="item" onclick={() => (close(), file())}>Save as a file</button>
		{#if may}
			{#if onversions}
				<button class="item" onclick={() => (close(), onversions())}>Earlier versions</button>
			{/if}
			<hr />
			{#if !d.shared}
				<button
					class="item"
					onclick={() => (
						close(),
						void change({ shared: true }, `Everyone can open ${d.name} now.`)
					)}
				>
					Share with everyone
				</button>
			{:else if mayHide}
				<button
					class="item"
					onclick={() => (close(), void change({ shared: false }, `${d.name} is personal now.`))}
				>
					Stop sharing
				</button>
			{/if}
			{#if d.enabled}
				<button
					class="item"
					onclick={() => (
						close(),
						void change(
							{ enabled: false },
							`${d.name} is disabled. Read-only accounts do not see it.`
						)
					)}
				>
					Disable
				</button>
			{:else}
				<button
					class="item"
					onclick={() => (close(), void change({ enabled: true }, `${d.name} is enabled again.`))}
				>
					Enable
				</button>
			{/if}
			{#if session.may('admin')}
				<button class="item" onclick={() => (close(), (sure = true))}>Delete</button>
			{/if}
		{/if}
	{/snippet}
</Pop>
{#if sure}
	<Sure
		title="Delete {d.name}?"
		main="Delete"
		danger
		run={async () => {
			await removeBoard(d);
			notices.say(`${d.name} is deleted.`);
			ongone?.();
		}}
		onclose={() => (sure = false)}
	>
		<p>No page of flo brings it back. Disable it instead if someone may still need it.</p>
	</Sure>
{/if}
