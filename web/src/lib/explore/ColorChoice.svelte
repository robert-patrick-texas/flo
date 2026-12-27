<script lang="ts">
	/** Whether the colors of a table are over all of it, or in each row by itself: there a small site shows its largest too. */
	import { focus } from '../state/focus.svelte.ts';
	import Choice from './Choice.svelte';
	import { byRow } from './choices.ts';
</script>

<Choice
	label="Color scale"
	options={[
		{ id: 'all', name: 'Whole table' },
		{ id: 'row', name: 'Each row' }
	]}
	value={byRow() ? 'row' : 'all'}
	onchoose={(c) => focus.setOption('color', c === 'all' ? null : c)}
/>
