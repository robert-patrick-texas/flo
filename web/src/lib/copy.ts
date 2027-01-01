/** Copies text. Without TLS a browser has no clipboard for pages, so the old way with a selected field is the second one. */
export async function copyText(
	text: string,
	field?: HTMLInputElement | HTMLTextAreaElement | null
): Promise<boolean> {
	try {
		await navigator.clipboard.writeText(text);
		return true;
	} catch {
		if (!field) return false;
		field.select();
		return document.execCommand('copy');
	}
}
