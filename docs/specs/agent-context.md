# Agent context strategy

Status: **Approved** by Mike on 2026-11-25 (issue #92, PR #118). The
recommended answer to each decision below was accepted.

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
5. **No embeddings in this milestone.** Discovery is plain SQL over facets and
   titles, which already reads the whole library. Embeddings arrive with the
   semantic index and chat. *Recommended.*

## The pipeline

```
catalog (SQLite)
  -> 1. discover   deterministic, no model     -> candidate groups with evidence
  -> 2. rank/fit   deterministic               -> groups in order, each fitted to the budget
  -> 3. judge      one model call per group    -> keep/drop, members, title, type
  -> 4. validate   deterministic               -> valid results only, saved as they arrive
  -> 5. stage      one transaction             -> one `auto` proposal run
```

Steps 1, 2 and 4 are plain functions over data with table-driven tests. Only
step 3 talks to a model, and each call carries one group.

### 1. Discover (no model)

The engine reads the library from SQLite and builds groups from these sources,
each with an evidence record that says why the group exists:

| Source | Group | Proposal type |
| --- | --- | --- |
| Existing Plex collection | its members | `plex_collection` |
| Title root and sequels | normalized title prefix, numerals, "Part", ":" subtitles | `series` |
| Director | items sharing a director | `director` |
| Actor | items sharing a lead actor (billing position 0 to 2) | `actor` |
| Genre plus decade | items sharing a genre within a decade | `genre`, `decade` |
| Studio, label | when the catalog has them (decision 2) | `studio`, `label` |
| Shared title tokens | rare tokens shared across titles (for example "Star Wars", "Middle-earth") | `universe` |

Rules:

- A group has 2 to 30 items. A bucket over 30 is split by a deterministic
  sub-key (decade, then year), and a part under 2 is dropped.
- Groups that overlap heavily are merged or dropped: if two groups share more
  than 80% of the smaller one's items, keep the one with the stronger evidence.
- Groups that match an existing proposal or managed output (same type and at
  least 80% of the same items) are skipped.
- Output is deterministic: sorted by evidence strength, then by a stable key.

### 2. Rank and fit

Each group gets a score from its evidence: an existing Plex collection or a
numbered series scores highest, then director and studio, then actor, then genre
and decade. Plex labels rank just below studio, and shared title tokens (words
of three letters or more found in 2 to 10 titles) just below actor. Within a
source, larger groups score higher. Groups are judged in score order, so the strongest proposals appear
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
output rules), then the group's evidence in one line ("All 6 share the title root
'Alien'"), then the cards.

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

### 4. Validate (no model)

A result is staged only if all of these hold:

- Every alias in `members` was in the prompt, with no repeats, and at least 2 remain.
- `type` is one of the proposal types; `title` is 1 to 80 characters after trimming.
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

A transport failure that survives the provider's retries fails the job with a
readable error and stages nothing; its saved rows stay, so running it again
continues where it stopped. Dropped groups do not fail the job.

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
what let the model judge the weaker ones, such as a shared title token ("Star"
in unrelated films) or a genre group that should be a theme ("heist films"), and
write a better name and reason. So a bigger window raises quality on those
groups; it does not find more groups. Summary tiers need decision 2.

When a group does not fit even as basic cards, the job degrades in this order:
drop the actor field, then genres, then shorten the group to the first items that
fit (by year for series, by billing for actor groups) and judge only those; the
items left out are not staged. A group that still does not fit is skipped. With a
4k window none of this triggers for groups of 30, so it is a safety net for very
small models.

A large-context model still gets one group per call in this milestone. Packing
several groups into one call saves little and makes validation and retries
harder; it can be added later behind the same budget function.

## Cost and run size

- A run makes one call per group (decision 4), plus at most one retry each. A
  2,000-movie library can mean a few hundred groups (an estimate until #93
  runs on a real library).
- Calls run one at a time for local providers and up to 4 at a time for cloud
  providers. The first version of the job (#94) runs every call one at a time;
  cloud concurrency is a follow-up.
- Each call's tokens and latency go to `ai_usage`, as for every other call.
- Later syncs only judge new or changed groups, because groups matching existing
  proposals or outputs are skipped in step 1.

## How it is tested

- Discovery, ranking, card rendering, the budget function and validation are
  unit-tested over fixture libraries with no model.
- The categorize job's workflow test runs against fakellm and asserts that every
  request it sends is within the budget for the configured window and never
  contains an item outside its group.
- Invalid fakellm answers (an unknown alias, a duplicate, a bad type, broken JSON)
  are retried once and then dropped, never staged.

## What changes in the issues

- #93: groups from the sources above, the split and overlap rules, the
  evidence score, the item card renderer with its tiers and the budget function
  live in the `candidates` package.
- #94: one call per group with the answer schema above, validation with one
  retry, the work table that saves results as they arrive and lets the job
  resume, and staging in one transaction at the end. No cap on groups per run.
- A new small issue for decision 2 (studio, labels and summaries in the catalog
  sync), which turns on the summary card tiers.
- The settings page notes that categorization works on 4k and judges better
  from about 6k to 8k.

## Later, for chat

Chat keeps the same budget function and item card. Instead of a preloaded group,
the model calls `filter_library`, `search_library` and `inspect_items`, and each
tool result is capped by the same item budget and returns cards, not raw
metadata.
