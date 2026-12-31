<script lang="ts">
	/** One address of a server in its form: which ports of it, and whether the Internet reaches it. On a phone it is a card. */
	import { api } from '../api/client.ts';
	import { useGet } from '../ask/ask.ts';
	import { net } from '../define/ranges.ts';
	import Field from '../forms/Field.svelte';
	import Icon from '../frame/Icon.svelte';
	import { knownOf, pasted, type Entry, type Line } from './enterprise.ts';
	import { hasPorts, protocolName, SERVER_PROTOCOLS } from './words.ts';

	interface Props {
		line: Line;
		n: number;
		/** What the address data said of it when it was stored. */
		known?: Entry | undefined;
		/** The mistake of one of its fields. */
		of: (field: string) => string | undefined;
		/** Several addresses came at once. */
		onmany: (ranges: string[], at: HTMLElement) => void;
		onremove?: ((at: HTMLElement) => void) | undefined;
	}
	let { line = $bindable(), n, known, of, onmany, onremove }: Props = $props();
	/** Asked when somebody comes to the row, or goes on to its next field: a form with 200 rows asks nothing at first. */
	let asked = $state('');
	const first = $derived(asked.split(/[/-]/)[0]?.trim() ?? '');
	const about = useGet(
		() => ['explain', first],
		(signal) =>
			api.GET('/explain/address/{address}', { params: { path: { address: first } }, signal }),
		() => net(first) !== null
	);
	const now = $derived(
		about.isPlaceholderData || asked !== line.range.trim() ? undefined : about.data
	);
	const direct = $derived(now?.scope === 'registered-no-nat');
	const says = $derived(
		[
			// The list says more of an address than the question about one.
			known && known.range === line.range.trim() ? knownOf(known) : now ? knownOf(now) : '',
			direct ? 'passes the firewall without NAT' : ''
		]
			.filter(Boolean)
			.join(', ')
	);
	/** Offered first where it is likely, and never chosen for the person. */
	const [no, same, other] = [
		{ value: 'no', name: 'No' },
		{ value: 'same', name: 'At this address' },
		{ value: 'other', name: 'At another address' }
	];
	const reached = $derived(direct ? [same, no, other] : [no, same, other]);
	const ports = $derived(hasPorts(Number(line.protocol)));
	const usual = [{ value: '0', name: 'Any' }, ...SERVER_PROTOCOLS];
	const protocols = $derived(
		usual.some((p) => p.value === line.protocol)
			? usual
			: [...usual, { value: line.protocol, name: protocolName(Number(line.protocol)) }]
	);
	function paste(e: ClipboardEvent & { currentTarget: HTMLElement }): void {
		const all = pasted(e.clipboardData?.getData('text') ?? '');
		if (!all.length) return;
		e.preventDefault();
		onmany(all, e.currentTarget);
	}
</script>

<div
	class="entry"
	role="group"
	aria-label="Address {n}"
	onfocusin={() => (asked = line.range.trim())}
	onpaste={(e) => (e.target as HTMLElement).matches('.range input') && paste(e)}
>
	<div class="range">
		<Field
			label="Address or range"
			required
			maxlength={100}
			bind:value={line.range}
			error={of('range')}
		/>
	</div>
	<Field label="Protocol" options={protocols} bind:value={line.protocol} error={of('protocol')} />
	<Field
		label="Ports"
		disabled={!ports}
		placeholder="All"
		bind:value={() => (ports ? line.ports : ''), (v) => (line.ports = v)}
		error={of('ports')}
	/>
	<Field
		label="Reached from the Internet"
		options={reached}
		bind:value={() => line.public, (v) => (line.public = v as Line['public'])}
		error={of('public')}
	/>
	<div class="remove">
		{#if onremove}<button
				type="button"
				class="icon-button"
				onclick={(e) => onremove(e.currentTarget)}
			>
				<Icon name="close" size={14} /><span class="sr-only">
					Remove {line.range || 'this row'}
				</span>
			</button>{/if}
	</div>
	{#if line.public === 'other'}
		<span class="lead-in" aria-hidden="true">Public port and address</span>
		<div class="outside">
			<Field
				label="Public address"
				required
				maxlength={45}
				bind:value={line.address}
				error={of('public_address')}
			/>
		</div>
		<Field
			label="Public port"
			inputmode="numeric"
			disabled={!ports}
			placeholder="All"
			bind:value={() => (ports ? line.port : ''), (v) => (line.port = v)}
			error={of('public_port')}
		/>
	{/if}
	{#if says}<p>{says}</p>{/if}
</div>

<style>
	.entry {
		display: grid;
		grid-template-columns: minmax(0, 1fr) 92px 130px 172px 28px;
		gap: 6px 8px;
		align-items: start;
	}
	.remove {
		padding-top: 4px;
	}
	.lead-in {
		grid-column: 1 / 3;
		padding-top: 9px;
		color: var(--ink-secondary);
		font-size: 13px;
		text-align: right;
	}
	.outside {
		grid-column: 4;
		grid-row: 2;
	}
	p {
		grid-column: 1 / -1;
		margin: 0 0 2px;
		color: var(--ink-secondary);
		font-size: 12.5px;
		line-height: 16px;
		overflow-wrap: anywhere;
	}
	/* The heads of the columns stand above all rows. */
	@media (min-width: 761px) {
		.entry :global(label) {
			position: absolute;
			clip-path: inset(50%);
		}
	}
	@media (max-width: 760px) {
		.entry {
			position: relative;
			grid-template-columns: repeat(2, minmax(0, 1fr));
			gap: 10px;
			padding: 10px 12px 12px;
			border: 1px solid var(--border);
			border-radius: var(--corner);
		}
		.range,
		.outside,
		.entry > :global(.field:nth-of-type(4)) {
			grid-column: 1 / -1;
			grid-row: auto;
		}
		.lead-in {
			display: none;
		}
		.remove {
			position: absolute;
			top: 0;
			right: 2px;
			padding: 0;
		}
	}
</style>
