/**
 * A picture of a panel, just as it looks, for a ticket or a slide. The browser draws a copy of the panel, with its styles
 * written into it, through an SVG image. Nothing leaves the page.
 */
import { save } from './csv.ts';

/** What a chart needs to look the same. The full list of the browser has 400 names, and is slow for a large chart. */
const STYLES = `
	align-items align-self background-color background-image background-position background-repeat background-size
	border-bottom border-collapse border-left border-radius border-right border-spacing border-top box-shadow box-sizing
	clip-path color column-gap display dominant-baseline fill flex-basis flex-direction flex-grow flex-shrink flex-wrap
	font-family font-size font-style font-variant-numeric font-weight grid-auto-rows grid-column-end grid-column-start
	grid-template-columns grid-template-rows height justify-content justify-items justify-self left letter-spacing
	line-height list-style-type margin-bottom margin-left margin-right margin-top max-height max-width min-height min-width
	opacity order overflow-x overflow-y padding-bottom padding-left padding-right padding-top paint-order position right
	rotate row-gap stroke stroke-dasharray stroke-linecap stroke-linejoin stroke-width table-layout text-align text-anchor
	text-decoration-line text-overflow top transform translate vertical-align visibility white-space width writing-mode`
	.trim()
	.split(/\s+/);
const PAD = 16;
/** The room for the caption. */
const FOOT = 14;
/** Twice the size, so that the words stay sharp on a slide. */
const SCALE = 2;
const MOST_NODES = 20_000;
const TOO_LARGE = 'This chart is too large for a picture.';
/** A larger canvas than this is empty in some browsers. */
const MOST_PIXELS = 32_767;

function dress(own: CSSStyleDeclaration, style: CSSStyleDeclaration): void {
	for (const name of STYLES) {
		// A path in here points into the page, and the picture has no page.
		const value = style.getPropertyValue(name);
		if (value !== '') own.setProperty(name, value);
	}
}

/** What the styles draw before or after the content, such as an arrow: a copy has no such part, so it gets an element. */
function drawn(el: Element, which: '::before' | '::after'): HTMLElement | null {
	const style = getComputedStyle(el, which);
	if (style.content === 'none' || style.content === 'normal' || style.display === 'none')
		return null;
	const span = document.createElement('span');
	dress(span.style, style);
	span.textContent = /^"(.*)"$/.exec(style.content)?.[1] ?? '';
	return span;
}

/** A part that scrolls shows all it holds, and what is around it grows with it. */
function unroll(from: Element, el: Element, copyFor: ReadonlyMap<Element, HTMLElement>): void {
	const { overflowX, overflowY } = getComputedStyle(el);
	const down = overflowY === 'hidden' ? 0 : el.scrollHeight - el.clientHeight;
	const right = overflowX === 'hidden' ? 0 : el.scrollWidth - el.clientWidth;
	copyFor.get(el)?.style.setProperty('overflow', 'hidden');
	for (let at: Element | null = el; at && (down > 0 || right > 0); at = at.parentElement) {
		const style = copyFor.get(at)?.style;
		if (!style) return;
		for (const [side, by, tracks] of [
			['height', down, 'grid-template-rows'],
			['width', right, 'grid-template-columns']
		] as const) {
			if (by <= 0) continue;
			style.setProperty(side, `${parseFloat(style.getPropertyValue(side)) + by}px`);
			style.setProperty(`max-${side}`, 'none');
			// The sizes of the tracks are those of the small one.
			if (at !== el) style.setProperty(tracks, 'none');
		}
		if (at === from) return;
	}
}

function copyOf(from: Element): HTMLElement {
	const to = from.cloneNode(true) as HTMLElement;
	const originals = [from, ...from.querySelectorAll('*')];
	const copies = [to, ...to.querySelectorAll<HTMLElement>('*')];
	if (originals.length > MOST_NODES) throw new Error(TOO_LARGE);
	const copyFor = new Map(originals.map((el, i) => [el, copies[i] as HTMLElement]));
	const scrolls: Element[] = [];
	for (const [el, copy] of copyFor) {
		const style = getComputedStyle(el);
		dress(copy.style, style);
		if (/auto|scroll/.test(style.overflowX + style.overflowY)) scrolls.push(el);
		if (el instanceof HTMLCanvasElement) {
			// A copy of a canvas is empty.
			const image = document.createElement('img');
			image.src = el.toDataURL();
			image.style.cssText = copy.style.cssText;
			copy.replaceWith(image);
		}
		const [before, after] = [drawn(el, '::before'), drawn(el, '::after')];
		if (before) copy.prepend(before);
		if (after) copy.append(after);
	}
	for (const el of scrolls) unroll(from, el, copyFor);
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
	const copy = copyOf(node);
	const [w, h] = [copy.style.width, copy.style.height].map(
		(size) => Math.ceil(parseFloat(size)) + 2 * PAD
	) as [number, number];
	if (Math.max(w, h) * SCALE > MOST_PIXELS) throw new Error(TOO_LARGE);
	const foot = caption === '' ? 0 : FOOT;
	const body = new XMLSerializer().serializeToString(copy);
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

/** To the clipboard, or as a file: when `asFile` asks for it, and where the browser gives pages no clipboard. Says which. */
export async function takePicture(
	node: HTMLElement,
	name: string,
	caption: string,
	asFile: boolean
): Promise<'copied' | 'saved'> {
	const picture = pictureOf(node, caption);
	try {
		if (asFile) throw new Error('A file is wanted.');
		await navigator.clipboard.write([new ClipboardItem({ 'image/png': picture })]);
		return 'copied';
	} catch {
		save(await picture, `${name}.png`);
		return 'saved';
	}
}
