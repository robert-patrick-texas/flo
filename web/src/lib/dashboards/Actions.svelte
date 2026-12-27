<script lang="ts">
	/** What a person can do with a dashboard, in the list and on its page. The API decides; a role only hides a row here. */
	import { fileName, save } from '../csv.ts';
	import Icon from '../frame/Icon.svelte';
	import Pop from '../frame/Pop.svelte';
	import { notices } from '../state/notices.svelte.ts';
	import { session } from '../state/session.svelte.ts';
	import { focus } from '../state/focus.svelte.ts';
	import { Changes, mayHide, removeBoard, type Dashboard } from './boards.svelte.ts';
	import { toFile, type Input } from './file.ts';
	import Sure from './Sure.svelte';

	interface Props {
		of: Dashboard;
		/** On the page of the dashboard, "Change" and "Copy" are buttons of their own. */
		onpage?: boolean;
		/** Those of the page, when it makes changes itself. */
		changes?: Changes;
		/** What the page shows in its place: an earlier version. */
		shown?: Pick<Input, 'name' | 'content'> | undefined;
		onversions?: () => void;
		ongone?: () => void;
	}
	let { of, onpage = false, changes = new Changes(), shown, onversions, ongone }: Props = $props();
	const d = $derived(changes.latest(of));
	let sure = $state(false);
	const may = $derived(session.may('operator') && !d.builtin);

	const change = (what: Partial<Input>, said: string): Promise<boolean> =>
		changes.make(d, what, said);
	function file(): void {
		const { name, content } = shown ?? d;
		const text = new Blob([toFile(name, content)], { type: 'application/json' });
		save(text, `${fileName(name)}.json`);
	}
</script>

<Pop kind="menu" look="icon-button" label="Menu: {d.name}" caret={false}>
	{#snippet icon()}<Icon name="more" size={16} />{/snippet}
	{#snippet children(close)}
		{#if session.may('operator') && !onpage}
			{#if may}<a class="item" href={focus.href(`/dashboards/${d.id}/edit`)}> Change </a>{/if}
			<a class="item" href={focus.href('/dashboards/new', { copy: String(d.id) })}> Make a copy </a>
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
			{:else if mayHide(d)}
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
