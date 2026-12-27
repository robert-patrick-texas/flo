/** Moves a panel to another place, and changes its size, with the pointer. The arrow keys do the same without it. */
import { clamp } from '../state/window.ts';
import { COLUMNS, GAP, MOST_HEIGHT, STEP } from './panels.ts';

type Press = PointerEvent & { currentTarget: HTMLElement };

/** So near to an edge of the window the page scrolls, and by so much. */
const EDGE = 64;
const SCROLL = 16;

export class Arrange {
	/** The panel that is on its way. */
	moving = $state<string | null>(null);
	/** Where it would go: before this one, or after it. */
	over = $state<{ id: string; side: 'before' | 'after' } | null>(null);
	/** The size while a corner is dragged. The charts ask again only when it is let go. */
	size = $state<{ id: string; width: number; height: number } | null>(null);

	/** Follows the pointer until it is let go. Escape, or a pointer that the system takes away, changes nothing. */
	#follow(e: Press, moved: (e: PointerEvent) => void, ended: (keep: boolean) => void): void {
		const end = new AbortController();
		const { signal } = end;
		const finish = (keep: boolean) => (): void => {
			end.abort();
			ended(keep);
		};
		const handle = e.currentTarget;
		handle.setPointerCapture(e.pointerId);
		handle.addEventListener('pointermove', moved, { signal });
		handle.addEventListener('pointerup', finish(true), { signal });
		handle.addEventListener('pointercancel', finish(false), { signal });
		window.addEventListener(
			'keydown',
			(k) => {
				if (k.key !== 'Escape') return;
				k.stopPropagation();
				finish(false)();
			},
			{ signal, capture: true }
		);
	}

	/** `order` are the panels as they stand, and `done` hears the new place. */
	move(e: Press, id: string, order: readonly string[], done: (to: number) => void): void {
		if (e.button !== 0) return;
		this.moving = id;
		this.#follow(
			e,
			(m) => this.#find(m),
			(keep) => {
				const { over } = this;
				this.moving = this.over = null;
				const at = order.indexOf(over?.id ?? '');
				if (!keep || !over || at < 0) return;
				const gap = over.side === 'before' ? at : at + 1;
				// It leaves a gap where it was, so the places after it move up by one.
				done(gap > order.indexOf(id) ? gap - 1 : gap);
			}
		);
	}
	#find({ clientX: x, clientY: y }: PointerEvent): void {
		if (y < EDGE) window.scrollBy(0, -SCROLL);
		else if (y > window.innerHeight - EDGE) window.scrollBy(0, SCROLL);
		// Between two panels the last mark stays: what is marked is what happens.
		for (const el of document.querySelectorAll<HTMLElement>('[data-panel]')) {
			const b = el.getBoundingClientRect();
			if (x < b.left || x > b.right || y < b.top || y > b.bottom) continue;
			const id = el.dataset['panel'] ?? '';
			this.over =
				id === this.moving ? null : { id, side: x < b.left + b.width / 2 ? 'before' : 'after' };
		}
	}

	/** `board` is as wide as the twelve columns. */
	resize(
		e: Press,
		id: string,
		width: number,
		height: number,
		board: HTMLElement,
		done: (width: number, height: number) => void
	): void {
		if (e.button !== 0) return;
		const [x, y] = [e.clientX, e.clientY];
		const column = (board.clientWidth + GAP) / COLUMNS;
		this.size = { id, width, height };
		this.#follow(
			e,
			(m) => {
				this.size = {
					id,
					width: clamp(width + Math.round((m.clientX - x) / column), 1, COLUMNS),
					height: clamp(height + Math.round((m.clientY - y) / STEP), 1, MOST_HEIGHT)
				};
			},
			(keep) => {
				const { size } = this;
				this.size = null;
				if (keep && size) done(size.width, size.height);
			}
		);
	}
}
