<script lang="ts">
	/** Which traffic a panel is about: that of the page, narrowed by what the panel keeps itself. */
	import Check from '../forms/Check.svelte';
	import Icon from '../frame/Icon.svelte';
	import { periodName } from '../frame/periods.ts';
	import { focus } from '../state/focus.svelte.ts';
	import { chipText, need } from '../state/names.svelte.ts';
	import { sameTerm, type Term } from '../state/terms.ts';
	import { withChange, type Panel } from './looks.ts';

	let { panel: p, onchange }: { panel: Panel; onchange: (panel: Panel) => void } = $props();
	const q = $derived(p.query);
	const terms = $derived(q?.selection ?? []);
	$effect(() => need(terms));
	const ask = (change: Partial<NonNullable<Panel['query']>>): void =>
		onchange(withChange(p, change));
	const own = (selection: Term[]): void => ask({ selection });
	/** Nobody can change the text here, but it can go. */
	function dropText(change: Partial<NonNullable<Panel['query']>> = {}): void {
		if (!q) return;
		const rest = { ...q };
		delete rest.search;
		onchange(withChange({ ...p, query: rest }, change));
	}
	function take(): void {
		const f = focus.ask();
		if (p.own_focus) return dropText({ ...f });
		own([...terms, ...(f.selection ?? []).filter((t) => !terms.some((m) => sameTerm(m, t)))]);
	}
	/** A panel that begins to keep its own takes the page as it is now. */
	function keepOwn(on: boolean): void {
		if (!q) return;
		const { direction, time } = focus.ask();
		onchange({
			...p,
			own_focus: on,
			...(on ? { query: { ...q, time, direction: direction ?? 'both' } } : {})
		});
	}
</script>

{#if q}
	<fieldset>
		<legend>Traffic</legend>
		<Check
			label="Keeps its own selection and time"
			help="Else it follows the page: its search, its period and each click."
			bind:checked={() => p.own_focus === true, keepOwn}
		/>
		{#if terms.length > 0 || q.search}
			<ul aria-label="Always narrowed to">
				{#each terms as t (t.field + (t.op ?? 'is') + t.values.join())}
					{const chip = $derived(chipText(t))}
					<li>
						<span>{chip.kind} <b>{chip.value}</b></span>
						<button class="icon-button" onclick={() => own(terms.filter((x) => x !== t))}>
							<Icon name="close" size={13} /><span class="sr-only">
								Remove {chip.kind}
								{chip.value}
							</span>
						</button>
					</li>
				{/each}
				{#if q.search}
					<li>
						<span>Text <b>{q.search}</b></span>
						<button class="icon-button" onclick={() => dropText()}>
							<Icon name="close" size={13} /><span class="sr-only">
								Remove the text {q.search}
							</span>
						</button>
					</li>
				{/if}
			</ul>
		{/if}
		{#if p.own_focus}<p>Period: {periodName(q.time)}</p>{/if}
		<button class="control" aria-disabled={focus.empty && !p.own_focus} onclick={take}>
			{p.own_focus
				? 'Take selection and period of the page'
				: 'Always narrow it to the selection of the page'}
		</button>
	</fieldset>
{/if}

<style>
	fieldset {
		display: grid;
		gap: 10px;
		min-width: 0;
		margin: 0;
		padding: 0;
		border: 0;
	}
	legend {
		margin-bottom: 6px;
		padding: 0;
		font-size: 13px;
		font-weight: 600;
	}
	ul {
		display: grid;
		gap: 4px;
		margin: 0;
		padding: 0;
		list-style: none;
	}
	li {
		display: flex;
		align-items: center;
		justify-content: space-between;
		padding-left: 9px;
		border: 1px solid var(--border);
		border-radius: 6px;
		font-size: 13px;
	}
	p {
		margin: 0;
		color: var(--ink-secondary);
		font-size: 13px;
	}
	.control {
		height: auto;
		min-height: max(32px, var(--touch));
		padding-block: 5px;
		text-align: left;
		white-space: normal;
	}
</style>
