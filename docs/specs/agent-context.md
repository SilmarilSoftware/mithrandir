# Agent context strategy

Status: **Draft, waiting for Mike's sign-off** (issue #92)

This document decides how auto-categorization calls a model without putting the
library into a prompt, so it works on a small local model with a 4k to 8k
context window as well as on a cloud model. Chat uses the same budget rules in a
later milestone. The candidate engine (#93) and the categorize job (#94) follow
this document.

## Decisions for Mike

Each has a recommendation. The rest of the document assumes the recommended
answer.

1. **The model judges and names groups; it never adds items.** In this
   milestone the model sees one group and may keep it, drop it, remove items
   from it, and name it. Finding missing members is done by the deterministic
   engine (facet queries), not by the model. *Recommended.* The alternative,
   letting the model search the catalog with tools, needs a reliable tool loop
   on small models and belongs with chat.
2. **Studio and labels.** The spec lists studio and label buckets, but the sync
   stores only title, year, genres, directors and actors today. *Recommended:*
   a small follow-up issue adds studio and Plex labels to the catalog sync, and
   #93 uses them when they exist. Until it lands, the engine runs without those
   two buckets.
3. **Defaults when the provider does not report a context size:** assume 4,096
   tokens, and propose at most 40 groups per run. *Recommended*, both
   configurable later.
4. **No embeddings in this milestone.** Discovery is plain SQL over facets and
   titles. Embeddings arrive with the semantic index and chat. *Recommended.*

## The pipeline

```
catalog (SQLite)
  -> 1. discover   deterministic, no model     -> candidate groups with evidence
  -> 2. rank/trim  deterministic               -> at most N groups that fit the budget
  -> 3. judge      one model call per group    -> keep/drop, members, title, type
  -> 4. validate   deterministic               -> valid results only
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

### 2. Rank and trim

Each group gets a score from its evidence: an existing Plex collection or a
numbered series scores highest, then director and studio, then actor, then genre
and decade. The engine keeps the top N groups (decision 3), and only groups whose
prompt fits the budget below.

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
  lead actors. No summaries, no GUIDs, no ratings.
- A card is about 20 to 30 tokens, so 30 items is under 1,000 tokens.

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

### 5. Stage

All valid results are staged together as one `auto` run in one transaction at
the end of the job. A transport failure that survives the provider's retries
fails the job with a readable error, and nothing is staged. Dropped groups do not
fail the job.

## Context budget

The budget is a plain function of the model's capabilities, computed before any
call:

```
window   = Capabilities.ContextTokens, or 4,096 if unknown
reserve  = max(512, 20% of window)        // the answer
margin   = 10% of window                  // token estimates are rough
fixed    = system prompt + evidence line   // measured, about 400 tokens
items    = window - reserve - margin - fixed
```

Tokens are estimated as characters divided by 3, which overestimates for
English and needs no tokenizer per provider.

| Window | Items budget | Cards that fit (about 30 tokens each) |
| --- | --- | --- |
| 4,096 | about 2,450 | all 30 |
| 2,048 | about 930 | about 30 |
| 32,000+ | large | all 30 |

When a group does not fit, the job degrades in this order: drop the actor field
from every card, then drop genres, then shorten the group to the first items that
fit (by year for series, by billing for actor groups) and judge only those; the
items left out are not staged. A group that still does not fit is skipped. With a
4k window none of this triggers for groups of 30, so it is a safety net for very
small models.

A large-context model still gets one group per call in this milestone. Packing
several groups into one call saves little and makes validation and retries
harder; it can be added later behind the same budget function.

## Cost and run size

- A run makes at most N calls (decision 3), plus at most one retry each.
- Calls run one at a time for local providers and up to 4 at a time for cloud
  providers.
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
  evidence score, the item card renderer and the budget function live in the
  `candidates` package.
- #94: one call per group with the answer schema above, validation with one
  retry, and staging in one transaction at the end.
- A new small issue for decision 2 (studio and labels in the catalog sync).

## Later, for chat

Chat keeps the same budget function and item card. Instead of a preloaded group,
the model calls `filter_library`, `search_library` and `inspect_items`, and each
tool result is capped by the same item budget and returns cards, not raw
metadata.
