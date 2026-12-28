<script lang="ts">
	/** Address data: the ranges in force, and what each source says about them. */
	import Entries from '#lib/admin/Entries.svelte';
	import Merged from '#lib/admin/Merged.svelte';
	import Tabs from '#lib/admin/Tabs.svelte';
	import Title from '#lib/admin/Title.svelte';
	import { rooted } from '#lib/root.ts';
	import { focus } from '#lib/state/focus.svelte.ts';

	let adding = $state(false);
	const entries = $derived(focus.option('show') === 'entries');
	/** The form stands beside the list that gets the new one. */
	function add(): void {
		adding = true;
		focus.setOption('show', 'entries');
	}
</script>

<Title
	title="Address data"
	lead="Several sources say what a range is. For each value the highest source wins, and the smallest range wins over a larger one."
>
	<button class="control" onclick={add}>Add a range</button>
	<a class="control" href={rooted('/admin/imports?kind=ranges')}>Import a file</a>
	<a class="control" href={rooted('/admin/conflicts')}>Where sources disagree</a>
</Title>
<Tabs
	label="What to show"
	options={[
		{ value: 'ranges', name: 'Ranges in force' },
		{ value: 'entries', name: 'What each source says' }
	]}
/>
{#if entries}<Entries bind:adding />{:else}<Merged />{/if}
