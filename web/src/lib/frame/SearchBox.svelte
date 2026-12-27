<script lang="ts">
	/**
	 * The search box, with the selection as chips inside it. What is typed goes to the API, which knows the names. A word that
	 * it does not know is said, and the text stays: no word is left out in silence.
	 */
	import { createQuery } from '@tanstack/svelte-query';
	import { answer, api, type Schema } from '../api/client.ts';
	import { focus } from '../state/focus.svelte.ts';
	import { chipText, need } from '../state/names.svelte.ts';
	import { plain } from '../state/terms.ts';
	import BackButton from './BackButton.svelte';
	import Icon from './Icon.svelte';

	type Mistake = Schema['SearchMistake'];
	type Suggestion = Schema['Suggestion'];
	const id = $props.id();
	const WAIT = 150;
	const HOSTS = new Set(['host', 'address']);
	let text = $state('');
	/** The text that suggestions are asked for: that of a moment ago. */
	let asked = $state('');
	/** The words of the suggestion that the arrow keys are on. */
	let marked = $state('');
	let open = $state(false);
	/** Each with the word that it is about, unless it says it: the text can have grown since. */
	let mistakes = $state.raw<(Mistake & { word: string })[]>([]);
	let failed = $state('');
	let busy = false;
	/** Enter was pressed again before the answer came. */
	let more = false;
	let input: HTMLInputElement;

	$effect(() => need(focus.terms));
	$effect(() => {
		const now = text.trim();
		const timer = setTimeout(() => (asked = now), WAIT);
		return () => clearTimeout(timer);
	});
	const found = createQuery(() => ({
		queryKey: ['suggest', asked],
		enabled: asked.length > 0,
		gcTime: 0,
		queryFn: ({ signal }: { signal: AbortSignal }) =>
			answer(api.POST('/search/suggest', { body: { text: asked }, signal }))
	}));
	const items = $derived(open && text.trim() !== '' ? (found.data?.items ?? []) : []);
	/** New suggestions can come while one is marked. -1: none is, or it is no longer there. */
	const at = $derived(items.findIndex((s) => s.text === marked));

	/** What is typed while the answer is on its way stays, and Enter then takes it too. */
	async function use(words: string): Promise<void> {
		if (words.trim() === '') return;
		text = words;
		open = false;
		marked = '';
		if (busy) return void (more = true);
		busy = true;
		more = false;
		failed = '';
		try {
			const parsed = await answer(api.POST('/search/parse', { body: { text: words } }));
			// The API counts characters, and an emoji is one.
			const word = (m: Mistake): string => Array.from(words).slice(m.start, m.end).join('');
			const own = (m: Mistake, w = word(m)) => ({ ...m, word: m.message.includes(w) ? '' : w });
			mistakes = parsed.mistakes.map((m) => own(m));
			if (mistakes.length > 0) return;
			const added = focus.add(
				parsed.terms.map((term, i) => ({
					term,
					label: parsed.chips[i]?.label ?? '',
					restricted: parsed.chips[i]?.restricted ?? false
				}))
			);
			if (added && text.startsWith(words)) text = text.slice(words.length).trimStart();
		} catch (e) {
			failed = e instanceof Error ? e.message : 'The search failed.';
		} finally {
			busy = false;
		}
		if (more) await use(text);
	}
	/** A suggestion says from which character on it takes the place of the text. The words before it stay. */
	const taking = (s: Suggestion): string =>
		Array.from(text.trimStart()).slice(0, s.start).join('') + s.text;
	function key(e: KeyboardEvent): void {
		const by = { ArrowDown: 1, ArrowUp: -1 }[e.key];
		if (by !== undefined && items.length > 0) {
			marked = items[Math.min(items.length - 1, at + by)]?.text ?? '';
		} else if (e.key === 'Enter') void use(items[at] ? taking(items[at]) : text);
		else if (e.key === 'Escape' && open) open = false;
		else if (e.key === 'Backspace' && text === '' && !e.repeat && focus.terms.length > 0) {
			const last = focus.terms.at(-1);
			if (last) focus.remove(last);
		} else return;
		e.preventDefault();
	}
	/** The slash goes to the search box from anywhere but a field. */
	function slash(e: KeyboardEvent): void {
		const inField = (e.target as HTMLElement).closest?.(
			'input, textarea, select, [contenteditable]'
		);
		if (e.key !== '/' || e.ctrlKey || e.metaKey || e.altKey || inField) return;
		e.preventDefault();
		input.focus();
	}
	/** After a chip is gone, the focus goes to the box and not to the top of the page. */
	function remove(term: Schema['Term']): void {
		focus.remove(term);
		input.focus();
	}
</script>

<svelte:window onkeydown={slash} />

<div class="box">
	<div class={['search', { bad: mistakes.length > 0 }]} role="search">
		<Icon name="search" size={16} />
		{#each focus.view.choices as c (JSON.stringify(c.term))}
			{const t = $derived(
				// The API has a name for a host. The page alone knows only its address.
				c.label && HOSTS.has(plain(c.term.field)) ? { kind: '', value: c.label } : chipText(c.term)
			)}
			<button class={['chip', { restricted: c.restricted }]} onclick={() => remove(c.term)}>
				<span>{t.kind}</span>
				{t.value}<Icon name="close" size={13} /><span class="sr-only">, remove</span>
			</button>
		{/each}
		<input
			bind:this={input}
			bind:value={text}
			type="text"
			role="combobox"
			aria-label="Search"
			aria-expanded={items.length > 0}
			aria-controls="{id}-list"
			aria-autocomplete="list"
			aria-activedescendant={at >= 0 ? `${id}-${at}` : undefined}
			aria-invalid={mistakes.length > 0}
			aria-describedby={mistakes.length > 0 || failed ? `${id}-say` : undefined}
			placeholder={focus.empty
				? 'Address, range, host, port, site or label'
				: 'Add to the selection'}
			autocomplete="off"
			autocapitalize="off"
			spellcheck="false"
			maxlength="500"
			oninput={() => ((open = true), (marked = ''), (mistakes = []), (failed = ''))}
			onkeydown={key}
			onblur={() => (open = false)}
		/>
		<BackButton onlast={() => input.focus()} />
		{#if !focus.empty || focus.view.part}
			<button class="quiet" onclick={() => (focus.clear(), input.focus())}>Clear all</button>
		{/if}
		<kbd aria-hidden="true">/</kbd>
	</div>
	<ul
		id="{id}-list"
		class="t-popup"
		role="listbox"
		aria-label="Suggestions"
		hidden={items.length === 0}
	>
		{#each items as s, i (i)}
			<!-- The input keeps the focus and takes the keys. -->
			<!-- svelte-ignore a11y_click_events_have_key_events -->
			<li
				id="{id}-{i}"
				role="option"
				aria-selected={i === at}
				onpointerdown={(e) => e.preventDefault()}
				onclick={() => use(taking(s))}
			>
				{s.ref.name}{#if s.ref.detail}<small>{s.ref.detail}</small>{/if}<small class="kind">
					{s.ref.kind.replace('_', ' ')}
				</small>
			</li>
		{/each}
	</ul>
	{#if mistakes.length > 0 || failed}
		<div id="{id}-say" class="say" role="alert">
			{failed}
			{#each mistakes as m (m.start)}<div><b>{m.word}</b> {m.message}</div>{/each}
		</div>
	{/if}
</div>

<style>
	.box {
		position: relative;
		flex: 1 1 320px;
		min-width: 0;
	}
	.search {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: 4px 8px;
		min-height: max(36px, var(--touch));
		padding: 3px 8px 3px 11px;
		border: 1px solid var(--edge-control);
		border-radius: min(var(--radius-small), 8px);
		background: var(--surface);
		color: var(--ink-muted);
	}
	.search:focus-within {
		outline: 2px solid var(--focus-ring);
		outline-offset: 1px;
	}
	.search.bad {
		border-color: var(--edge-error);
	}
	input {
		flex: 1 1 120px;
		min-width: 0;
		height: 28px;
		padding: 0;
		border: 0;
		outline: none;
		background: none;
		color: var(--ink);
		font-size: 14px;
	}
	kbd {
		padding: 1px 6px;
		border: 1px solid var(--border);
		border-radius: 4px;
		font: 500 11.5px var(--font-body);
	}
	.chip {
		display: inline-flex;
		align-items: center;
		gap: 6px;
		max-width: 100%;
		min-height: max(26px, var(--touch));
		padding: 0 8px;
		border: 1px solid var(--edge-control);
		border-radius: min(var(--radius-small), 6px);
		background: var(--fill-selected);
		color: var(--ink);
		font-size: 13px;
		font-weight: 600;
		text-align: left;
	}
	.chip span:first-child {
		font-weight: 400;
		color: var(--ink-secondary);
	}
	.chip.restricted {
		border-color: var(--edge-warning);
	}
	ul {
		position: absolute;
		z-index: 20;
		top: calc(100% + 4px);
		left: 0;
		width: min(520px, 100%);
		max-height: 340px;
		margin: 0;
		padding: 6px;
		overflow: auto;
		list-style: none;
		border: 1px solid var(--border);
		border-radius: min(var(--radius-small), 8px);
		background: var(--surface);
		box-shadow: var(--shadow);
		font-size: 13.5px;
	}
	li {
		display: flex;
		align-items: center;
		gap: 8px;
		min-height: max(30px, var(--touch));
		padding: 3px 8px;
		border-radius: 4px;
		cursor: pointer;
	}
	li:hover,
	li[aria-selected='true'] {
		background: var(--tint);
	}
	small {
		color: var(--ink-muted);
	}
	.kind {
		margin-left: auto;
	}
	.say {
		margin: 6px 2px 0;
		color: var(--ink-error);
		font-size: 13px;
	}
	@media (max-width: 760px) {
		kbd,
		.chip span:first-child {
			display: none;
		}
	}
</style>
