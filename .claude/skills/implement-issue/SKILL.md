---
name: implement-issue
description: Implement one GitHub issue from this repository end to end and open its pull request. Use when given an issue number or link to work on.
---

# Implement an issue

Work on exactly one issue. Read `AGENTS.md` first if it is not already loaded.

## 1. Understand

1. Read the issue: `gh api repos/SilmarilSoftware/mithrandir/issues/<N>`.
2. Read anything it links, and the parts of `docs/architecture.md`,
   `docs/testing.md` and `docs/ui.md` it touches.
3. Stop if the issue is unclear, breaks a rule in `docs/architecture.md`, or
   its blockers are still open. Comment on the issue with the specific question, add the
   `needs-human` label, remove `in-progress`, and end.

## 2. Test first

Write the failing test at the layer the issue names:

| Layer | Where | Runs against |
| --- | --- | --- |
| Unit | next to the code | plain Go |
| Store | `internal/store` | a temporary SQLite file |
| API | `internal/httpapi` | in-process server, fakeplex, fakellm |
| Workflow | `internal/app` | same wiring, job queue drained |
| End to end | `web/` Playwright | built binary and the fakes |

Run it and confirm it fails for the right reason.

## 3. Implement

- Make the smallest change that passes. Stay inside the issue's scope and its
  "Out of scope" list.
- Anything you leave for later becomes a `backlog` issue (see Ideas and backlog in
  `docs/factory.md`), linked from the pull request body. So does a
  non-blocking review note you do not fix. Search the backlog first.
- If you change something `docs/architecture.md`, `docs/testing.md` or
  `docs/ui.md` describes, update it in the same change. There are no ADRs:
  the pull request body is the decision record, so explain any technical
  choice there, with what you rejected.
- Run `make gen` if you touched SQL, API operations or dependencies.

## 4. Verify

Run `make check`. Fix what fails. Never skip, delete or weaken a test.

## 5. Open the pull request

1. Branch: `mikecutalo/<N>-<short-slug>`. Never push to `main`.
2. Title: Conventional Commits, for example `feat(catalog): sync movie sections`.
3. Body: fill in `.github/PULL_REQUEST_TEMPLATE.md`, including `Closes #<N>`
   and the test layer.
4. If the diff touches a protected path (see `AGENTS.md`), say so in the first
   line of the body and add the `needs-human` label to the pull request.
5. Otherwise turn on auto-merge, but only if the `main` ruleset requires all
   nine checks listed in `docs/factory.md`:

   ```sh
   gh api repos/SilmarilSoftware/mithrandir/rules/branches/main \
     --jq '.[] | select(.type=="required_status_checks") | [.parameters.required_status_checks[].context]'
   gh api -X PUT repos/SilmarilSoftware/mithrandir/pulls/<PR>/ccr/auto_merge -f merge_method=squash
   ```

   The `ccr/auto_merge` path is not part of GitHub's public REST API. It is
   provided by the GitHub proxy in Claude cloud sessions, where `gh` can only
   use REST, and it calls GraphQL's `enablePullRequestAutoMerge` for you. It
   answers 422 if every check is already green, so run it right after opening
   the pull request. Anywhere else, use
   `gh pr merge <PR> --auto --squash` instead.

   If a check is missing from the ruleset, leave auto-merge off and say so in
   one comment on the pull request.

## 6. Stay with it

Watch the pull request. When a check fails or the `ai-review` workflow leaves
comments, fix the cause, push, and reply to each comment with what changed.
Stop and add `needs-human`, with a comment explaining why, after three review
rounds without a pass or three failed attempts at the same CI job.

Never approve or merge by hand. Auto-merge, or Mike, merges.
