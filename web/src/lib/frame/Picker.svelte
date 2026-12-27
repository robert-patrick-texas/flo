<script lang="ts">
	/** One picker of the selection. Several values of one kind widen it. */
	import { focus } from '../state/focus.svelte.ts';
	import { learn } from '../state/names.svelte.ts';
	import FindList from './FindList.svelte';
	import type { Option, PickerOf } from './pickers.ts';
	import Pop from './Pop.svelte';

	let { of }: { of: PickerOf } = $props();
	let text = $state('');
	function choose(o: Option): void {
		learn(of.field, o.id, o.detail && of.field !== 'interface' ? `${o.name} ${o.detail}` : o.name);
		focus.toggle(of.field, o.id, undefined, true);
	}
</script>

<Pop text={of.name} look="control bare">
	<FindList
		label={of.name}
		find="Find: {of.name}"
		key={of.field}
		load={of.load}
		picked={focus.picked(of.field)}
		onchoose={choose}
		bind:text
	/>
</Pop>
