# 0021. Auto-categorize asks first

Date: 2026-11-30. Status: accepted. Replaces the earlier product decision
that auto-categorization runs on first start.

## Context

Auto-categorization ran on its own: a library's first sync (or its first
ready index, once the semantic index exists) queued a run, and every later
sync queued one for each enabled library unless auto proposals waited for
review. Setup's First look waited for that run before it was done. On
2026-11-29 Mike reversed this (#401): setup should ask whether to
auto-categorize and remind the person they can do it later, and nothing
should categorize by default. A run on a priced cloud model also spends
money nobody asked to spend.

## Decision

- **Nothing categorizes on its own by default.** A run starts when a person
  presses Auto-categorize: in setup's First look, on a library's card on
  Home, or on the library page.
- **After-sync runs are an instance setting, off by default.** "Look for new
  collections after each sync" (`categorize_settings.after_sync`, one row,
  no row means off) is read by `categorize.Service.AfterSync` and
  `AfterIndex`. When an admin turns it on (`PUT
  /api/v1/admin/categorize-settings`), the old behaviour returns: each sync
  queues a run per enabled library, a library with no ready index waits for
  its first one, and a library whose auto proposals wait for review is left
  alone. It is instance-wide because the categorize model and the libraries
  are.
- **First look asks.** Once a library has synced and indexed and never ran,
  its row offers Auto-categorize and Not now, with "Auto-categorize all" for
  several libraries and a one-line cost from the run estimate on a priced
  model. Not now lasts for the visit and is not stored. The step is done
  once every library that is on has synced and indexed.

## Consequences

- A new instance shows no proposals until someone asks, so the demo and the
  browser journeys press Auto-categorize first.
- An instance upgraded from before this change stops categorizing after
  syncs until an admin turns the setting on.
