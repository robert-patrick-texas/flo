<script lang="ts">
	/** The rules of an application or a tag. One rule that matches is enough, and in a rule each filled field must match. */
	import { untrack } from 'svelte';
	import type { Wrong } from '../forms/wrong.svelte.ts';
	import Choose from './Choose.svelte';
	import { className } from './facts.ts';
	import Listed from './Listed.svelte';
	import type { Names } from './names.svelte.ts';
	import { readRanges } from './ranges.ts';
	import * as read from './rules.ts';

	interface Props {
		rules: read.Rule[];
		names: Names;
		wrong: Wrong;
		/** Only a tag can test a traffic group. */
		groups?: boolean;
	}
	let { rules = $bindable(), names, wrong, groups = false }: Props = $props();
	const MOST = 100;
	const CLASSES = ['extranet', 'internal', 'internet'];
	/** A rule that goes takes its fields with it, and not those of the last one. */
	let next = 0;
	const fresh = (): number => next++;
	let keys = $state(untrack(() => rules.map(fresh)));

	const kinds = $derived([
		['provider', 'providers', 'Provider list'],
		['label', 'labels', 'Label'],
		['site', 'sites', 'Site'],
		...(groups ? ([['group', 'groups', 'Traffic group']] as const) : [])
	] as const);
	const FIELDS =
		'dscp protocols ports providers labels sites groups classes prefixes router_apps'.split(' ');
	const FEW = 2;
	const rare = (r: read.Rule): boolean =>
		[r.labels, r.sites, r.classes, r.groups, r.prefixes, r.router_apps].some((x) => x?.length);
</script>

{#snippet pick(r: read.Rule, i: number, [kind, key, label]: (typeof kinds)[number])}
	<Choose
		{label}
		error={wrong.of(`rules.${i}.${key}`)}
		sections={[
			{
				name: label,
				options: names.options(kind),
				chosen: r[key] ?? [],
				set: (ids) => (r[key] = ids),
				of: (id) => names.of(kind, id)
			}
		]}
	/>
{/snippet}

<div class="rules">
	<p>A flow matches when one rule matches. In a rule, every field that you fill in must match.</p>
	{#each rules as r, i (keys[i])}
		{const inside = $derived(FIELDS.map((f) => wrong.of(`rules.${i}.${f}`)))}
		{const said = $derived(wrong.of(`rules.${i}`))}
		<fieldset>
			<legend>Rule {i + 1}</legend>
			<Listed
				label="Marking (DSCP)"
				placeholder="EF, AF41, CS3"
				read={read.readMarkings}
				write={read.marking}
				error={wrong.of(`rules.${i}.dscp`)}
				bind:value={r.dscp}
			/>
			<div class="pair">
				<Listed
					label="Protocols"
					placeholder="TCP, UDP"
					read={read.readProtocols}
					write={read.protocol}
					error={wrong.of(`rules.${i}.protocols`)}
					bind:value={r.protocols}
				/>
				<Listed
					label="Ports"
					placeholder="443, 3478-3481"
					read={read.readPorts}
					error={wrong.of(`rules.${i}.ports`)}
					bind:value={r.ports}
				/>
			</div>
			{#if kinds[0]}{@render pick(r, i, kinds[0])}{/if}
			<details open={untrack(() => rare(r))}>
				<summary>More tests</summary>
				<div class="more">
					<div class="pair">
						{#each kinds.slice(1) as k (k[0])}{@render pick(r, i, k)}{/each}
						<Choose
							label="Class"
							error={wrong.of(`rules.${i}.classes`)}
							sections={[
								{
									name: 'Class',
									options: CLASSES.map((c, id) => ({ id, name: className(c) })),
									chosen: (r.classes ?? []).map((c) => CLASSES.indexOf(c)),
									set: (ids) => (r.classes = ids.map((x) => CLASSES[x] ?? '')),
									of: (id) => className(CLASSES[id] ?? '')
								}
							]}
						/>
					</div>
					<Listed
						label="Address ranges"
						rows={FEW}
						read={readRanges}
						error={wrong.of(`rules.${i}.prefixes`)}
						bind:value={r.prefixes}
					/>
					<Listed
						label="Name that the router gives"
						read={read.readNames}
						help="Commas between names"
						error={wrong.of(`rules.${i}.router_apps`)}
						bind:value={r.router_apps}
					/>
				</div>
			</details>
			{#if said && !inside.includes(said)}<p class="error" role="alert">
					<span aria-hidden="true">▲</span>
					{said}
				</p>{/if}
			{#if rules.length > 1}
				<button
					type="button"
					class="quiet"
					onclick={() => {
						rules = rules.toSpliced(i, 1);
						keys = keys.toSpliced(i, 1);
					}}
				>
					Take rule {i + 1} away
				</button>
			{/if}
		</fieldset>
	{/each}
	{#if rules.length < MOST}
		<button
			type="button"
			class="control"
			onclick={() => {
				rules = [...rules, {}];
				keys = [...keys, fresh()];
			}}
		>
			Add a rule
		</button>
	{/if}
</div>

<style>
	.rules,
	fieldset,
	.more {
		display: grid;
		gap: 12px;
		min-width: 0;
	}
	fieldset {
		margin: 0;
		padding: 10px 14px 14px;
		border: 1px solid var(--border);
		border-radius: var(--corner);
	}
	legend {
		padding: 0 6px;
		font-size: 13px;
		font-weight: 600;
	}
	.pair {
		display: grid;
		grid-template-columns: 1fr 1fr;
		gap: 12px;
		align-items: start;
	}
	summary {
		min-height: var(--touch);
		color: var(--ink-link);
		font-size: 13px;
		cursor: pointer;
	}
	.more {
		padding-top: 10px;
	}
	p {
		margin: 0;
		color: var(--ink-secondary);
		font-size: 12.5px;
		line-height: 18px;
	}
	.error {
		color: var(--ink-error);
	}
	.rules > .control,
	.quiet {
		justify-self: start;
	}
</style>
