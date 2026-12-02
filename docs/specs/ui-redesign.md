# UI redesign (milestone 5)

Status: **Approved direction** by Mike on 2026-11-26. He picked the
"Screening room" direction in the "Velvet" palette and asked to commit to it
as milestone 5. On 2026-11-27 he swapped Velvet for the lighter "Twilight"
palette (see Visual system). Playlists and managed outputs move to milestone 6.

Mockups: the Mithrandir style directions canvas
(https://claude.ai/artifact/F7sZFJVMPGjwtuHPvmt9ip), page "A · Screening
room". It holds Home, Library, Chat, Review, Settings (AI models), first-time
setup, and phone Home and Chat. The other pages (Archive, Console, Palettes)
are the options that were not picked, kept for reference.

## Why

After milestone 4 the app worked but read like an admin console for its own
plumbing. An audit of every page in demo mode (2026-11-26) found:

1. Navigation by system object. Libraries, Review, Servers, Users and Models
   sat side by side, so setup pages got the same weight as daily ones.
2. Chat, the main feature, was three clicks deep: Libraries, a library, then a
   Chat button.
3. Almost no posters. The library was a text list and the film page two lines
   of metadata.
4. The library page opened with explainer cards (semantic index, token counts)
   before any film.
5. Chat showed internals: raw tool names in monospace, a Debug link inside the
   user's own message, a composer that was not pinned to the bottom, and on a
   phone the conversation list stacked above the chat.
6. A proposal never said why it was suggested, and edit, approve and apply
   were three separate steps.
7. Small things: raw locale timestamps ("11/26/2026, 5:59:12 PM"), a stray
   "Server dev" footer on every page, and an admin could disable or remove
   their own account.

## What Mike asked for

- Chat is THE main feature: the ask box sits front and centre on Home.
- Auto-categorization is also important: Home says where proposals came from
  and offers to look for more groups.
- Chat needs a way to pick the library it talks to.
- Home shows the status of each library with quick actions (auto-categorize,
  sync, ask, browse).
- The overlapping mini-poster stack is the preview for any group of films.
- The colours must not copy Plex (gold on charcoal).

## Visual system

Two themes: Twilight (dark) and Linen (light). Each person picks System,
Light or Dark in the account menu; the choice is remembered per browser, and
System (the default) follows the device's light or dark setting. Mike asked
for the light theme and the switch on 2026-11-27 and picked Linen from four
options.

The dark palette is Twilight. Mike first picked Velvet (`bg` `#150E17`, `surface`
`#1F1622`, `accent` `#FF7D6B`) and on 2026-11-27, after using the built
screens, found it too dark and switched to Twilight: the same plum and coral
family, a few steps lighter.

| Token | Twilight value | Use |
| --- | --- | --- |
| `bg` | `#3A3140` | Page background |
| `surface` | `#463C4D` | Cards, composer, menus |
| `raised` | `#54495B` | Current nav item, secondary buttons, user chat bubble |
| `border` | `#665A6B` | Every border |
| `fg` | `#FBF6FA` | Body text |
| `muted-fg` | `#D4C8D2` | Secondary text (meets 4.5:1 on `bg`, `surface` and `raised`) |
| `accent` | `#FF9585` | Primary action, badges, the logo mark |
| `accent-fg` | `#2A0A05` | Text on `accent` |
| `success` | `#8FE3B9` | "All good" and done states |
| `danger` | `#FF8C96` | Errors, destructive actions (passes 4.5:1 on `surface`) |

Linen, the light palette, is a warm cream. Its coral is deeper and carries
white text, so coral text and buttons stay readable on a light page.

| Token | Linen value |
| --- | --- |
| `bg` | `#F4EEE6` |
| `surface` | `#FFFCF7` |
| `raised` | `#E9E0D4` |
| `border` | `#D8CBBA` |
| `fg` | `#2B2126` |
| `muted-fg` | `#675A5C` |
| `accent` | `#C0402C` |
| `accent-fg` | `#FFFFFF` |
| `success` | `#1A6E44` |
| `danger` | `#B3283A` |

- Type: Inter Tight (600 and 700) for headings, Inter (400 to 600) for body.
  Both are bundled with the app (for example through `@fontsource`), never
  loaded from Google at runtime, because the app is self-hosted.
- Radius: pills (999px) for navigation and chips, 10 to 12px for controls,
  16 to 20px for cards.
- Posters carry the colour. The placeholder tile (title initials) stays for a
  poster that has not loaded.
- The existing token names in `web/src/app.css` stay where they fit, so
  components keep writing `bg-surface text-muted-fg`. `raised` is new.

## Information architecture

| Place | Route | Who |
| --- | --- | --- |
| Home | `/` | Everyone |
| Library | `/libraries` (the list, or straight to the only library), `/libraries/{id}` and items under it as today | Everyone |
| Chat | `/chat` and `/chat/{conversationId}` | Everyone |
| Review | `/review` and `/review/{proposalId}` | Admins (owners); shared users see their own once playlists land in M6 |
| Settings | `/settings/servers`, `/settings/libraries`, `/settings/models`, `/settings/people`, `/settings/debug`, `/settings/about` | Servers for everyone; the rest admins only |
| First-time setup | `/welcome` | As today |

- Top bar: logo, then Home, Chat, Review (with a count of staged
  proposals), Library and Settings (a tab like the others since M7, which
  removed the gear button), then the account menu, which also links to
  Settings. There is no
  library picker in the top bar (M7 removed the switcher): pages that need a
  library offer their own, and the ask box and chat composer open on the
  library this browser used last.
- Phone: the top bar keeps the logo; Home, Chat, Review and Library move to a
  bottom tab bar of four tabs. Settings is in the account menu.
- Old routes (`/libraries/{id}/chat`, `/proposals…`,
  `/servers`, `/admin/…`) redirect to their new place so bookmarks keep
  working.
- The server version moves from the footer to Settings › About.

## Screens

**Home.** Home is about every library. A
greeting and the ask box ("Ask about [Movies ▾]: a mood, a theme, a
person…", the library a dropdown inside the box, just the name when there is
one library) with a few suggestion chips; sending opens a new chat in the
picked library with that message. "Waiting for you": the six newest staged
proposals from all libraries as cards with a poster stack, the library, a
one-line reason, Approve and Look closer; above them how many wait and where
("12 proposals waiting across 2 libraries") and a link to Review. "Your libraries": one card
per library with an overall badge (all good, working, problem), synced time,
how many films are ready for chat, when auto-categorize last ran, and quick
actions Auto-categorize, Sync now, Ask about it and Browse. A running job
shows its progress on the card. A library that is not turned on shows as a
dashed card with Turn on. Home has no row of posters (removed in M7: it gave
nothing to act on).

**Libraries.** The Library tab lists the libraries, one row each with its
title, film count, server and last sync; with one library it opens that
library instead.

**Library.** Title, count and server; a search box; filter chips (All films,
Collections, decades and genres present in the library, Not in a
collection); a poster grid with title, year and director under each poster
and an "In a proposal" badge on films that are in a staged proposal; one quiet
status line at the bottom with a link to Settings › Libraries. The semantic
index and categorize cards leave this page (their state lives on the Home
library card and in Settings).

**Film.** A large poster beside the title, year, directors, genres and any
proposals or collections it is in.

**Chat.** Conversations on the left across all libraries, each with its
library under its title, grouped by Today and Earlier, with New chat on top.
The open chat has a header with its title and library ("Movies · 21 films").
Messages are centred with the composer pinned to the bottom. The composer has
a library picker, opening on the library used last; a chat belongs to one
library and picking another starts a new chat. Tool calls collapse into one quiet line per turn ("Looked through
Movies for comedies before 1930 · 7 films"); admins get a "Debug this turn"
link on the assistant's message, never inside the user's bubble. A draft is
a card with its posters, Edit and Send to review. On a phone the conversation
list is a drawer opened from the header.

**Review.** A two-pane page: the queue of every library on the left (tabs
Waiting, In Plex, Rejected; each row with a poster stack, title, source and
count, and its library while the "All libraries" filter shows; the filter
appears with two or more libraries), the open
proposal on the right. The proposal shows its kind and source, the title and
description edited in place, a "Why Mithrandir suggested this" box, the films
as posters with a remove button each and an "Add a film" tile, and a sticky
bar with Reject, Approve for later and **Add to Plex**. Add to Plex approves
and applies in one step after one confirmation, and follows the apply job as
the current page does. "Nothing changes in Plex until you add it" stays
visible.

**Settings.** A left menu (Plex servers, Libraries, AI models, People, Debug,
About). AI models leads with one full-width row per job (Chat, Auto-categorize,
Search index), Provider and Model side by side, showing the chosen model and whether it works, then the providers.
Libraries lists every library on the connected servers with an on/off switch.
People lists users and invitations; an admin cannot disable or remove
themselves.

**First-time setup.** The same checklist with a new step 2, "Pick the
libraries to organise", between connecting a server and choosing a model. The
last step, "First look", follows sync, indexing and the first categorize run.

**Everywhere.** Times are relative ("2 minutes ago", full time on hover).
Every page works at 390px wide.

## New behaviour behind the screens

1. **Library selection.** A library has an enabled flag, on for libraries
   that already have films when this ships (so existing installs keep
   working). Sync, indexing and auto-categorize run only for enabled
   libraries: a sync still records a library that is off, so it can be
   listed, but does not read its films, and a library turned off keeps what
   it had. Admins turn their libraries on and off in setup and Settings ›
   Libraries (`GET /api/v1/admin/libraries`, `PUT
   /api/v1/admin/libraries/{id}`); turning one on queues a sync of its
   server. An admin's libraries start off: a server's first sync lists
   them but reads nothing, so nothing is synced, indexed or auto-categorized
   until the admin picks them in setup's library step ("Continue with N
   libraries") or Settings › Libraries (#239). A member, who cannot turn
   libraries on (#227), gets the libraries their server's first sync finds
   turned on. A library a later sync finds starts off for everyone.
2. **Home summary.** One call returns, for the signed-in user, each library's
   status (enabled, film count, last sync, index progress, last categorize
   run, running jobs) and the count of staged proposals, so Home and the
   Review badge need no fan-out.
3. **Why a proposal was suggested.** Shown from what the proposal already
   holds: its type, its items, its explanation, and whether its films are in a
   Plex collection. If the candidate engine needs to save more evidence, that
   is a small follow-up in the same slice.
4. **Add to Plex in one step.** Approve then apply, from one action, with the
   same confirmation and job tracking as today.
5. **Conversations across libraries.** The chat list endpoint returns the
   user's conversations from every library, with each one's library.

## Out of scope

- Playlists, managed-output lifecycle (milestone 6).
- From the Console direction: a ⌘K command palette, multi-select in the
  library to draft a collection, and editing a chat draft in a side panel.
  Filed as backlog for Mike to place later.
- Real-time poster art beyond the existing poster route.

## Open questions

None blocking. Mike can still pick up any Console idea above into this
milestone.
