/**
 * For a form whose "Check" becomes "Save" in its place. The second press of a double click, or a key that is held, would
 * save what nobody has read: it does nothing.
 *
 *     <form onsubmit={submit} {...once}>
 */
function again(e: MouseEvent | KeyboardEvent): void {
	const second = e instanceof KeyboardEvent ? e.repeat && e.key === 'Enter' : e.detail > 1;
	if (second && (e.target as Element).closest('button.main, input')) e.preventDefault();
}
export const once = { onclickcapture: again, onkeydowncapture: again };
