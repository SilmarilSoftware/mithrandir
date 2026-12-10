# UI foundation

The web app is being rebuilt page by page on this foundation. Expect the look
to change often: keep pages thin, put shared look in the places below, and
change it there.

## Tokens

All colors, radii and fonts live in `web/src/app.css`, as CSS variables on
`:root`. Tailwind's `@theme inline` turns them into utilities, so a component
writes `bg-surface text-muted-fg`, never `bg-white text-neutral-500`. There
are two palettes from `docs/specs/ui-redesign.md`: Twilight (dark) on `:root`
and Linen (light) on `:root[data-theme='light']`, which sets only colors. A
new color token needs a value in both. `src/app.css.test.ts` checks the
values and the contrast pairs below in both themes, so change both together.

The theme is chosen in the account menu (System, Light, Dark) and kept in
local storage. `static/theme.js`, loaded by `app.html` before anything else,
sets `<html data-theme>` before the first paint so a light page never flashes
dark; `web/src/lib/shell/theme.svelte.ts` changes it and, on System, follows
the device while the app is open. Without either script the app is dark.

| Token                     | Use                                                                                   |
| ------------------------- | ------------------------------------------------------------------------------------- |
| `bg`, `fg`                | Page background and body text                                                         |
| `surface`                 | Cards, lists, dialogs, the composer, menus                                            |
| `raised`                  | The current navigation item, pressed filters, secondary buttons, panels inside a card |
| `muted`                   | Same as `raised`; kept for quiet fills (hover, secondary buttons)                     |
| `muted-fg`                | Secondary text (4.5:1 on `bg`, `surface` and `raised`)                                |
| `border`                  | Every border (the default border color)                                               |
| `accent`, `accent-fg`     | Coral: the primary action, badges, the logo mark, and text on it                      |
| `primary`, `primary-fg`   | Same as `accent`, `accent-fg`; `Button`'s primary variant uses them                   |
| `success`, `success-soft` | Good outcomes (connected, applied, all good)                                          |
| `danger`, `danger-soft`   | Errors and destructive actions (4.5:1 on `surface`)                                   |
| `ring`                    | Focus outlines (coral)                                                                |

Type: Inter (`font-sans`, 400 to 600) for body text and Inter Tight
(`font-display`, 600 and 700) for headings; `h1` to `h4` use it by default.
Both come from `@fontsource-variable` packages and are bundled into the build,
never fetched from Google, because the app is self-hosted.

Radius: `rounded-full` (pills: navigation, filters, chips, badges),
`rounded-md` (controls, 12px, `--radius-control`), `rounded-lg` (cards, lists,
dialogs, 18px, `--radius-card`), `rounded-sm` (8px, small inner pieces).
Spacing and type sizes use Tailwind's default scale.

## Brand

The mark is a carved rune and the mascot is a one-colour wizard silhouette,
both from the project's brand kit. `Rune` and `Wizard` in
`web/src/lib/components/shell` draw them inline in `currentColor`, so a
text class colours them in either theme. The rune sits by the name in the top
bar (accent) and on the signed-out pages; the wizard heads the signed-out
pages. The name is set in lowercase next to the rune. The wizard is for big
places only; below about 48px it turns to mush, so small places use the rune.

`web/static/brand` holds the browser and home-screen icons, a twilight rune on
a linen tile in both themes: `favicon.svg`, `favicon.ico` (16, 32, 48),
`apple-touch-icon.png` (180) and `app-192.png` and `app-512.png`, listed in
`manifest.json`. `app.html` links them, and `src/brand.test.ts` checks that
every linked file ships.

## Components

Base components are source-owned in `web/src/lib/components/ui`, in the
shadcn-svelte style: plain Svelte files we edit freely, `tailwind-variants` for
variants, `cn()` from `$lib/utils` to merge classes, and bits-ui only where
behaviour is hard (the dialog's focus trap and Escape handling).

| Component            | Props                                                                                                                                                                      |
| -------------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `Button`             | `variant` (primary, secondary, outline, ghost, danger), `size` (sm, md, icon), any button attribute                                                                        |
| `Input`              | bindable `value`, any input attribute                                                                                                                                      |
| `Select`             | bindable `value`, `<option>` children, any select attribute                                                                                                                |
| `Field`              | `label` (wraps and names the control), `hint`                                                                                                                              |
| `Badge`              | `tone` (neutral, accent, success, danger)                                                                                                                                  |
| `Card`               | `title`, `description`, `footer` snippet                                                                                                                                   |
| `List`, `ListItem`   | `label` (the row's accessible name), `actions` snippet                                                                                                                     |
| `Progress`           | `label`, `value`, `max` (a named progress bar)                                                                                                                             |
| `Switch`             | `checked`, `label` (its accessible name), `disabled`, `onchange(checked)`; an on/off button with the switch role                                                           |
| `Dialog`             | bindable `open`, `title`, `description`, `footer` snippet; closes with its X button, Escape or a click outside                                                             |
| `InlineEdit`         | `label`, `value`, `onsave` (returns false when refused), `required`, `maxlength`, `placeholder`; text that edits in place: Enter or leaving saves a change, Escape reverts |
| `Toaster`, `toast()` | `toast(message, tone)` from `toast.svelte.ts`; the app layout renders one `Toaster`                                                                                        |

Posters and times live in `web/src/lib/components/poster`, shared by every
page:

| Component      | Props                                                                                                                                                                                                                                |
| -------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ |
| `Poster`       | `itemId`, `title`, `sizes`; the image comes from Mithrandir's poster route, with a title-initials tile until it loads or if it fails                                                                                                 |
| `PosterStack`  | `items` (`id`, `title`), `max` (default 4), `total` (the group's size when `items` is only its first few), `size` (`sm` for list rows, `md`, `lg` for a collection card's cover, `xl` for a collection page's hero); an overlapping fan of posters, always as wide as `max` posters so the text beside it lines up; it shows no count (put "N films" in the text beside it) and is named for screen readers by its titles and "and N more" |
| `PosterGrid`   | `items` (`id`, `title`, `year`, `directors`), `label`, `href` (a link per film), `badge` snippet (laid over the poster), `extra` snippet (a button per film under it)                                                                |
| `RelativeTime` | `at`, `now` (the clock, injected in tests); "2 minutes ago" with the full time on hover                                                                                                                                              |

`relativeTime(at, now)` and `fullTime(at)` in `web/src/lib/time.ts` are the
plain functions behind `RelativeTime`, for text that is not a `<time>` element.

The shell lives in `web/src/lib/components/shell`: `AppShell` (the top bar
with the logo, the main places and an `actions` snippet; on phones the places
move to a bottom tab bar, except a link marked `desktopOnly` (Settings), and a
link's `badge` count shows on both, and its `also` paths keep it current
(Collections on a library's pages; while the next page loads, its `loading`
bar slides along the bottom of the top bar, after a moment so quick pages
never flash it); there is no library picker in the top bar;
the places and their order come from `mainPlaces` in
`web/src/lib/shell/routes.ts`), `AccountMenu` (the
signed-in name with the theme switch, Settings and Sign out), `PageHeader` (title, description,
actions), `BackLink` (a link to the parent page), and `EmptyState`,
`LoadingState` and `ErrorState` for the three states every data page has.
There is no footer; the server version is on Settings › About.

The top bar's state lives in `web/src/lib/shell/nav.svelte.ts`: the review
count, which the app layout refreshes after every navigation. The same file
keeps the library this browser used last (`storedLibrary`, `rememberLibrary`,
in local storage), the default for the ask box and chat composer pickers
(`defaultLibrary`), and `offeredLibraries` (the enabled libraries, or all
when none is on). The Collections tab's Browse films section is
`LibraryList` in `web/src/lib/components/library`, one card per library. Where each
place lives, the settings menu, and where a pre-redesign route now goes are
plain data and functions in `web/src/lib/shell/routes.ts`; an old route's
`+page.ts` only calls `legacyPath`.

How a library is named lives in `web/src/lib/library/names.ts`:
`libraryNames` gives each library its title, or "Movies · JVision" when the
libraries come from two or more servers, and `byServer` groups them by
server. Use them wherever a library is named, so two servers' "Movies" never
look the same. `LibraryPicker` in `web/src/lib/components/ui` is every
library dropdown (the ask box, the chat composer, and the Review filter with
its `all` option): with several servers it groups its options under each
server and draws the picked library's full name over the native select. Settings pages share
`routes/(app)/settings/+layout.svelte` (the left menu) and its load, which
sends a member away from admin pages. AI models is `ModelAdmin` in
`web/src/lib/components/models`: a `JobList` (also used by setup's model
step) of one full-width `JobCard` row per job, then the providers. A row's
layout follows its own width through container queries: stacked on a phone,
the job on top with Provider and Model side by side in setup, and the job in a
left column on the wider Settings page. Job names, their one-line descriptions and
how a provider test or the index summary reads as a job's health are plain
data and functions in `settings.svelte.ts`.

Managed collections and playlists live in `web/src/lib/components/outputs`.
The Collections tab (`/collections`) is `CollectionGrid` (library chips as
`FilterChips` links to `?library=`, hidden with one library; a Collections /
Playlists / All switch; a title search; the count line; an empty state that
points at Review and Chat) of `CollectionCard`s (a cover with a large
`PosterStack`, the title, "Collection · 13 films", the library when showing
all, and an "Auto-add on" badge). The filters, the count line and a card's
line are plain functions in `web/src/lib/outputs/collections.ts`; the page
only loads. Below the grid, `OutputAdopt` ("Made in Plex", hidden when empty)
shows the collections and the user's own playlists made in Plex that
Mithrandir does not manage, in any library, as compact cards each with an
Adopt button that records it in its library and reloads the page.

`OutputView` on `/collections/{outputId}` stacks three pieces, each its own
component so the page is easy to rearrange. `OutputHero` comes first: a fan of
four posters (`PosterStack` at `xl`), "Collection · Movies", the title, and
"13 films · added to Plex 2 days ago · in step with Plex", the last words
`driftNote`'s short phrase coloured by its tone, with the full sentence as a
tooltip. Its actions are Open in Plex, `OutputChat` (Chat about it: a new chat
in the library seeded with the first film, or Chat on the library when there
are no films) and `OutputMore`, a small menu holding Re-sync and Delete. A
collection's `OutputAutoApply` switch ("Add new films that fit") is a row under
them. On a phone the posters sit above the text. `OutputDrift` ("Compared with
Plex") follows only when Plex changed or lost it, with the full sentence and
what Plex gained or lost. Then `OutputFilms`: "Films", the count and Add or
remove films, which reuses Review's `ItemGrid` and `ItemSearch` on a local
draft; Save to Plex sends the whole list and follows the `output.update` job
over the event stream. `OutputResync` and `OutputDelete` keep their jobs; in
the hero they run in `menu` mode, with no button of their own, started from
the More menu through `bind:this`, and they show progress or a failure under
the actions. Re-sync queues `output.resync`, follows the job and reloads the
page once Plex matches the recorded films. Delete opens a confirmation naming
the output and saying its films stay, then follows the
`output.delete` job and goes back to Collections once it succeeds. Labels and the
drift wording are plain data and functions in `web/src/lib/outputs/drift.ts`.

`AuthLayout` frames the signed-out pages (`/signin`, which also sets Mithrandir up, and `/invite`): the
name, one narrow column and a footer. The sign-in flow's own pieces live in
`web/src/lib/components/signin`, with its wording in `copy.ts`.

First-time setup (`/welcome`) lives in `web/src/lib/components/onboarding`:
`SetupStep` is one collapsible step, and each step's content is its own
component. Which steps exist and whether each is done is a plain function in
`web/src/lib/onboarding/steps.ts`; the page's live state (servers, syncs,
model settings, and each library's status from `GET /api/v1/home`) is the
`SetupFlow` class next to it. To add a step, add it to `setupSteps` and give
it a content component. The steps are: connect a server; pick the libraries
to organise (admins, `LibraryStep`, the same `LibrarySwitches` as Settings ›
Libraries); choose an AI model (admins); the optional adopt step
(`AdoptStep`), before First look so what the user already made in Plex is
managed before a first auto-categorize run; First look (`FirstLookStep`),
which follows each library's sync and search index in one row per library,
grouped under a server heading ("Your server" or "Shared with you", owned
servers first) only when more than one server is connected. An admin ticks
the libraries to get collection suggestions for (all start unticked; a
shared server's library shows a lock, since only its owner can add
collections), and the step's own button reads "Continue" or, with any
ticked, "Suggest collections and continue", with the total cost beside it.
The rows, groups and footer are worded by `lookGroups`, `lookRow`,
`costText` and `lookFooter` in `firstlook.ts`.

Home (`/`) lives in `web/src/lib/components/home`: `Home` holds the page's
state (the home summary from `GET /api/v1/home`, kept current by the job
stream, plus the staged proposals of every library and a row of their
posters), `AskBox` starts a new chat with the question already sent,
`ProposalCard` is a staged proposal with Approve and Look closer, and
`LibraryTable` is "Your libraries": a `ServerRows` group per server (its
header with Sync now, one bar for the server's sync, then a `LibraryRow` per
library that is on, the columns shared through the `libraries-grid` class)
and `OffLibraries`, the folded list of libraries that are off with their
switches. The words on the page (greeting, server and job lines) and which
job belongs to the server and which to a library (`serverGroups`,
`libraryJobs`) are plain functions in `web/src/lib/home/home.ts`.

The library and film pages live in `web/src/lib/components/library`:
`ItemList` (search, `FilterChips` and the poster grid, a page at a time),
`LibraryStatus` (the quiet line under it, following index jobs) and `Film`
(the film page, with `ItemFacts`). The query in a library page's URL, its
links and its chips are plain functions in `web/src/lib/library/browse.ts`;
`status.ts` next to it words the index state.

Review (`/review`) lives in `web/src/lib/components/proposals`, with its state
in `web/src/lib/proposals`. `routes/(app)/review/+layout.svelte` holds the two
panes: `ProposalQueue` (the tabs and rows of a `ReviewQueue`) on the left and
the page on the right, which for `/review/{id}` is `ProposalView` (header with
`InlineEdit`, the why box from `whyLines` in `why.ts`, `ItemGrid` with the
"Add a film" dialog, and `ReviewBar`, the sticky decision bar that drives
`ApplyTracker`). Which tab a state belongs to, and how a type or source reads,
are plain data in `states.ts`. `ProposalView`'s `onchange` reaches the queue
through the layout's `review:changed` context, so a row follows every edit
without a reload. On a wide screen the queue pane is sticky and one viewport
tall, and only `ProposalQueue`'s list scrolls; it scrolls the open row into
view.

The chat workspace (`/chat` for a new chat, `/chat/{id}` for an open one)
lives in `web/src/lib/components/chat`: `ChatWorkspace` holds the page's state
and its one event stream, `ConversationList`, `MessageView` and `IndexNotice`
draw it, `turn.ts` folds `chat` events into the running turn as a plain
function, and `conversations.ts` groups the list into Today and Earlier and
writes the header's "Movies · 21 films". Both addresses are one route,
`chat/[[id]]`, so moving between conversations keeps the page and its stream
mounted; the URL decides which conversation is open.

Messages sit in a centred column with the composer pinned to the bottom of
the screen (above the tab bar on a phone). `turns.ts` splits saved messages
into turns, one per user message, and `steps.ts` words each tool call
("Looked through Movies for comedy films before 1930 · 7 films") from its
saved arguments and result, or from the stream's short forms while a turn
runs. `StepsLine` shows a turn's calls as that one quiet line, which opens to
every call when there are several; tool names never show. Admins get "Debug
this turn" on the answer. `DraftCard` shows a draft with its posters, Send to
review (stages it) and Edit (stages it and opens it in Review, where it is
edited). On a phone the conversation list moves into a `Sheet` (a drawer from
the left) opened from the chat header. Enter sends, Shift+Enter breaks the
line, and Enter during input-method composition does neither.

## Phones

Every page works at 390px wide: nothing scrolls sideways, the places are a
bottom tab bar, Settings is in the account menu, and chat's conversation list
is a drawer. Rows of chips (library filters, the settings menu) scroll inside
themselves instead of widening the page. A `ListItem`'s actions wrap under
its text when both do not fit, and a `Badge` never breaks across lines.

`web/e2e/journey.spec.ts` holds this: Playwright's `phone` project runs the
whole journey (setup with the library pick, Home, a chat that drafts a
collection, Send to review, Add to Plex, Settings) at 390px against its own
fresh demo server, and checks each page fits. Its check compares the page's
scroll width with the layout viewport (`clientWidth`), because a phone zooms
out to fit a page that is too wide and `innerWidth` grows with it. The
desktop tests stay in the `chromium` project; helpers both share (the setup
link, fake Plex, signing in) are in `web/e2e/demo.ts`. A new page joins the
journey, or at least its Settings loop, so it is checked too.

## Conventions

- A page is a `PageHeader` plus components. No styling decisions in page
  logic; if a page needs a new look, add a variant or a component.
- Keep props narrow: a few named props and snippets, not option bags.
- Use accessible names (`aria-label`, roles) so tests and Playwright find
  elements by role, not by class or test id.
- Every component gets a Vitest test next to it.
- Do not reuse the proof of concept's UI patterns.
