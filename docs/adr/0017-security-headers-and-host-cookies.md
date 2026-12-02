# 0017. Security headers on every response, and `__Host-` cookies on HTTPS

Date: 2026-11-28. Status: accepted. Amended by ADR 0022: HSTS and the
`__Host-` cookie names follow the request's stored address, not
`server.public_url`.

## Context

The spec's middleware list names "HSTS on HTTPS" and "no framing", but only
the poster route sent any security header. The app shell's Content Security
Policy is a `<meta>` tag from SvelteKit ([ADR 0004](0004-web-shell-and-csp.md)),
and browsers ignore `frame-ancestors` there. The session and sign-in cookies
were `Secure`, `HttpOnly` and `SameSite=Lax`, but a sibling subdomain could
still set a cookie with the same name (issue #340).

## Decision

- **One middleware, first after the request ID**, sets on every response,
  API, app shell and static files alike: `X-Content-Type-Options: nosniff`,
  `Referrer-Policy: same-origin`, `X-Frame-Options: DENY` and
  `Content-Security-Policy: frame-ancestors 'none'`. That header policy sits
  beside the shell's meta policy; browsers enforce both. A handler may replace
  the header with a stricter policy that keeps `frame-ancestors 'none'`, as
  the poster route does (`default-src 'none'; frame-ancestors 'none'`).
- **`same-origin`, not `no-referrer`**, which issue #340 asked for. Under
  `no-referrer` the Fetch standard has browsers send `Origin: null` on every
  POST, including the app's own same-origin ones, and the exact-origin check
  refuses those, so nobody could sign in. `same-origin` still sends no
  referrer to any other site, which is what the header is for.
- **HSTS** (`Strict-Transport-Security: max-age=31536000`) is sent only when
  `server.public_url` is HTTPS. No `includeSubDomains` or `preload`: the
  admin's other services on sibling hosts are not ours to pin.
- **`__Host-` cookie names when `server.public_url` is HTTPS**:
  `__Host-mithrandir_session` and `__Host-mithrandir_signin`. The prefix
  requires `Path=/`, so the sign-in cookie widens from `/api/v1/auth/plex` to
  `/`. Without an HTTPS public URL (demo mode, local dev over http) the plain
  names stay, since browsers refuse the prefix outside a secure context.
- **A plain-named cookie is never read once the names are prefixed.** Reading
  it would let a sibling subdomain plant a session again, which is the attack
  the prefix closes. So an upgrade signs people out once: a request with only
  the plain session cookie gets 401 and a header that clears it, and logout
  and a finished sign-in clear both names. The old session rows expire and
  are pruned as usual.

## Consequences

- Every signed-in person signs in again after upgrading to this version on an
  HTTPS deployment.
- Moving the whole CSP from the meta tag to a header stays out of scope.
