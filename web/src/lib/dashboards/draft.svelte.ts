/** A dashboard while a person changes it. Nothing is saved until they say so, and each step can be undone. */
import type { Input } from './file.ts';
import { LOOKS, look, questionFor, type LookId, type Panel } from './looks.ts';
import { COLUMNS, freshId, MOST_HEIGHT, MOST_PANELS, type Content } from './panels.ts';
import { clamp } from '../state/window.ts';

const MOST_STEPS = 50;

export class Draft {
	name = $state('');
	shared = $state(false);
	content = $state.raw<Content>({ focus: { time: { last: '24h' } }, panels: [] });
	/** The panel that the form is about. */
	chosen = $state<string | null>(null);
	/** What was just done, for the screen reader. */
	said = $state('');
	#past = $state.raw<Content[]>([]);
	/** Typing in one field, or dragging one corner, is one step. */
	#last = '';
	#saved = $state('');

	/** `saved` is false for one that is not stored anywhere yet: leaving then loses it. */
	constructor(from: Pick<Input, 'name' | 'shared' | 'content'>, saved = true) {
		this.name = from.name;
		this.shared = from.shared;
		this.content = from.content;
		if (saved) this.#saved = this.#text();
	}

	#text(): string {
		return JSON.stringify([this.name.trim(), this.shared, this.content]);
	}
	get dirty(): boolean {
		return this.#text() !== this.#saved;
	}
	/** It is stored now. */
	settle(): void {
		this.#saved = this.#text();
	}

	get panels(): readonly Panel[] {
		return this.content.panels;
	}
	get full(): boolean {
		return this.panels.length >= MOST_PANELS;
	}
	get canUndo(): boolean {
		return this.#past.length > 0;
	}

	#change(content: Content, step = ''): void {
		if (step === '' || step !== this.#last)
			this.#past = [...this.#past.slice(1 - MOST_STEPS), this.content];
		this.#last = step;
		this.content = content;
	}
	#set(panels: Panel[], step = ''): void {
		this.#change({ ...this.content, panels }, step);
	}

	undo(): void {
		const before = this.#past.at(-1);
		if (!before) return;
		this.#past = this.#past.slice(0, -1);
		this.#last = '';
		this.content = before;
		if (!this.panels.some((p) => p.id === this.chosen)) this.chosen = null;
		this.said = 'The last change is undone.';
	}

	opensWith(focus: Content['focus']): void {
		this.#change({ ...this.content, focus });
	}

	/** To this place in the reading order, from 0. */
	move(id: string, to: number): void {
		const from = this.panels.findIndex((p) => p.id === id);
		const panel = this.panels[from];
		const place = clamp(to, 0, this.panels.length - 1);
		if (!panel || place === from) return;
		this.#set(this.content.panels.toSpliced(from, 1).toSpliced(place, 0, panel));
		this.said = `${panel.title}: place ${place + 1} of ${this.panels.length}.`;
	}

	resize(id: string, width: number, height: number): void {
		const w = clamp(Math.round(width), 1, COLUMNS);
		const h = clamp(Math.round(height), 1, MOST_HEIGHT);
		const panel = this.panels.find((p) => p.id === id);
		if (!panel || (panel.width === w && panel.height === h)) return;
		this.update({ ...panel, width: w, height: h }, `size ${id}`);
		this.said = `${panel.title}: ${w} of ${COLUMNS} columns, ${h} steps high.`;
	}

	update(panel: Panel, step = ''): void {
		this.#set(
			this.content.panels.map((p) => (p.id === panel.id ? panel : p)),
			step
		);
	}

	add(id: LookId): void {
		if (this.full) return;
		const l = look(id);
		const query = questionFor(l, undefined);
		const panel: Panel = {
			id: freshId(this.panels),
			title:
				l.id === 'text'
					? 'Note'
					: l.name.replace(/^Number: /, '').replace(/^./, (c) => c.toUpperCase()),
			visual: l.visual,
			width: l.size[0],
			height: l.size[1],
			...(query ? { query } : {}),
			...(l.id === 'circuits'
				? { source: 'listCircuitUse' as const, ask: { time: { last: '24h' } } }
				: {}),
			...(l.id === 'text' ? { text: '' } : {})
		};
		this.#set([...this.content.panels, panel]);
		this.chosen = panel.id;
		this.said = `${panel.title} is added at the end.`;
	}

	copy(id: string): void {
		const at = this.panels.findIndex((p) => p.id === id);
		const panel = this.panels[at];
		if (!panel || this.full) return;
		const twin = { ...panel, id: freshId(this.panels) };
		this.#set(this.content.panels.toSpliced(at + 1, 0, twin));
		this.chosen = twin.id;
		this.said = `A copy of ${panel.title} stands behind it.`;
	}

	remove(id: string): void {
		const panel = this.panels.find((p) => p.id === id);
		if (!panel) return;
		this.#set(this.content.panels.filter((p) => p.id !== id));
		if (this.chosen === id) this.chosen = null;
		this.said = `${panel.title} is removed. Undo brings it back.`;
	}
}

/** The kinds that a person can add. */
export const KINDS = LOOKS;
