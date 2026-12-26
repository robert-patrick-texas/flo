/**
 * A picture of a panel, just as it looks, for a ticket or a slide. The browser draws a copy of the panel, with its styles
 * written into it, through an SVG image. Nothing leaves the page.
 */
import { save } from './csv.ts';

/** What a chart needs to look the same. The full list of the browser has 400 names, and is slow for a large chart. */
const STYLES = [
	...'align-items align-self background-color background-image background-position background-repeat background-size'.split(
		' '
	),
	...'border-bottom border-collapse border-left border-radius border-right border-spacing border-top box-shadow box-sizing'.split(
		' '
	),
	...'clip-path color column-gap display dominant-baseline fill flex-basis flex-direction flex-grow flex-shrink flex-wrap'.split(
		' '
	),
	...'font-family font-size font-style font-variant-numeric font-weight grid-auto-rows grid-column-end grid-column-start'.split(
		' '
	),
	...'grid-template-columns grid-template-rows height justify-content justify-items justify-self left letter-spacing'.split(
		' '
	),
	...'line-height list-style-type margin-bottom margin-left margin-right margin-top max-height max-width min-height min-width'.split(
		' '
	),
	...'opacity order overflow-x overflow-y padding-bottom padding-left padding-right padding-top paint-order position right'.split(
		' '
	),
	...'rotate row-gap stroke stroke-dasharray stroke-linecap stroke-linejoin stroke-width table-layout text-align text-anchor'.split(
		' '
	),
	...'text-decoration-line text-overflow top transform translate vertical-align visibility white-space width writing-mode'.split(
		' '
	)
];
const PAD = 16;
/** The room for the caption. */
const FOOT = 14;
/** Twice the size, so that the words stay sharp on a slide. */
const SCALE = 2;
const MOST_NODES = 20_000;

function copyOf(from: Element): HTMLElement {
	const to = from.cloneNode(true) as HTMLElement;
	const originals = [from, ...from.querySelectorAll('*')];
	const copies = [to, ...to.querySelectorAll('*')];
	if (originals.length > MOST_NODES) throw new Error('This chart is too large for a picture.');
	originals.forEach((el, i) => {
		const style = getComputedStyle(el);
		const own = (copies[i] as HTMLElement).style;
		for (const name of STYLES) {
			// A path in here points into the page, and the picture has no page.
			const value = style.getPropertyValue(name);
			if (value !== '') own.setProperty(name, value);
		}
	});
	to.querySelectorAll('[data-not-in-picture]').forEach((el) => el.remove());
	to.style.margin = '0';
	return to;
}

async function asData(url: string): Promise<string> {
	const blob = await (await fetch(url)).blob();
	return new Promise((done, failed) => {
		const reader = new FileReader();
		reader.onload = () => done(String(reader.result));
		reader.onerror = () => failed(new Error('The font of the picture did not load.'));
		reader.readAsDataURL(blob);
	});
}

/** The rule of the font, with the font inside it. An image may load nothing. */
async function fontRule(): Promise<string> {
	for (const sheet of document.styleSheets)
		for (const rule of sheet.cssRules)
			if (rule instanceof CSSFontFaceRule) {
				const url = /url\("?([^")]+)"?\)/.exec(rule.cssText)?.[1];
				if (url)
					return rule.cssText.replace(
						url,
						await asData(new URL(url, sheet.href ?? location.href).href)
					);
			}
	return '';
}

/** `caption` stands below it: a picture in a ticket has no page around it that says the period. */
export async function pictureOf(node: HTMLElement, caption = ''): Promise<Blob> {
	const { width, height } = node.getBoundingClientRect();
	const w = Math.ceil(width) + 2 * PAD;
	const h = Math.ceil(height) + 2 * PAD;
	const foot = caption === '' ? 0 : FOOT;
	const body = new XMLSerializer().serializeToString(copyOf(node));
	const style = `<style>${await fontRule()}</style>`;
	const svg = `<svg xmlns="http://www.w3.org/2000/svg" width="${w}" height="${h}">${style}<foreignObject x="${PAD}" y="${PAD}" width="${w - PAD}" height="${h - PAD}">${body}</foreignObject></svg>`;
	const image = new Image();
	image.src = 'data:image/svg+xml;charset=utf-8,' + encodeURIComponent(svg);
	await image.decode();
	const canvas = document.createElement('canvas');
	canvas.width = w * SCALE;
	canvas.height = (h + foot) * SCALE;
	const paint = canvas.getContext('2d');
	if (!paint) throw new Error('This browser cannot draw a picture.');
	paint.scale(SCALE, SCALE);
	paint.fillStyle = getComputedStyle(node).backgroundColor;
	paint.fillRect(0, 0, w, h + foot);
	paint.drawImage(image, 0, 0);
	const look = getComputedStyle(document.body);
	paint.font = `12px ${look.fontFamily}`;
	paint.fillStyle = look.getPropertyValue('--ink-secondary');
	paint.fillText(caption, PAD, h + 2, w - 2 * PAD);
	return new Promise((done, failed) =>
		canvas.toBlob(
			(b) => (b ? done(b) : failed(new Error('This browser cannot draw a picture.'))),
			'image/png'
		)
	);
}

/** To the clipboard, or as a file where the browser gives pages no clipboard. Says which. */
export async function copyPicture(
	node: HTMLElement,
	name: string,
	caption: string
): Promise<'copied' | 'saved'> {
	const picture = pictureOf(node, caption);
	try {
		await navigator.clipboard.write([new ClipboardItem({ 'image/png': picture })]);
		return 'copied';
	} catch {
		save(await picture, `${name}.png`);
		return 'saved';
	}
}
