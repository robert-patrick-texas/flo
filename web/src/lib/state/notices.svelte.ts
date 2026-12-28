/** Short messages at the foot of the page: a link was copied, an export is ready. */
export interface Notice {
	id: number;
	text: string;
	bad: boolean;
	/** Where to go, or what to do. */
	link?: { text: string } & ({ href: string } | { run: () => unknown });
}
const MOST = 4;
const SHOWN_FOR = 8000;

class Notices {
	list = $state.raw<Notice[]>([]);
	#next = 1;

	/**
	 * A good message goes by itself. A bad one, or one with a link, stays until it is closed. When the list is full, those that go
	 * by themselves make room first, and those with a link last.
	 */
	say(text: string, more: { bad?: boolean; link?: Notice['link'] } = {}): number {
		const id = this.#next++;
		const notice: Notice = {
			id,
			text,
			bad: more.bad ?? false,
			...(more.link ? { link: more.link } : {})
		};
		const { list } = this;
		const out =
			list.length < MOST
				? undefined
				: (list.find((n) => !n.bad && !n.link) ?? list.find((n) => !n.link) ?? list[0]);
		this.list = [...list.filter((n) => n !== out), notice];
		if (!notice.bad && !notice.link) setTimeout(() => this.close(id), SHOWN_FOR);
		return id;
	}

	close(id: number): void {
		this.list = this.list.filter((n) => n.id !== id);
	}
}

export const notices = new Notices();
