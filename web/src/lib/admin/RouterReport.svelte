<script lang="ts">
	/** What the collector learned from a router: the format, its timers, what is missing, and each template. */
	import type { Schema } from '../api/client.ts';
	import { plural } from '../format.ts';
	import { at, length } from '../time.ts';
	import { FORMATS, perSecond, type Tone } from './words.ts';

	let { report }: { report: Schema['RouterReport'] } = $props();
	type Domain = Schema['RouterDomain'];
	const time = (s: number | null): string => (s === null ? 'Not seen yet' : length(s));
	const sampling = (n: number): string =>
		n === 0 ? 'The router does not say' : n === 1 ? 'Off' : `1 of ${n} packets: totals are wrong`;
	/** Whether the settings ask for records of what leaves the router, by one of its interfaces. */
	const asked = $derived(report.measured_leaving.map((x) => x.name).join(', '));
	const leaving = $derived((egress: boolean): [string, Tone?] =>
		asked === ''
			? egress
				? ['Yes: flo leaves those records out', 'error']
				: ['No']
			: egress
				? [`Yes, as the settings ask for ${asked}`]
				: [`No, and the settings ask for it for ${asked}`, 'error']
	);
	/** Each line with the state that it is in. */
	const facts = $derived((d: Domain): [string, string, Tone?][] => [
		['Format', FORMATS[d.format]],
		['Records', perSecond(d.records_per_second)],
		['Packets', perSecond(d.packets_per_second)],
		[
			'Sampling',
			sampling(d.sampling),
			d.sampling > 1 ? 'error' : d.sampling === 0 ? 'attention' : undefined
		],
		['Active timeout', time(d.active_seconds)],
		['Idle timeout', time(d.idle_seconds)],
		['Sends its templates every', time(d.template_seconds)],
		['Measured when leaving too', ...leaving(d.egress)],
		[
			'Needed fields missing',
			d.missing.join(', ') || 'None',
			d.missing.length > 0 ? 'error' : undefined
		],
		['Option data', d.options.join(', ') || 'None'],
		['Fields that flo does not know', d.unknown.join(', ') || 'None'],
		['First and last packet', `${at(d.first)} to ${at(d.last)}`]
	]);
</script>

{#each report.domains as d (d.domain)}
	<section>
		{#if report.domains.length > 1}<h3>Part {d.domain} of the router</h3>{/if}
		<dl>
			{#each facts(d) as [name, value, tone] (name)}
				<dt>{name}</dt>
				<dd class={tone}>
					{#if tone}<span aria-hidden="true">{tone === 'error' ? '▲' : '◆'}</span>{/if}
					{value}
				</dd>
			{/each}
		</dl>
		<details>
			<summary>{plural(d.templates.length, 'template')}</summary>
			{#each d.templates as t (t.id)}
				<p><b>{t.id}</b>, since {at(t.since)}: {t.fields.join(', ')}</p>
			{/each}
		</details>
	</section>
{:else}<p>It has not sent anything yet. Look at the export settings of the router.</p>{/each}

<style>
	h3 {
		margin: 8px 0;
		font: 600 14px/20px var(--font-body);
	}
	dl {
		display: grid;
		grid-template-columns: max-content minmax(0, 1fr);
		gap: 4px 18px;
		margin: 0 0 8px;
	}
	dt {
		color: var(--ink-secondary);
	}
	dd {
		margin: 0;
		overflow-wrap: anywhere;
	}
	.error {
		color: var(--ink-error);
	}
	.attention {
		color: var(--ink-attention);
	}
	summary {
		min-height: var(--touch);
		cursor: pointer;
	}
	p {
		margin: 6px 0;
		font-size: 13px;
		overflow-wrap: anywhere;
	}
	@media (max-width: 760px) {
		dl {
			grid-template-columns: minmax(0, 1fr);
			gap: 0;
		}
		dd {
			margin-bottom: 8px;
		}
	}
</style>
