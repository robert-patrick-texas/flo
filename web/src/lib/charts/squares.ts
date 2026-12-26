/** Whole squares that add up to 100: the largest remainders get the spare ones. null: a part is not known, or all are 0. */
export function squares(values: readonly (number | null)[]): number[] | null {
	const all = values.reduce<number>((a, v) => a + (v ?? 0), 0);
	if (all <= 0 || values.some((v) => v === null)) return null;
	const raw = values.map((v) => ((v ?? 0) / all) * 100);
	const whole = raw.map(Math.floor);
	const spare = 100 - whole.reduce((a, v) => a + v, 0);
	raw
		.map((v, i) => ({ i, left: v - Math.floor(v) }))
		.sort((a, b) => b.left - a.left)
		.slice(0, spare)
		.forEach(({ i }) => (whole[i] = (whole[i] ?? 0) + 1));
	return whole;
}
