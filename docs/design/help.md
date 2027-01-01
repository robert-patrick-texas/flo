# Help and plain words

**Every page explains itself, in three sizes and from one source** (D-82). All that a person reads is plain English (D-83).

## Three sizes

| Size | Where | Opens by | At most |
|---|---|---|---|
| **Tip** | Buttons with an icon only, heads of columns | Pointer or keyboard focus. Escape closes it | 12 words |
| **?** | Beside the title of a panel that is hard to read | Click, or Enter | 60 words in three parts: Shows, Read it, Do |
| **Help** | The button in the header | Click, or the key `?` | One line for each section |

- **The ? is for a panel that a person who never saw flo could read wrong.** 25 different ones at most.
- **The help of a page** says what the page answers, each section with one line, what this person can do, and the words. It opens at the right, over a part of the page, and
  over the whole screen on a phone.
- **What a person can do depends on the role,** and the help shows only that.
- **A section that is not there at first has its step before it:** "Click a circuit to see:".
- **A phone has no pointer,** so no tip holds what a person needs. For a screen reader a tip is the description of its button.
- **The texts load when somebody opens help.** The first page is 0.5 KB larger by all of this.

## One source, and a test that holds it to the page

- **`web/src/lib/help/pages/`** has the text of each route: its sections by their titles, in the order of the page. `shared.ts` has panels that stand on several pages, and
  `terms.ts` the words and the heads of columns.
- **`Panel` finds its text by the route and its own title.** So a page needs no change for its help.
- **`web/e2e/help-sections.spec.ts` opens each page in each role** and compares. It fails for a section without a line, for a line without a section, for a wrong order,
  for a name in quotes that the page does not have, and for a word that the page never uses.

**To add a panel or a page:** give it a line in `pages/`. The test names what is missing.

## Plain words

- **The point first.** Active voice, one idea to a sentence, and one word for one thing.
- **20 words to a sentence at most.** A label is a phrase of 1 to 4 words.
- **A message says what happened, then what to do.** An error without its next step is worse than a long one.
- **Names stay as they are:** columns of a CSV, options, routes and commands.
- **Two tests read the sources** and name each sentence that is too long: `web/src/lib/help/words.test.ts` for the pages and `internal/safetext/words_test.go` for errors and
  notes.

## What stays out

A tour through flo, videos, and help that a chat answers.
