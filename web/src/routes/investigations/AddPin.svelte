<script lang="ts">
	/** Pins a chart. It stands outside the page that opened it, so it asks the API itself. */
	import { answer, api, type Schema } from '#lib/api/client.ts';
	import Buttons from '#lib/forms/Buttons.svelte';
	import Dialog from '#lib/forms/Dialog.svelte';
	import Field from '#lib/forms/Field.svelte';
	import { Wrong } from '#lib/forms/wrong.svelte.ts';
	import { plural } from '#lib/format.ts';
	import Waiting from '#lib/frame/Waiting.svelte';
	import { rooted } from '#lib/root.ts';
	import { notices } from '#lib/state/notices.svelte.ts';
	import { period } from '#lib/time.ts';
	import { MOST_PIN_NOTE, MOST_PINS, MOST_TICKET, MOST_TITLE, type Investigation } from './pins.ts';
	import { create, pin } from './store.svelte.ts';

	interface Props {
		draft: Omit<Schema['PinInput'], 'note'>;
		looks: readonly { id: string; name: string }[];
		onclose: () => void;
	}
	let { draft, looks, onclose }: Props = $props();
	const MOST = 100;
	const NEW = 'new';
	const wrong = new Wrong();
	// The window is about one chart, which stays the same.
	// svelte-ignore state_referenced_locally
	let title = $state(draft.title.slice(0, MOST_TITLE));
	// svelte-ignore state_referenced_locally
	let visual = $state(draft.visual);
	let note = $state('');
	let to = $state(NEW);
	let name = $state('');
	let ticket = $state('');
	/** One that this window made. When the pin itself fails, a second try does not make another one. */
	let made = $state.raw<Investigation>();
	let cut = $state(0);
	const open = answer(
		api.GET('/investigations', { params: { query: { open: true, limit: MOST } } })
	).then((p) => {
		if (p.next) cut = p.total - p.items.length;
		return p.items.filter((x) => x.pins.length < MOST_PINS);
	});
	// The list begins with the one that changed last: people pin several charts to it, one after the other.
	open.then(
		(all) => (to = String(all[0]?.id ?? NEW)),
		() => undefined
	);
	const time = $derived.by(() => {
		const { from, to: end } = (draft.ask as Partial<Schema['Focus']>).time ?? {};
		return from && end ? period(Date.parse(from), Date.parse(end)) : '';
	});

	async function add(all: readonly Investigation[]): Promise<void> {
		let x = [...all, ...(made ? [made] : [])].find((i) => String(i.id) === to);
		if (!x) {
			x = made = await create({
				title: name.trim(),
				open: true,
				...(ticket.trim() ? { ticket: ticket.trim() } : {})
			});
			to = String(x.id);
		}
		await pin(x, {
			...draft,
			title: title.trim(),
			visual,
			...(note.trim() ? { note: note.trim() } : {})
		});
		notices.say(`${title.trim()} is pinned to ${x.title}.`, {
			link: { href: rooted(`/investigations/${x.id}`), text: 'Open it' }
		});
	}
	const submit = async (e: SubmitEvent, all: readonly Investigation[]): Promise<void> => {
		e.preventDefault();
		if (await wrong.during(() => add(all))) onclose();
	};
	const label = (x: Investigation): string => (x.ticket ? `${x.title} (${x.ticket})` : x.title);
</script>

<Dialog title="Pin to an investigation" {onclose}>
	{#await open}<Waiting rows={4} />
	{:then all}
		<form onsubmit={(e) => submit(e, all)}>
			<Field
				label="Investigation"
				options={[
					...(made ? [{ value: String(made.id), name: label(made) }] : []),
					...all.map((x) => ({ value: String(x.id), name: label(x) })),
					{ value: NEW, name: 'A new one' }
				]}
				{...cut > 0 ? { help: `${plural(cut, 'older one')} have no room in this list.` } : {}}
				bind:value={to}
			/>
			{#if to === NEW}
				<div class="two">
					<Field
						label="What is it about?"
						required
						maxlength={MOST_TITLE}
						placeholder="S14 slow on Friday"
						bind:value={name}
					/>
					<Field
						label="Ticket"
						maxlength={MOST_TICKET}
						placeholder="INC-1234"
						bind:value={ticket}
						error={wrong.of('ticket')}
					/>
				</div>
			{/if}
			<Field
				label="Title of the chart"
				required
				maxlength={MOST_TITLE}
				bind:value={title}
				error={wrong.of('title')}
			/>
			{#if looks.length > 1}
				<Field
					label="Look"
					options={looks.map((l) => ({ value: l.id, name: l.name }))}
					bind:value={visual}
				/>
			{/if}
			<Field
				label="Note"
				rows={3}
				maxlength={MOST_PIN_NOTE}
				help="What does it show? Everyone who signs in can read these words. Name no watched or threat range in them."
				bind:value={note}
				error={wrong.of('note')}
			/>
			<p>
				flo keeps the numbers{#if time}&nbsp;of {time}{/if}. They stay when the flows behind them
				have expired.
			</p>
			<Buttons main="Pin it" working="Asking and keeping" {wrong} oncancel={onclose} />
		</form>
	{:catch e}
		<p role="alert">
			{e instanceof Error ? e.message : 'The list of investigations did not load. Try again.'}
		</p>
	{/await}
</Dialog>

<style>
	form {
		display: grid;
		gap: 16px;
	}
	.two {
		display: grid;
		grid-template-columns: minmax(0, 2fr) minmax(0, 1fr);
		gap: 12px;
	}
	p {
		margin: 0;
		color: var(--ink-secondary);
		font-size: 13px;
	}
	@media (max-width: 480px) {
		.two {
			grid-template-columns: minmax(0, 1fr);
		}
	}
</style>
