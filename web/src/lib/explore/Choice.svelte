<script lang="ts" generics="Id extends string">
	/** A choice of one from a list, with its label beside it. */
	interface Props {
		label: string;
		options: readonly { id: Id; name: string }[];
		value: Id;
		onchoose: (id: Id) => void;
	}
	let { label, options, value, onchoose }: Props = $props();
	const id = $props.id();
</script>

<span class="choice">
	<label for={id}>{label}</label>
	<select {id} class="control" {value} onchange={(e) => onchoose(e.currentTarget.value as Id)}>
		{#each options as o (o.id)}<option value={o.id}>{o.name}</option>{/each}
	</select>
</span>

<style>
	.choice {
		display: inline-flex;
		align-items: center;
		gap: 6px;
		min-width: 0;
		color: var(--ink-secondary);
		font-size: 13px;
		white-space: nowrap;
	}
	select {
		min-width: 0;
		height: max(28px, var(--touch));
		padding: 0 6px;
		font-size: 13px;
	}
</style>
