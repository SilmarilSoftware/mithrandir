# Security policy

Mithrandir holds Plex tokens and AI provider keys and can write to a Plex
server, so we take reports seriously and thank everyone who sends one.

## Supported versions

Mithrandir has not had a release yet. Until it does, only the `main` branch
gets security fixes. After the first release, fixes go to the latest release
and `main`; older releases are not patched, so upgrade to get a fix.

| Version | Supported |
| --- | --- |
| `main` | Yes |
| Latest release | Yes, from the first release |
| Older releases | No |

## Reporting a vulnerability

Please do not open a public issue, pull request or discussion for a
vulnerability.

Report it privately through GitHub instead: open the repository's
[Security tab](https://github.com/SilmarilSoftware/mithrandir/security) and
choose **Report a vulnerability**, or go straight to
<https://github.com/SilmarilSoftware/mithrandir/security/advisories/new>.
Only the maintainers can see the report.

Include what you can of:

- the version or commit you tested,
- what an attacker can do and what they need first (for example a signed-in
  shared user, or network access to the server),
- steps or a proof of concept to reproduce it.

## What happens next

- We aim to acknowledge a report within 7 days.
- We confirm the issue, agree a fix and a disclosure date with you, and keep
  you informed while we work on it.
- We publish a GitHub security advisory when the fix is released, and credit
  you unless you ask us not to.

## Scope

In scope: the code in this repository, the Docker image built from it, and
the way it stores and uses Plex tokens and provider keys.

Out of scope: Plex Media Server itself, AI providers' own services, and
problems that need an attacker who already controls the host or the
Mithrandir database. Report those to the project concerned.
