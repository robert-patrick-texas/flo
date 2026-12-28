/** A table as a CSV file. A cell that a spreadsheet would run as a formula gets an apostrophe, as in the API. */
export type Cell = string | number | null | undefined;

const RISKY = /^[=+\-@\t\r]/;

function cell(value: Cell): string {
	if (value == null) return '';
	if (typeof value === 'number') return String(value);
	const text = RISKY.test(value) ? `'${value}` : value;
	return /[",\n\r]/.test(text) ? `"${text.replaceAll('"', '""')}"` : text;
}

export const csv = (rows: readonly (readonly Cell[])[]): string =>
	rows.map((row) => row.map(cell).join(',')).join('\r\n') + '\r\n';

/** A name for a file: "Busiest sites" is "flo-busiest-sites". */
export const fileName = (title: string): string =>
	'flo-' +
	title
		.toLowerCase()
		.replace(/[^a-z0-9]+/g, '-')
		.replace(/^-|-$/g, '')
		.slice(0, 60);

/** Gives the person a file. */
export function save(data: Blob, name: string): void {
	const url = URL.createObjectURL(data);
	const link = document.createElement('a');
	link.href = url;
	link.download = name;
	link.click();
	setTimeout(() => URL.revokeObjectURL(url), 10_000);
}
