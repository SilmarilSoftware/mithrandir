# UI foundation

The web app is being rebuilt page by page on this foundation. Expect the look
to change often: keep pages thin, put shared look in the places below, and
change it there.

## Tokens

All colors, radii and the font live in `web/src/app.css`, as CSS variables on
`:root` with a dark set under `prefers-color-scheme: dark`. Tailwind's
`@theme inline` turns them into utilities, so a component writes
`bg-surface text-muted-fg`, never `bg-white text-neutral-500`.

| Token | Use |
| --- | --- |
| `bg`, `fg` | Page background and body text |
| `surface` | Cards, lists, dialogs, the navigation |
| `muted`, `muted-fg` | Quiet fills (hover, secondary buttons) and secondary text |
| `border` | Every border (the default border color) |
| `primary`, `primary-fg` | The main action and text on it |
| `accent`, `accent-fg` | Highlights such as the current navigation link |
| `success`, `success-soft` | Good outcomes (connected, applied) |
| `danger`, `danger-soft` | Errors and destructive actions |
| `ring` | Focus outlines |

Radius: `rounded-sm` (badges), `rounded-md` (controls), `rounded-lg` (cards,
lists, dialogs). Spacing and type use Tailwind's default scale.

## Components

Base components are source-owned in `web/src/lib/components/ui`, in the
shadcn-svelte style: plain Svelte files we edit freely, `tailwind-variants` for
variants, `cn()` from `$lib/utils` to merge classes, and bits-ui only where
behaviour is hard (the dialog's focus trap and Escape handling).

| Component | Props |
| --- | --- |
| `Button` | `variant` (primary, secondary, outline, ghost, danger), `size` (sm, md, icon), any button attribute |
| `Input` | bindable `value`, any input attribute |
| `Select` | bindable `value`, `<option>` children, any select attribute |
| `Field` | `label` (wraps and names the control), `hint` |
| `Badge` | `tone` (neutral, accent, success, danger) |
| `Card` | `title`, `description`, `footer` snippet |
| `List`, `ListItem` | `label` (the row's accessible name), `actions` snippet |
| `Progress` | `label`, `value`, `max` (a named progress bar) |
| `Dialog` | bindable `open`, `title`, `description`, `footer` snippet; closes with its X button, Escape or a click outside |
| `Toaster`, `toast()` | `toast(message, tone)` from `toast.svelte.ts`; the app layout renders one `Toaster` |

The shell lives in `web/src/lib/components/shell`: `AppShell` (navigation,
account area, content, footer; a sidebar on desktop and a Menu button on
phones), `PageHeader` (title, description, actions), `BackLink` (a link to the
parent page), and `EmptyState`,
`LoadingState` and `ErrorState` for the three states every data page has.
`AuthLayout` frames the signed-out pages (`/signin`, `/setup`, `/invite`): the
name, one narrow column and a footer. The sign-in flow's own pieces live in
`web/src/lib/components/signin`, with its wording in `copy.ts`.

First-time setup (`/welcome`) lives in `web/src/lib/components/onboarding`:
`SetupStep` is one collapsible step, and each step's content is its own
component. Which steps exist and whether each is done is a plain function in
`web/src/lib/onboarding/steps.ts`; the page's live state (servers, syncs,
model settings) is the `SetupFlow` class next to it. To add a step, add it to
`setupSteps` and give it a content component.

The chat workspace (`/libraries/{id}/chat`) lives in
`web/src/lib/components/chat`: `ChatWorkspace` holds the page's state and its
one event stream, `ConversationList`, `MessageView` and `IndexNotice` draw it,
and `turn.ts` folds `chat` events into the running turn as a plain function.

## Conventions

- A page is a `PageHeader` plus components. No styling decisions in page
  logic; if a page needs a new look, add a variant or a component.
- Keep props narrow: a few named props and snippets, not option bags.
- Use accessible names (`aria-label`, roles) so tests and Playwright find
  elements by role, not by class or test id.
- Every component gets a Vitest test next to it.
- Do not reuse the proof of concept's UI patterns.
