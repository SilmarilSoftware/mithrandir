---
name: draft-issues
description: Turn an agreed plan or a milestone into draft GitHub issues for Mike to review. Use when Mike agrees a plan or asks to plan a milestone.
---

# Draft issues from a plan

1. Read the plan you were given, `docs/architecture.md`, and
   the open and closed issues, so you do not duplicate work. Include the open
   `backlog` issues: one that fits the milestone is promoted (rewritten to the
   template, `backlog` swapped for `draft`, put in the milestone) rather than
   duplicated. When planning a new milestone, list every `idea` and `backlog`
   issue for Mike with a recommendation each; see Ideas and backlog in
   `docs/factory.md`.
2. Cut the work into vertical slices: each slice is user-visible behaviour
   that goes through store, API, UI and tests. Do not plan one layer at a time.
3. Split each slice into issues one session can finish in one pull request of
   about 400 changed lines.
4. Create each issue with the fields of `.github/ISSUE_TEMPLATE/work-item.yml`:
   goal, context link, acceptance criteria as checkable behaviour, test layer and
   fixtures, out of scope, and `Blocked by #N` lines.
5. Label each issue `draft`, plus one `type/*`, one `area/*` and one `size/*`.
   Put it in the milestone. Never add `ready`: only Mike does that.
6. Reply with the list in dependency order and anything in the plan that was
   unclear.
