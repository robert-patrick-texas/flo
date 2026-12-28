/**
 * flo can stand below a path of a site, such as https://example.com/flo/. A path inside flo never has that part: "/sites/101" is
 * what flo stores and compares, everywhere the same. An address has it, and a link needs an address.
 */
import { resolve } from '$app/paths';

/** "/flo", or nothing at the root. flo-api writes it into the page (internal/front). */
const root = resolve('/').slice(0, -1);

/** The address of a path inside flo, for a link, a request or goto. focus.href and linkTo give addresses already. */
export const rooted = (path: string): string => root + path;

/** The path inside flo of an address, such as that of the page. */
export const pathIn = (pathname: string): string => pathname.slice(root.length) || '/';
