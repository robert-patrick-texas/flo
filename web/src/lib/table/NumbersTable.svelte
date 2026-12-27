<script lang="ts">
	/** The numbers behind a chart. A click on a head sorts. */
	import DataTable, { type Col } from './DataTable.svelte';
	import { shown, type NumberRow, type Numbers } from './numbers.ts';

	let { numbers, caption }: { numbers: Numbers; caption: string } = $props();
	const cols = $derived(
		numbers.columns.map((c, i): Col<NumberRow> => ({
			id: String(i),
			name: c.name,
			right: c.measure !== undefined || c.change,
			whole: c.time,
			text: (r) => shown(r.cells[i], c),
			sort: (r) => r.cells[i],
			...(i === 0 ? { href: (r: NumberRow) => r.href } : {})
		}))
	);
</script>

<DataTable
	{caption}
	{cols}
	rows={numbers.rows}
	key={(r) => String(numbers.rows.indexOf(r))}
	height={420}
	nothing="No rows."
/>
