---
name: security-api
description: Security checks for HTTP and RPC endpoints, for writing or reviewing them; applies only when this skill is actually granted for the run.
license: MIT
compatibility: requires agents with SKILL.md support
metadata:
  purpose: security
  audience: builder, sentinel; maestro (granter)
---

# API security

Based on the OWASP API Security Top 10 (2023). Check each item that the
change touches.

- **Object access:** every id from the request is checked against the
  caller's ownership or role before read, update, or delete.
- **Property access:** bind only allowed fields on write; return only
  allowed fields on read.
- **Function access:** admin and state-changing routes enforce the role
  on the server.
- **Authentication:** no route is public by omission; tokens are
  verified for signature, expiry, and audience.
- **Resource limits:** bound body size, page size, timeouts, and
  expensive or paid operations.
- **Business flows:** sensitive flows (signup, purchase, reset) resist
  automation.
- **Outbound requests:** a URL from the caller is allowlisted; private
  and link-local addresses are refused, redirects included.
- **Injection:** queries and commands take parameters, never
  concatenated input.
- **Third-party responses:** validate them like user input.
- **Errors and logs:** no stack traces, secrets, or personal data to
  the caller or the log.
- **Inventory:** no debug or old-version route added unguarded.
