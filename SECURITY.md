# Security Policy

QBE-Go is a compiler backend. It parses untrusted QBE IR and emits assembly; it
does not execute the programs it compiles. Runtime tests execute generated code
only when explicitly enabled.

## Supported versions

QBE-Go is pre-1.0. Security fixes are applied to the latest release line. Older
release lines are not maintained separately unless a serious issue requires a
backport.

| Version | Supported |
|---|---|
| Latest release | Yes |
| Older releases | No |

## Reporting a vulnerability

Please do **not** open a public issue for a security problem.

Use GitHub's private vulnerability reporting:

1. Open the repository's **Security** tab.
2. Choose **Report a vulnerability**.
3. Include the affected version or commit, the host and target, a minimal
   reproducer, and the impact you believe is possible.

If private reporting is unavailable, contact the maintainer through the GitHub
profile listed on the repository. Do not include exploit details in a public
issue.

## What to report

Examples of security-relevant compiler issues:

- memory-safety bugs in generated code for valid input;
- miscompilation that silently changes program semantics;
- unbounded resource use or a hang caused by a small input;
- path traversal or unintended file writes in the CLI;
- unsafe behavior in the runtime test harness;
- dependency or build-supply-chain issues.

Ordinary compiler bugs, code-size regressions, and unsupported QBE features are
not security issues; use the public issue tracker for those.

## Response

The maintainer will acknowledge a report, investigate it, and coordinate a fix
and disclosure. Please allow time for a release before publishing details.
