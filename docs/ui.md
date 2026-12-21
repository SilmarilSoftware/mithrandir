# User interface

The design language of the web app and the decisions behind it. The UI
changes often, so keep this page to what should stay true and let the
components carry the detail. When a change alters something here, change this
page in the same pull request. Architecture is in
[architecture.md](architecture.md), testing in [testing.md](testing.md).

## Direction

The app should feel like a screening room, not an admin console for its own
plumbing. That means:

- **Chat is the main feature.** Home and a new chat put the ask box and
  editable suggestions together. Suggestions follow the library's media type.
  On a phone the question has its own row above the library and send button.
  [A new chat](media/chat-welcome-dark.png) centres the wizard above
  the composer. Starting points cover
  discovery, building a collection (a playlist on a shared server) and
  organizing the library. A small sample of posters changes daily. Pick a
  title to ask for more like it or a collection to mention it by name.
  The composer stays below the conversation after the first send.
  Opening a chat lands on its latest message, and the page follows what
  arrives while the reader stays at the end. A reply reads top to bottom:
  its quiet tool line, its words, then a draft or up to six linked titles
  from the search. Sending a draft to Review leaves Plex unchanged.
  Follow-up questions fill the empty composer for editing and wait for
  Send. A message sent while a reply runs waits below it in an outlined
  box with Edit and Remove. Waiting messages go together when the reply ends.
  Every page that needs a library offers its own picker.
- **Posters carry the colour.** Proposals and collections use overlapping
  posters for a compact preview. [A chat draft](media/chat-draft-phone.png)
  shows a row of individual posters so you can browse the titles and open
  each one. A tile with the title's initials stands in while a poster loads
  or when it fails.
- **Places, not system objects.** Navigation is Home, Chat, Review,
  Collections, Activity and Settings. Setup things (servers, models, people)
  live in Settings, not beside daily pages.
- **Hide the machinery.** No raw tool names, token counts, IDs or debug links
  in a person's way. Model names and token counts belong in Settings › Usage,
  which only admins see. One exception: when an admin offers more than one
  chat model, the picked model's name sits on a quiet line under the chat
  box, its menu gives each model's name, note and where it runs, and a
  quiet "Switched to" line marks where a chat changed model. A second: in
  a chat, a small gauge and percent follow the model on that line, coral
  from 80%. It opens what the next message sends (instructions and
  tools, messages and replies, search results, free, kept for the reply)
  as shares of the room; only admins see token counts, the model's window
  and a link to Settings. Once older turns give up detail to fit, it says
  what went, and a quiet line in the chat marks the newest trimmed turn.
  Tool calls collapse to one quiet line per turn ("Looked
  through Movies for comedies before 1930 · 7 movies"). Debug is off until an admin
  turns it on for themselves in Settings › Debug. Then a quiet Debug button
  sits on the assistant's message, never inside the user's, and saves a
  snapshot to read and copy from Settings.
- **Say why, then act.** A proposal says why Mithrandir suggested it, and
  "Add to Plex" approves and applies in one step after one confirmation.
  On Home, the poster and title open the proposal in Review. The separate
  "Approve for later" action confirms that Plex is unchanged.
  "Nothing changes in Plex until you add it" stays visible wherever a
  proposal can be applied.
- **An addition never reads as a new collection.** A proposal that adds
  movies to an existing collection carries a coral plus and an "Adds to …"
  tag in lists, and its page shows that collection as it is now beside the
  movies it gains.
- **Agents are people's own tools.** Settings › Agents, for everyone,
  makes and removes the tokens an agent such as Claude Code uses over MCP.
  A new token shows once, with a ready Claude Code command, then never
  again. A proposal an agent sent says so by the token's name in Review
  ("Claude Code · 5 movies", "Drafted by Claude Code").
- **Never look like Plex.** No gold on charcoal.

## Visual system

All colours, radii and fonts are CSS variables in `web/src/app.css`.
Tailwind's `@theme inline` turns them into utilities, so a component writes
`bg-surface text-muted-fg`, never `bg-white text-neutral-500`.

**Two themes.** Twilight (dark, plum with coral) on `:root` and Linen (light,
warm cream with a deeper coral that carries white text) on
`:root[data-theme='light']`, which sets only colours. People pick System,
Light or Dark in the account menu; it is remembered per browser and System
follows the device. `static/theme.js` sets the theme before the first paint
so a light page never flashes dark. A new colour token needs a value in both
themes, and `src/app.css.test.ts` checks the values and contrast pairs.

| Token                                 | Use                                                                                                                                    |
| ------------------------------------- | -------------------------------------------------------------------------------------------------------------------------------------- |
| `bg`, `fg`                            | Page background and body text                                                                                                          |
| `surface`                             | Cards, lists, dialogs, the composer, menus                                                                                             |
| `raised`, `muted`                     | Current navigation item, pressed filters, secondary buttons, quiet fills                                                               |
| `muted-fg`                            | Secondary text, at least 4.5:1 on `bg`, `surface` and `raised`                                                                         |
| `border`                              | Every border                                                                                                                           |
| `accent`, `accent-fg`                 | Coral: the primary action, badges, the logo, and text on it                                                                            |
| `success`, `success-soft`             | Good outcomes (connected, applied, all good)                                                                                           |
| `danger`, `danger-soft`               | Errors and destructive actions, at least 4.5:1 on `surface`                                                                            |
| `ring`                                | Focus outlines (coral)                                                                                                                 |
| `sun` `horizon` `dusk` `silhouette`   | Home’s landscape, from the setting sun to the foreground                                                                               |
| `chart-1` to `chart-4`, `chart-other` | Chart series in that fixed order (coral, teal, gold, violet), then grey for "Other". Marks only, never text; at least 3:1 on `surface` |

**Type.** Inter Tight (600, 700) for headings, Inter (400 to 600) for body
text. Both are bundled from `@fontsource-variable`, never fetched from Google,
because the app is self-hosted.

**Shape.** Pills (`rounded-full`) for navigation, removable chips and badges;
12px (`rounded-md`) for controls; 18px (`rounded-lg`) for cards, lists and
dialogs; 8px (`rounded-sm`) for small inner pieces. Spacing and type sizes use
Tailwind's default scale.

**Brand.** The mark is a one-colour wizard silhouette, drawn at every size
from the same shape. `Wizard` in `web/src/lib/components/shell` draws it inline
in `currentColor`. The logo is the wizard in the accent colour beside the name
in lowercase. A larger wizard heads the signed-out pages, a new chat and
Settings › About. Home pairs its greeting and question with an illustrated
mountain horizon in the current theme. The tagline is "Your personal AI
curator for Plex." The favicon and home-screen icons in `web/static/brand`
are the wizard in linen on a twilight tile in both themes.

## Layout

- **App frame.** A top bar with the logo, Home, Chat, Review (with the count
  waiting), Collections, Activity, Settings and the account menu (theme,
  Activity, Settings, Sign out). No library picker in the top bar and no
  footer; the version is in Settings › About.
- **Phones.** Every page works at 390px wide with nothing scrolling sideways.
  Home, Chat, Review and Collections move to a bottom tab bar; Activity and
  Settings are in the account menu; chat's conversation list is a drawer.
- **Activity** lists every change Mithrandir made to the person's
  collections and playlists, newest first under a heading per day, as a
  sentence in their terms ("Elf joined Christmas"). Titles joining carry the
  coral plus; what Mithrandir did on its own says "Automatic". An auto
  addition offers Undo there, and only there: Home no longer lists them.
- **Filters.** Collections and Review keep their three choices visible in
  `FilterChoices`, with a coral underline on the current one. Choices that
  grow with the library list belong in one `LibraryPicker`. Both pages offer
  “All libraries” and hide the picker when there is only one library.
- **Several servers.** With libraries from one server, a library is named by
  its title. With two or more, pickers group libraries under a heading per
  server. The heading stays visible as its libraries scroll. A library
  named on its own reads "Movies · JVision".
- **Setup** is a checklist. No step moves on by itself: a step is done by its
  data, then its Continue button turns on, or stays off with a one-line
  reason. Optional steps say so and are left out of the count.
- **Times** are relative ("2 minutes ago") with the full time on hover.
- **Collections** shows the same results as a poster gallery or a compact
  table. Title search, library, kind and sort apply to both managed titles
  and those made in Plex. The three kind counts include both groups and
  follow the other filters. Filters can narrow by source or by auto-add
  status for managed collections. Clear filters keeps the view and sort order.
  The table's Title and Items headers change the same order as Sort by.
- **Browse media** opens a library from the Collections header. In a library,
  keep “Not in a collection” beside Filters. Collection status, decade and
  genre combine with the title search. Each choice can be cleared on its own.
- **Review** keeps an open proposal when it matches the chosen library and
  tab. Changing either filter closes a proposal it excludes. Side by side,
  with nothing open, the first proposal in the tab opens, replacing /review
  in history; a phone shows the queue first. After a decision, the result
  stays visible even if its row moves to another tab.
- **Live state** comes from the event stream. A running job shows its
  progress where its result will appear.
- **The public demo** adds a coral line above the top bar (a pretend Plex
  server, when it starts afresh, Get Mithrandir). Visitors never see sign-in.
  A change it keeps the same for everyone (a delete, a setting, Sign out,
  Open in Plex, a question it has no answer for) opens one "You're in the
  demo" pop-up instead of the page's own error. Chat offers every demo
  question as a suggestion. Each scripted follow-up opens in a new chat.
  Individual posters on the welcome screen open their movie or show page.

## Words

- Plain, short and in the person's terms: movies, collections, playlists,
  libraries. Not items, outputs, runs or jobs. US English: movies (never
  films), color, organize, license, canceled.
- A TV library says shows where a movie library says movies, and network
  where it says studio. Take the words from the library's media type
  (`web/src/lib/library/nouns.ts`, and `internal/media` for the server);
  mixed counts name each ("38 movies and 10 shows"). Where the type is
  unknown or mixed, say "movies and shows" in a sentence and "titles" in a
  label or count.
- Say what will happen in Plex before it happens, and name the thing ("This
  adds 3 movies to the collection _Kung Fu_ in Plex").
- Errors say what went wrong and what to do, in one sentence. The host's raw
  error goes to the server log, not the page.
- Destructive actions ask once, naming what goes and what stays ("Its movies
  stay in the library").

## Components

Shared building blocks live in `web/src/lib/components`: `ui` for primitives
(`Button`, `Input`, `Dropdown`, `Field`, `Badge`, `Card`, `List`, `Progress`,
`Switch`, `Dialog`, `InlineEdit`, toasts), `poster` for `Poster`,
`PosterStack` and `PosterGrid`, `shell` for the frame and brand, and a folder
per area for the rest. Read the component before adding a new one.

**Buttons** show the hand cursor, from a base rule in `app.css` (Tailwind 4
leaves them with the arrow). An icon button that deletes turns `danger` on
`danger-soft` under the pointer.

**Dropdowns** are all `ui/Dropdown` (bits-ui Select), never a native
`<select>`, so every list looks like the app's menus: a surface panel with a
border and shadow, rows that highlight in `raised`, a coral tick on the
current choice, an optional quiet word beside a label (Default) and second
line, and an optional quiet footer note. Its button comes in three looks:
`field` in forms and filters, `pill` for the library in the chat box,
and `quiet` text such as the chat model under the chat box.

**Charts** are plain SVG in `usage/BarChart.svelte`, with no chart library:
columns over time, stacked by series, at most four series plus "Other"
(`foldSeries`), a legend from two series, a tooltip on hover, and the same
numbers in a "Show as a table" view under each chart.

## Rules for UI code

- A page is a `PageHeader` plus components. No styling decisions in page
  logic; a new look is a new variant or component.
- Use token utilities, never raw palette colours.
- Keep props narrow: a few named props and snippets, not option bags.
- Live state comes from the SSE stream, not intervals. No `$effect` as
  `onMount`.
- Give everything an accessible name, so tests find elements by role, not by
  class or test id.
- Every component gets a Vitest test beside it, and every new page joins the
  browser journey (`web/e2e/journey.spec.ts`), which also runs at 390px.
- Do not reuse the proof of concept's UI patterns. Experiment freely; keep the
  code easy to change, because the UI is iterated on a lot.
