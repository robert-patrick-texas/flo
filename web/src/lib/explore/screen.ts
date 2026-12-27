import { MediaQuery } from 'svelte/reactivity';

/** A phone: the same width as in look.css. */
export const phone = new MediaQuery('max-width: 760px');
/** A finger reads a time chart, and does not zoom it. */
export const finger = new MediaQuery('pointer: coarse');
