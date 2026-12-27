<script lang="ts" generics="T extends Stored, I extends Input">
	/** The form of one definition, the ways to disable and delete it, and its versions. */
	import { untrack, type Snippet } from 'svelte';
	import { answer } from '../api/client.ts';
	import type { Wrong } from '../forms/wrong.svelte.ts';
	import { learn } from '../state/names.svelte.ts';
	import { notices } from '../state/notices.svelte.ts';
	import { session } from '../state/session.svelte.ts';
	import Checked from './Checked.svelte';
	import { differences, type NameOf } from './facts.ts';
	import History from './History.svelte';
	import type { Input, Kind, Stored } from './kinds.ts';
	import { rebase } from './rebase.ts';
	import Turn from './Turn.svelte';

	interface Props {
		kind: Kind<T, I>;
		/** Without it the form makes a new one. */
		thing?: T | undefined;
		name: NameOf;
		form: Snippet<[draft: I, wrong: Wrong, thing: T | undefined]>;
		dirty: boolean;
		onclose: () => void;
		/** Something was saved. */
		ondone: () => void;
	}
	let { kind, thing, name, form, dirty = $bindable(), onclose, ondone }: Props = $props();

	/** The version that the change began with. */
	let base = $state.raw(untrack(() => thing));
	const began = $derived(kind.input(base ? (base as unknown as I) : kind.blank()));
	let draft: I = $state(untrack(() => structuredClone(began)));
	/** The fields are made again when something else than typing fills them. */
	let filled = $state(0);
	let step = $state<'disable' | 'enable' | 'delete' | null>(null);
	const text = $derived(JSON.stringify(kind.input(draft)));
	const same = $derived(text === JSON.stringify(began));
	const differs = $derived(
		base ? differences(kind.facts(began, name), kind.facts(kind.input(draft), name)) : []
	);
	$effect(() => {
		dirty = !same;
	});
	/** A newer version, such as after "Take the shipped rules", fills a form that nobody has touched. */
	$effect(() => {
		const now = thing;
		if (!now || !untrack(() => same && base && now.revision > base.revision)) return;
		base = now;
		draft = structuredClone(kind.input(now as unknown as I));
		filled++;
	});

	async function save(): Promise<void> {
		const saved = await answer(kind.save(JSON.parse(text) as I, base));
		notices.say(`${saved.name} is saved.`);
		learn(kind.field, String(saved.id), saved.name);
		dirty = false;
		ondone();
	}
	/** What this person changed goes on the version of now. All else is as the other person left it. */
	const newest = $derived.by(() => {
		const id = base?.id;
		if (id === undefined) return undefined;
		return async () => {
			const now = await answer(kind.get(id));
			draft = rebase(began, kind.input(draft), kind.input(now as unknown as I));
			base = now;
			filled++;
		};
	});
	function restore(input: I, revision: number): void {
		draft = structuredClone(input);
		filled++;
		notices.say(`Version ${revision} is in the form. Check it, then save it.`);
	}
</script>

<Checked
	{text}
	{differs}
	idle={same && base !== undefined}
	check={() => answer(kind.check(JSON.parse(text) as I, base))}
	{save}
	onnewest={newest}
	oncancel={onclose}
>
	{#snippet fields(wrong)}
		{#key filled}{@render form(draft, wrong, base)}{/key}
		<p>{kind.reach}</p>
	{/snippet}
</Checked>
{#if base}
	{const stored = $derived(base)}
	<div class="more">
		{#if !same}<p>Save or cancel your change before you disable or delete.</p>
		{:else}
			<button
				type="button"
				class="control"
				onclick={() => (step = stored.enabled ? 'disable' : 'enable')}
			>
				{stored.enabled ? 'Disable' : 'Enable'}
			</button>
			{#if stored.builtin}<p>It comes with flo, so nobody can delete it.</p>
			{:else if session.may('admin')}
				<button type="button" class="control" onclick={() => (step = 'delete')}>Delete</button>
			{/if}
		{/if}
	</div>
	<History {kind} thing={stored} {name} onrestore={restore} />
	{#if step}<Turn {kind} thing={stored} {step} onclose={() => (step = null)} {ondone} />{/if}
{/if}

<style>
	.more {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: 8px;
		padding-top: 14px;
		border-top: 1px solid var(--border);
	}
	p {
		margin: 0;
		color: var(--ink-secondary);
		font-size: 12.5px;
		line-height: 18px;
	}
</style>
