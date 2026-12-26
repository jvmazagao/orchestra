---
name: security-web
description: Security checks for browser and frontend code, for writing or reviewing it; applies only when this skill is actually granted for the run.
license: MIT
compatibility: requires agents with SKILL.md support
metadata:
  purpose: security
  audience: builder, sentinel; maestro (granter)
---

# Web security

Based on the OWASP XSS, CSRF, and CSP cheat sheets. Check each item
that the change touches.

- **XSS:** untrusted data reaches the page only through the framework's
  escaping or safe sinks such as `textContent`. Flag
  `dangerouslySetInnerHTML`, `innerHTML`, and `eval`; user HTML is
  sanitized first.
- **URLs:** a user-supplied link allows only `http` and `https`.
- **CSRF:** state-changing requests use the framework's protection or a
  token; `GET` never changes state.
- **Cookies:** session cookies are `HttpOnly`, `Secure`, and `SameSite`.
- **CSP:** the change does not loosen it with `unsafe-inline`,
  `unsafe-eval`, or wildcard sources.
- **Secrets:** no private key or server secret in browser code or
  build-time public variables.
- **Storage:** no session token in `localStorage`.
- **Authorization:** hiding a control in the UI is not access control;
  the server must check.
