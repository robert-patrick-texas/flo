<script lang="ts">
	/** The help of one page: what it answers, its sections in their order, what a person can do, and the words. */
	import { session } from '../state/session.svelte.ts';
	import { byStep, canFor } from './all.ts';
	import { TERMS } from './terms.ts';
	import { plain, type Help } from './texts.ts';

	interface Props {
		help: Help;
		/** Of its headings. */
		level: 2 | 3;
		/** With the text of each ?. */
		whole?: boolean;
	}
	let { help, level, whole = false }: Props = $props();
	const may = (role: Parameters<typeof session.may>[0]): boolean => session.may(role);
	const groups = $derived(byStep(help, may));
	const can = $derived(canFor(help, may));
</script>

{#snippet head(text: string)}
	<svelte:element this={`h${level}`} class="head">{text}</svelte:element>
{/snippet}
<!-- `app:backup` is text to type. -->
{#snippet said(text: string)}
	{#each text.split('`') as part, i (i)}{#if i % 2}<code>{part}</code>{:else}{part}{/if}{/each}
{/snippet}

<p class="what">{help.what}</p>
{#if groups.length > 0}
	{@render head('On this page')}
	{#each groups as { first, sections }, i (i)}
		{#if first}<p class="first">{first} to see:</p>{/if}
		<dl class={{ step: first }}>
			{#each sections as s (s.title)}
				<dt>{plain(s.title)}</dt>
				<dd>{@render said(s.line)}</dd>
				{#if whole && s.shows}
					<dd><b>Shows:</b> {s.shows}</dd>
					<dd><b>Read it:</b> {s.read}</dd>
					<dd><b>Do:</b> {s.do}</dd>
				{/if}
			{/each}
		</dl>
	{/each}
{/if}
{#if can.length > 0}
	{@render head('What you can do')}
	<ul>
		{#each can as line (line)}<li>{@render said(line)}</li>{/each}
	</ul>
{/if}
{#if help.words.length > 0}
	{@render head('Words')}
	<dl>
		{#each help.words as word (word)}
			<dt>{word}</dt>
			<dd>{TERMS[word]}</dd>
		{/each}
	</dl>
{/if}

<style>
	.what {
		margin: 4px 0 0;
	}
	.head {
		margin: 16px 0 0;
		font: 600 14px/20px var(--font-body);
		letter-spacing: 0;
	}
	.first {
		margin: 14px 0 0;
		font-size: 13.5px;
		line-height: 19px;
	}
	.step {
		padding-left: 12px;
		border-left: 2px solid var(--border);
	}
	dl,
	ul {
		margin: 0;
		font-size: 13.5px;
		line-height: 19px;
	}
	dt {
		margin-top: 9px;
		font-weight: 600;
	}
	dd {
		margin: 0;
		color: var(--ink-secondary);
	}
	dd b {
		color: var(--ink);
		font-weight: 600;
	}
	ul {
		margin-top: 6px;
		padding-left: 18px;
		color: var(--ink-secondary);
	}
</style>
