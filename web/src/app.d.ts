declare global {
	namespace App {
		interface PageState {
			/** Steps that "Back one step" can undo on this page. */
			steps?: number;
		}
		/** What the load function of a page may say about its frame. */
		interface PageData {
			/** false: no header, such as a wall screen. */
			frame?: boolean;
			/** true: for people who are not signed in too. */
			open?: boolean;
			/** true: the search box, the period and the slider stand above the page. */
			selection?: boolean;
		}
	}
}
export {};
