# Agent context strategy

Status: **Approved** by Mike on 2026-11-25 (issue #92, PR #118). The
recommended answer to each decision below was accepted.

Step 1 (discover) was revised later the same day, after the first run against
a real library produced 41 proposals from 84 films, most of them duplicates.
The revision and the data behind it are in "What the first real run showed".
Decision 4 was revised with it: a run judges one batch, and verdicts are
remembered (see "Batches and remembered verdicts").

This document decides how auto-categorization calls a model without putting the
library into a prompt, so it works on a small local model with a 4k to 8k
context window as well as on a cloud model. Chat uses the same budget rules in a
later milestone. The candidate engine (#93) and the categorize job (#94) follow
this document.

## Decisions

Each was accepted as recommended.

1. **The model judges and names groups; it never adds items.** In this
   milestone the model sees one group and may keep it, drop it, remove items
   from it, and name it. Finding missing members is done by the deterministic
   engine (facet queries), not by the model. *Recommended.* The alternative,
   letting the model search the catalog with tools, needs a reliable tool loop
   on small models and belongs with chat.
2. **Studio, labels and summaries.** The spec lists studio and label buckets,
   but the sync stores only title, year, genres, directors and actors today.
   *Recommended:* a small follow-up issue adds studio, Plex labels and the
   summary to the catalog sync, and #93 uses them when they exist. Until it
   lands, the engine runs without those buckets and cards carry no summary.
3. **Works on 4k, better with 6k to 8k or more.** When the provider does not report
   a context size, assume 4,096 tokens. Every group fits a 4k window, so a
   bigger window does not change which groups are found. It improves how well
   they are judged: from about 6k the cards carry a short summary, which is what lets
   the model tell a real franchise or theme from a coincidence (see "Card
   tiers"). The settings page says so. *Recommended.*
4. **Every candidate is judged; no cap per run.** The first run covers the whole
   library: discovery reads every item, and every group it finds is judged, so
   a large library means many small calls, not a large one. Progress streams over SSE and the job resumes after a restart.
   Later runs judge only new or changed groups. Cloud spend is bounded by the
   provider's monthly token cap, which already exists. *Recommended.*
   **Revised on 2026-11-25:** discovery still reads every item, but a run
   judges at most 25 groups, strongest first, and the next run judges the
   next 25. See "Batches and remembered verdicts".
5. **No embeddings in this milestone.** Discovery is plain SQL over facets and
   titles, which already reads the whole library. Embeddings arrive with the
   semantic index and chat. *Recommended.*

## The pipeline

```
catalog (SQLite)
  -> 1. discover   deterministic, no model     -> candidate groups with evidence
  -> 2. rank/fit   deterministic               -> groups in order, each fitted to the budget
  -> 3. judge      one model call per group    -> keep/drop, members, title
  -> 4. validate   deterministic               -> valid results only, saved as they arrive
  -> 5. stage      one transaction             -> each collection once, in one `auto` proposal run
```

Steps 1, 2 and 4 are plain functions over data with table-driven tests. Only
step 3 talks to a model, and each call carries one group.

### 1. Discover (no model)

Revised on 2026-11-25 after the first run against a real library (see "What
the first real run showed"). The model keeps nearly every group that shares a
real trait, so the engine decides what is proposed, and it finds few groups on
purpose.

The engine reads the library from SQLite and builds groups from these sources,
each with an evidence record that says why the group exists:

| Source | Group | Proposal type |
| --- | --- | --- |
| Series by title | titles that start the same way: "Batman" with "Batman Returns", "Iron Man" with "Iron Man 2" but not "Iron Monkey" | `series` |
| Director | items sharing a director | `director` |
| Studio | items sharing a studio | `studio` |
| Plex label | items sharing a label the user set | `label` |

Actor, genre and decade groups are not made for auto-categorization. Chat
makes them when the user asks for one.

Rules:

- **Size.** A series or label group has 2 to 30 items. A director or studio
  group needs 3, and in a large library one item in 200 (5 in a library of
  1,000). A bucket over 30 is too broad to be one collection, such as a major
  studio, and is left out rather than cut into parts.
- **Series.** Titles that start with the same word are one series when that
  word is the whole root of one of them. Otherwise the second word splits
  them. A word shared later in the title ("Castle in the Sky", "Howl's Moving
  Castle") is not a series, and neither is a film with its remake. A root is
  the title without its subtitle, sequel number or a closing "the Movie", so
  "Inuyasha the Movie 2: …" has the root "inuyasha".
- **One series per franchise.** A series under a longer name joins the one
  it is named for: the two "Neon Genesis Evangelion: …" films join
  "Evangelion: 1.0" and its sequels, because the last word of their root is
  the whole root of that series. Both sides must be a series by themselves:
  "The Lego Batman Movie" does not join Batman, and "Rebel Moon" does not
  join "Moon".
- **Never propose what exists.** Existing Plex collections are not
  candidates. A group with at least 80% of the same items as a Plex
  collection, a proposal in any state or a managed output is skipped,
  whatever its type.
- **One home per series.** A series has a home, judged by films, when the
  Plex collection that holds the most of it holds at least 80% of it (the
  Hobbit films in a Middle-earth collection), more than half of it while at
  least 80% of the collection's own films are in title series (three of four
  Lord of the Rings films in "Middle Earth", beside the Hobbit), or at least
  half of it while named for the same thing (two of three Jurassic World
  films in "Jurassic Park"). A series two thirds inside a mixed
  "Favourites" has no home and is still proposed. A series with a home is
  never proposed as a second collection. When Mithrandir manages the home
  (adopted, or made from a proposal) and it lacks films of the series, those
  films become an **addition** group: its prompt describes the collection
  (title, size, up to five of its films, the series' own first) and asks
  which of the films belong in it, answered as `keep`, `members` (at least
  one) and `reason`. A kept addition stages, in the same `auto` run, as a
  proposal to add those films to that managed collection, titled "Add
  <film> to <collection>" or "Add N films to <collection>", leaving out
  films a proposal already waits to add there. An addition is not shown by
  chat's `suggest_candidates`, which proposes new collections; chat adds to
  a collection with `draft_addition`. A home Mithrandir does not manage
  covers the series and nothing is proposed.
- **A different way to browse stays.** A director, studio or label group
  inside a Plex collection is kept: a director's films inside a studio
  collection. The exception is a director or studio whose titles share a
  word: that is one franchise, and its series or its collection covers it.
  The same holds when at least 80% of the films are in two series: a studio
  whose four films here are two Evangelion films and two Gurren Lagann films
  is those two series again. A director with films in three series, or with
  enough films outside any, keeps their group.
- **Overlap.** In score order, a group is dropped when at least 80% of its
  items are in a group already kept that is a series, or that it nearly
  equals. A group is never dropped for containing a stronger, smaller one, so
  a director keeps their group when two of their films are also a series.
- Output is deterministic: sorted by evidence strength, then by a stable key.

### 2. Rank and fit

Each group gets a score from its evidence: a series scores highest, then
director and studio, then Plex label. Within a source, larger groups score
higher. Groups are judged in score order, so the strongest proposals appear
first in the progress view. Every group is fitted to the budget below before its
call.

### 3. Judge (one model call per group)

The model sees one group as compact item cards and answers with structured
output. It is never shown the rest of the library and has no tools, which also
avoids the known failure of tools plus a JSON schema on small local models.

**Item card.** One line per item, with a short alias instead of the UUID:

```
3 | Alien (1979) | Sci-Fi, Horror | dir. Ridley Scott | Sigourney Weaver, Tom Skerritt
```

- The alias is the item's position in this prompt (1 to 30). The job maps it back
  to the item ID, so the model never copies UUIDs and cannot invent a valid one.
- Fields in order of value: title, year, up to 3 genres, first director, up to 2
  lead actors, and from about 6k a summary (see "Card tiers"). No GUIDs, no ratings.
- A basic card is about 20 to 35 tokens, so 30 items is about 1,000 tokens.

**Prompt.** A fixed system prompt (the task, the list of proposal types, the
output rules), then the group's evidence in one line ("All 6 share the title
root 'alien'"), a question for the group's source, then the cards.

The question exists because the model keeps nearly every group that shares a
real trait when it is only asked whether the group makes a good collection.
Each question names what would make this kind of group a bad one:

| Source | Question |
| --- | --- |
| Series | Are they one film series or franchise? Leave out any movie that only has a similar title. |
| Director | Is this a director whose films people look for by name? |
| Studio | Is this a studio people look for by name, with a style of its own, and not only the company that paid for or released the movies? |
| Plex label | The library's owner set this label. Is it something to browse by, and not a note such as a quality or to-watch tag? |

**Answer schema.**

```json
{
  "keep": true,
  "members": [1, 2, 3, 5],
  "title": "Alien Collection",
  "type": "series",
  "reason": "The four main Alien films; Prometheus is a prequel with a different title."
}
```

`members` may only remove aliases, never add them. `keep: false` drops the group.

`type` is a check, not a choice. A proposal's type comes from the group's
source. The model says what the movies it kept have in common, and an answer
that keeps a director's group as a series has found another collection inside
the group: three films of a franchise the library already has, picked out of
five by one director. In the first real run 9 of the 11 fragments came with a
type of another kind than their source's, and the other 2 came from the
title-word source, which is gone. That answer counts as a drop. `series` and
`universe` are the same kind.

### 4. Validate (no model)

A result is staged only if all of these hold:

- Every alias in `members` was in the prompt, with no repeats, and at least 2 remain.
- `type` is one of the proposal types; `title` is 1 to 80 characters after trimming.
- `type` is the group's kind. If it is another, the answer is valid and the
  group is recorded as dropped, with no retry.
- The JSON parses against the schema (enforced by the provider when it supports
  schema output, otherwise asked for in the prompt and parsed here).

An invalid answer is retried once, with the validation error added to the
prompt. If the retry is also invalid, the group is dropped and the job records it
as skipped with the reason. Invalid output is never staged.

### 5. Save as you go, stage at the end

Results are not held in memory. Each validated result (or skip, with its reason)
is written to SQLite as soon as its call returns, in a work table keyed by the
job run and the group's stable key (a new migration in #94). This gives three
things:

- **Resume.** If the process restarts mid-run, goqite recovers the job and it
  skips every group that already has a row, so finished calls are never paid for
  twice.
- **Progress.** The progress view counts rows, so it shows "120 of 340 groups
  judged, 85 kept" without extra state.
- **All or nothing for the reviewer.** The review queue never shows a half-built
  run. When the last group is judged, one transaction creates the `auto`
  proposal run and its proposals from the work table, then deletes the rows.

**One collection, one proposal.** Discovery keeps groups apart, but the model
trims and names them, so two groups can come back as the same collection, or
as one the library has. Before the run is staged, the kept results are
consolidated by a plain function, from the strongest down:

- A result whose title names the same thing as a stronger one is not staged.
  Titles are compared without filler words and word order, so "Hayao Miyazaki
  Films" and "Films of Hayao Miyazaki" are one name. If the two have the same
  type, its items join the stronger result.
- A result whose title names a Plex collection is dropped. Applying it would
  make a second collection with that name.
- A result the library now covers, or that now sits within a stronger
  result, is dropped by the rules of step 1: a director's group cut down to
  two films of a series.

**Proposals in review take new films.** A later run is checked against what
earlier runs staged, so a collection the user is still reviewing grows
instead of being proposed a second time:

- A kept result belongs to a staged collection proposal of its kind when the
  two are named for the same thing, or share at least 80% of either's items.
  The items the proposal lacks are added to it, at the end, in the same
  transaction that stages the run. Nothing new is staged for that result.
- An item the result's group already had when it was last judged is not
  added. The model left it out then, or the user has removed it since.
- For this to happen the group has to be judged, so in step 1 a staged
  proposal of a group's kind does not cover the group while the group has an
  item the proposal lacks. The remembered verdict (below) keeps such a group
  from being judged on every run: it is judged again only when it gains an
  item.
- A proposal that was approved, applied or rejected takes nothing. Adding to
  a collection that is in Plex is a write to Plex and needs its own
  approval, a later feature.

A transport failure that survives the provider's retries fails the job with a
readable error and stages nothing; its saved rows stay, so running it again
continues where it stopped. Dropped groups do not fail the job.

### Batches and remembered verdicts

Revised on 2026-11-25. A library of 1,025 films has 136 groups after the new
discovery rules. Judging them all in one run puts about 100 proposals in the
review queue at once and is a long run on a local model.

- **A run judges one batch.** Of the groups that need a verdict, a run judges
  the 25 strongest. Running again judges the next 25. The library page says
  how many groups are left and offers the next batch. An admin can change the
  batch in Settings › Libraries ("Collections per run", 1 to 100, added
  2026-12-09); a batch is always one call per group, so its size never
  changes what one prompt holds.
- **Verdicts are remembered.** When a run stages, the key, the outcome and
  the items of each group it judged are saved in `categorize_verdicts`. A group needs a verdict when it has none, or when it has an
  item that was not in it when it was judged. So a dropped or skipped group
  is not paid for again on every sync, and a series that gains a film gets
  another look.
- **A sync does not pile up proposals.** The run a sync queues is left out
  for a library that has proposals from auto-categorization waiting for
  review. The next batch is the user's to ask for. A film that arrives for a
  proposal in review is therefore added by the next run the user starts, not
  by the sync.

A verdict is the opinion of the model that gave it. After a change of
categorize model the remembered verdicts still stand; an action to judge a
library again from the start is a follow-up.

## Context budget

The budget is a plain function of the model's capabilities, computed before any
call:

```
window   = Capabilities.ContextTokens, or 4,096 if unknown
reserve  = max(512, 20% of window)        // the answer
margin   = 10% of window                  // token estimates are rough
fixed    = system prompt + evidence line   // measured, about 400 tokens
retry    = 150                            // room for a validation error on retry
items    = window - reserve - margin - fixed - retry
```

Tokens are estimated as characters divided by 3, which overestimates for
English and needs no tokenizer per provider.

### Card tiers

Each tier has a minimum window. The job uses the richest tier whose minimum the
window meets, and the budget fallback below still applies. The minimums leave
headroom, because summaries vary in length and a 4k window with 30 summary cards
would have almost none:

| Tier | Card adds | About tokens per card | Minimum window |
| --- | --- | --- | --- |
| Basic | title, year, genres, director, 2 actors | 35 | any window |
| Summary | plus the first 25 words of the summary | 70 | about 6k |
| Full | plus a 60-word summary and up to 4 actors | 130 | 8k |

| Window | Items budget | Tier for a group of 30 |
| --- | --- | --- |
| 2,048 | about 780 | basic, fallback below may trim |
| 4,096 | about 2,300 | basic |
| 6,144 | about 3,700 | summary |
| 8,192+ | about 5,000+ | full |

Why this matters: title, year and people are enough to judge a numbered series
or a director's films, which are most of the strong candidates. Summaries are
what let the model judge the weaker ones, such as titles that only happen to
start with the same word ("Big" and "Big Fish"), and write a better name and
reason. So a bigger window raises quality on those
groups; it does not find more groups. Summary tiers need decision 2.

When a group does not fit even as basic cards, the job degrades in this order:
drop the actor field, then genres, then shorten the group to the first items that
fit (by year) and judge only those; the
items left out are not staged. A group that still does not fit is skipped. With a
4k window none of this triggers for groups of 30, so it is a safety net for very
small models.

A large-context model still gets one group per call in this milestone. Packing
several groups into one call saves little and makes validation and retries
harder; it can be added later behind the same budget function.

## Cost and run size

- A run makes one call per group in its batch (25 unless an admin picks
  another size), plus at most one retry
  each. A library of 1,025 films has 136 groups, so six runs judge it all.
- Calls run one at a time for local providers and up to 4 at a time for cloud
  providers. The first version of the job (#94) runs every call one at a time;
  cloud concurrency is a follow-up.
- Each call's tokens and latency go to `ai_usage`, as for every other call.
- Before a run, `GET /api/v1/libraries/{id}/categorize` estimates the next
  batch: for each group, the prompt as the job builds and fits it plus an
  expected answer of 80 tokens and 2 per member (at most the budget's
  reserve). The low end answers every group at once; the high end retries
  every group once, with the budget's retry room. Thinking tokens a model
  spends on top are not counted. With the model's price, the range is also
  given in dollars.
- After a run, the same endpoint reports the categorize calls the run
  made. `ai_usage` names the job run behind each call, so a new-media job
  that ran alongside and used the same model is not counted; nor is an
  earlier failed attempt of the same run.
- Later runs only judge new or changed groups: groups matching existing
  proposals or outputs are skipped in step 1, and the rest have a remembered
  verdict.

## What the first real run showed

On 2026-11-25 the first version ran on a real library of 84 anime films with
16 Plex collections, using a large cloud model. It judged 61 groups and kept
41. Each proposal was traced back to the group that produced it:

| Source | Judged | Kept | What the kept ones were |
| --- | --- | --- | --- |
| Existing Plex collection | 12 | 12 | Copies of collections already in Plex |
| Genre in a decade | 11 | 11 | 7 genre or decade collections, 4 fragments of other collections |
| Any word shared by titles | 18 | 4 | All fragments of other collections |
| Lead actor | 12 | 6 | 4 actor collections, 2 fragments |
| Director | 5 | 5 | 4 director collections, 1 fragment |
| Studio | 3 | 3 | Studio collections |

- The model kept 31 of 31 groups from collections, studios, directors and
  genres, and only dropped coincidences. It does not limit how many proposals
  the user gets.
- Applying a proposal always creates a collection, so the 12 copies would
  each have made a second collection with the same title.
- The first overlap rule compared against the smaller group, so a small
  strong group inside a large one removed the large one. The largest director
  groups never reached the model.
- A fragment is a different collection the model found inside a weak group.
  It can only remove items, so the fragment is always incomplete. 9 of the
  11 fragments had a type of another kind than their group's, which is why a
  retyped answer is now a drop (step 3).
- The same engine on a library of 1,025 films with 36 collections found
  1,044 groups: 310 actor, 208 genre, 180 title-word, 133 director, 83
  studio, 78 series and 52 collection groups. The rules above find 136.

## How it is tested

- Discovery, ranking, card rendering, the budget function and validation are
  unit-tested over fixture libraries with no model.
- The categorize job's workflow test runs against fakellm and asserts that every
  request it sends is within the budget for the configured window and never
  contains an item outside its group.
- Invalid fakellm answers (an unknown alias, a duplicate, a bad type, broken JSON)
  are retried once and then dropped, never staged.
- The workflow test also answers a label group as a genre, names two results
  alike, names one like a Plex collection and cuts a director's group down to
  a series, and asserts each collection is staged once.

## What changes in the issues

- #93: groups from the sources above, the size and overlap rules, the
  evidence score, the item card renderer with its tiers and the budget function
  live in the `candidates` package.
- #94: one call per group with the answer schema above, validation with one
  retry, the work table that saves results as they arrive and lets the job
  resume, and staging in one transaction at the end. No cap on groups per run
  (revised: a batch of 25 per run, with remembered verdicts).
- A new small issue for decision 2 (studio, labels and summaries in the catalog
  sync), which turns on the summary card tiers.
- The settings page notes that categorization works on 4k and judges better
  from about 6k to 8k.

## Later, for chat

Chat keeps the same budget function and item card. Instead of a preloaded group,
the model calls `filter_library`, `search_library` and `inspect_items`, and each
tool result is capped by the same item budget and returns cards, not raw
metadata.

Each chat turn is bounded by `chat.NewBudget`: the POC's limits (8 KiB per user
message, 4 tool calls per response, 16 KiB per tool argument, 32 KiB per tool
result, 64 KiB of history, 80 KiB per prompt, 48 messages) are the ceiling, and
every size scales down with the room `candidates.NewBudget` leaves in the
window, so a 4k model gets about a tenth of each. History always leaves room for
the system prompt, a full user message and one full tool result. Older turns are
dropped whole, oldest first; the system prompt and the last user message never
are. A result over budget goes back to the model as a tool error, and a message
or prompt over budget is an error the UI shows.
