# 0019. Collection auto-apply rule as the explicit action

Date: 2026-11-29. Status: accepted.

## Context

Non-negotiable 1 says no code path writes to Plex without an explicit user
action. Mike wants new films to join the collections they belong in without
anyone pressing a button (#347): a new Marvel film should join the Marvel
collection. On 2026-11-28 he approved making this an option the user can
enable: "single media additions to collections through the webhook or
whatever we decide to do to keep content in sync is an option the user could
enable".

## Decision

- **The rule is the action.** Each managed collection (applied or adopted)
  has an auto-apply rule, off by default. A user Plex currently reports as
  the server owner turns it on with
  `PUT /api/v1/libraries/{id}/outputs/{outputId}/auto-apply`. That standing
  choice is the explicit action Non-negotiable 1 asks for, and it covers only
  adding single new films to that one collection. Creating collections,
  removing films and anything about playlists still need a person each time.
- **Playlists never have one.** The store refuses the rule on a playlist and
  a database check enforces it.
- **Revocable, and it fails closed.** The user can turn it off at any time.
  It also turns itself off, recording why and when, when:
  - the output is deleted (`deleted`);
  - a sync finds the collection changed in Plex (`drifted`) or does not find
    it (`missing`), since the user's choice was about the collection as they
    left it;
  - an entitlement check saves a role other than owner for the server, or
    plex.tv no longer lists the server for the user (`lost_access`).
  Turning it back on clears the reason. A person, not Mithrandir, decides
  when it comes back.
- **Who set it.** `auto_apply_set_by` and `auto_apply_set_at` record who
  turned it on and when, so a later activity list can say on whose behalf an
  addition was made.

## Consequences

- AGENTS.md and the spec state the amendment. Part 2 (#367) acts on the rule
  and must still check fresh write access before each addition, record every
  addition in the output's history and offer an undo.
- A drift turns the rule off even when the change in Plex was harmless; the
  user turns it on again after looking. That is the safer default.
