# 0002. Build through an issue-driven agent loop

Date: 2026-11-22. Status: accepted.

## Context

Mike is the only human contributor. Implementation is done by Claude sessions.
The proof of concept had weak CI and no repeatable way to hand work to agents.

## Decision

- The rebuild lives in a new repository with a fresh history. The proof of
  concept stays in `mithrandir-poc` as reference.
- Work flows spec, then issues, then one agent session and one pull request per
  issue, as described in `docs/factory.md`.
- GitHub issues and labels are the queue. A Project board is optional and only
  a view, because agents reach GitHub through the REST API and Project fields
  need GraphQL.
- The watcher is a Claude task fired by GitHub events, with an hourly sweep as
  backup. If that proves unreliable, it moves to a GitHub Actions workflow.
  The queue design does not change.
- A separate reviewing agent runs as the `ai-review` workflow. Required checks
  are the hard gate and Mike's merge is the human review. Required approvals
  are off, because agent pull requests are opened under Mike's identity.
- Railway hosts demo-mode previews only. GitHub Actions is the only gate.

## Consequences

Mike decides three times per piece of work: approve the spec, mark issues
`ready`, and merge. Auto-merge for low-risk changes can be added later.
