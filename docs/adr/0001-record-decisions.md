# 0001. Record decisions as short ADRs

Date: 2026-11-22. Status: accepted.

## Context

The proof of concept kept thousands of lines of agent plans that drifted from
the code. Decisions were hard to find.

## Decision

`docs/spec.md` is the source of truth for product and technology. A decision
the spec does not cover gets one file in `docs/adr/`, named `NNNN-title.md`,
with four parts: context, decision, consequences, and status. One page at most.
An ADR is never rewritten. A later ADR supersedes it and says so.

## Consequences

Agents and people read the spec first, then ADRs. Plans and scratch notes stay
out of the repository.
