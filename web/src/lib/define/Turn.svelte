<script lang="ts" generics="T extends Stored, I extends Input">
	/** Disable, enable or delete one definition. It says what the step does before anybody takes it. */
	import { answer } from '../api/client.ts';
	import { useGet } from '../ask/ask.ts';
	import Buttons from '../forms/Buttons.svelte';
	import Dialog from '../forms/Dialog.svelte';
	import { Wrong } from '../forms/wrong.svelte.ts';
	import Said from '../frame/Said.svelte';
	import { troubleOf } from '../frame/states.ts';
	import Waiting from '../frame/Waiting.svelte';
	import { notices } from '../state/notices.svelte.ts';
	import Effect from './Effect.svelte';
	import type { Input, Kind, Stored } from './kinds.ts';
	import Refs from './Refs.svelte';

	interface Props {
		kind: Kind<T, I>;
		thing: T;
		step: 'disable' | 'enable' | 'delete';
		onclose: () => void;
		ondone: () => void;
	}
	let { kind, thing, step, onclose, ondone }: Props = $props();
	const WORDS = {
		disable: ['Disable', 'Disabling', 'disabled'],
		enable: ['Enable', 'Enabling', 'enabled'],
		delete: ['Delete', 'Deleting', 'deleted']
	} as const;
	const [verb, working, done] = $derived(WORDS[step]);
	const wrong = new Wrong();
	let approved = $state(false);
	const input = $derived({ ...kind.input(thing as unknown as I), enabled: step === 'enable' });
	const opened = performance.now();
	const effect = useGet(
		() => [kind.path, thing.id, step, opened],
		() => kind.check(input, thing),
		() => step !== 'delete'
	);
	const users = $derived(step === 'delete' ? (thing.used_by ?? []) : []);
	const waits = $derived(
		step !== 'delete' && (!effect.data || (!!effect.data.needs_approval && !approved))
	);

	async function go(e: SubmitEvent): Promise<void> {
		e.preventDefault();
		const ok = await wrong.during(async () => {
			await answer<unknown>(step === 'delete' ? kind.remove(thing) : kind.save(input, thing));
		});
		if (!ok) return;
		notices.say(`${thing.name} is ${done}.`);
		ondone();
	}
</script>

<Dialog title="{verb} {thing.name}?" {onclose}>
	{#if users.length > 0}
		<p>{thing.name} is still used, so it cannot be deleted. Take it out of these first:</p>
		<p><Refs refs={users} most={20} /></p>
	{:else}
		<form onsubmit={go}>
			{#if step === 'delete'}
				<p><b>Nobody can take this back.</b> {kind.deleted}</p>
				{#if thing.enabled}<p>To try it first, disable it for a day or more.</p>{/if}
			{:else}
				{#if step === 'disable'}<p>{kind.disabled}</p>{/if}
				{#if effect.error}<Said
						trouble={troubleOf(effect.error)}
						again={() => void effect.refetch()}
					/>{:else if effect.data}<Effect effect={effect.data} bind:approved />{:else}<Waiting
						rows={3}
						reading="what it does"
					/>{/if}
			{/if}
			<Buttons
				main={verb}
				{working}
				{wrong}
				danger={step === 'delete'}
				disabled={waits}
				oncancel={onclose}
			/>
		</form>
	{/if}
</Dialog>

<style>
	form {
		display: grid;
		gap: 14px;
	}
	p {
		margin: 0 0 8px;
	}
	form p {
		margin: 0;
	}
</style>
