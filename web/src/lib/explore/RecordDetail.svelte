<script lang="ts">
	/** Everything about one flow record: why it counts, why it got its application, and its four times. */
	import type { Schema } from '../api/client.ts';
	import Dialog from '../forms/Dialog.svelte';
	import { count, words } from '../format.ts';
	import { pageOf } from '../entity/open.ts';
	import { clock, full } from '../time.ts';
	import { MARKS, toPair } from './records.ts';

	let { flow, onclose }: { flow: Schema['FlowRecord']; onclose: () => void } = $props();
	const end = (e: Schema['FlowEnd']): string =>
		[
			`${e.address} port ${e.port}`,
			e.name,
			e.site.name,
			e.range.name,
			e.as_number ? `AS${e.as_number} ${e.as_name}` : ''
		]
			.filter((w) => w !== '')
			.join(', ');
	const at = (text: string): string => {
		const t = Date.parse(text);
		const seconds = new Date(t).toISOString().slice(17, 23);
		return full(t).replace(clock(t), `${clock(t)}:${seconds}`);
	};
	const STARTED = { source: 'The sender', destination: 'The receiver', unknown: 'Not known' };
	const groups = $derived<[string, [string, string, (string | undefined)?][]][]>([
		[
			'What',
			[
				['From', end(flow.src)],
				['To', end(flow.dst)],
				[
					'Amount',
					`${words(flow.bytes, 'bytes')} (${count(flow.bytes)} bytes), ${count(flow.packets)} packets`
				],
				['Protocol', `${flow.protocol_name}${flow.tcp_flags ? `, flags ${flow.tcp_flags}` : ''}`],
				['Started by', STARTED[flow.initiator]],
				['Marking', `DSCP ${flow.dscp}`]
			]
		],
		[
			'Why',
			[
				[MARKS[flow.mark], flow.why_mark],
				[flow.category.name, flow.why_category, pageOf(flow.category)],
				...(flow.tags.length > 0
					? ([['Tags', flow.tags.map((t) => t.name).join(', ')]] as [string, string][])
					: []),
				...(flow.router_app ? ([['The router says', flow.router_app]] as [string, string][]) : [])
			]
		],
		[
			'Where',
			[
				['Router', flow.router.name, pageOf(flow.router)],
				[
					'Came in by',
					`${flow.in_interface.name || 'not known'} (${flow.in_role || 'no role'})`,
					pageOf(flow.in_interface)
				],
				['Went out by', flow.out_interface.name || 'not known', pageOf(flow.out_interface)],
				['Next hop', flow.next_hop || 'none'],
				...(flow.vrf ? ([['VRF', String(flow.vrf)]] as [string, string][]) : [])
			]
		],
		[
			'When',
			[
				['Began', at(flow.start)],
				['Ended', at(flow.end)],
				['Sent', at(flow.exported)],
				['Received', at(flow.received)],
				['Stored', at(flow.stored)],
				...(flow.clock_shift_ms
					? ([['Clock', `${count(flow.clock_shift_ms)} ms corrected`]] as [string, string][])
					: [])
			]
		]
	]);
</script>

<Dialog title="One flow record" {onclose}>
	{#each groups as [name, lines] (name)}
		<h3>{name}</h3>
		<dl>
			{#each lines as [key, text, href] (key)}
				<dt>{key}</dt>
				<dd>
					{#if href}<a {href}>{text}</a>{:else}{text}{/if}
				</dd>
			{/each}
		</dl>
	{/each}
	{#snippet foot()}
		<button class="control" onclick={() => (toPair(flow.src.address, flow.dst.address), onclose())}>
			Show only these two
		</button>
	{/snippet}
</Dialog>

<style>
	h3 {
		margin: 14px 0 4px;
		font: 600 13px/20px var(--font-body);
	}
	dl {
		display: grid;
		grid-template-columns: 116px minmax(0, 1fr);
		gap: 4px 12px;
		margin: 0;
		font-size: 13px;
	}
	dt {
		color: var(--ink-muted);
	}
	dd {
		margin: 0;
		overflow-wrap: anywhere;
	}
</style>
