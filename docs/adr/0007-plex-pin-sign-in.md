# 0007. Plex PIN sign-in API

Date: 2026-11-23. Status: accepted.

## Context

The spec (F2) keeps Plex PIN sign-in with `login`, `setup` and `member`
kinds and a validated `returnTo`, and the identity tables already hold
`auth_flows`. It does not say how the browser carries a flow between
starting it and finishing it, how it learns the PIN was approved, or what
each failure looks like.

## Decision

- `POST /api/v1/auth/plex/start` takes the kind, the setup or invitation
  capability (from the link's URL fragment, so in the body) and `returnTo`.
  It checks the link is live before creating a plex.tv PIN, stores the flow
  with the PIN code sealed and only a hash of a random state, and returns the
  `app.plex.tv/auth` URL. The state goes in an `HttpOnly; Secure;
  SameSite=Lax` cookie scoped to `/api/v1/auth/plex`, so only the browser
  that started a sign-in can finish it.
- `POST /api/v1/auth/plex/poll` answers 202 until the PIN is approved, then
  consumes the flow (once), reads the plex.tv account, matches or creates the
  user, seals and saves the Plex token, and starts a session: 200 with the
  session cookie and `returnTo`. The UI opens the Plex page in a new window
  and polls; there is no Plex `forwardUrl` callback.
- A flow lasts 15 minutes, or less if Plex's PIN expires sooner.
- Failures: a bad or used link is 404; a bad `returnTo` is 422; an unknown,
  expired or finished flow, or a PIN Plex answers 401 or 404 for, is 404 and
  ends the flow; a Plex account with no user it may sign in as (no user on
  `login`, or a disabled user) is 403; Plex errors are 502.
- `returnTo` must be a path on this origin: it starts with one `/`, has no
  backslash or control character, and parses with no scheme or host.
- A person who already has a user and opens a setup or invitation link signs
  in as that user and leaves the link unused. Otherwise `setup` and `member`
  consume the invitation and create the user in one transaction with the
  invitation's role. Admins creating invitations is issue #49.
- The sealed Plex token is bound to `plex_credentials.account_token_sealed`
  and the user's ID (`auth.PlexTokenAD`), since a user has one credential
  row and its row ID can change.

## Consequences

The browser holds no secret it can leak to scripts. Polling costs one
plex.tv request per poll; the UI should poll every two seconds or so. If
Plex later requires JWT device auth, only the poll step changes.
