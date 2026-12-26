---
name: security-mcp
description: Security checks for MCP servers and their tools, for writing or reviewing them; applies only when this skill is actually granted for the run.
license: MIT
compatibility: requires agents with SKILL.md support
metadata:
  purpose: security
  audience: builder, sentinel; maestro (granter)
---

# MCP server security

Based on the MCP security best practices and the OWASP MCP Security
cheat sheet. Tool arguments come from a model that may be following an
attacker's text: treat them as hostile.

- **Input:** strict schema per tool, extra properties refused, values
  validated on the server.
- **Execution:** no argument reaches a shell, `eval`, or a query string;
  paths are resolved and kept inside an allowed root.
- **Outbound requests:** allowlist targets; refuse private, loopback,
  and link-local addresses, redirects included.
- **Least privilege:** each tool and token has only the access it
  needs; destructive actions need human confirmation.
- **Tokens:** accept only tokens issued for this server; never pass the
  client's token to another service; no secret in code, output, or log.
- **State:** holding a session or state handle is not authentication.
- **Transport:** prefer stdio; an HTTP server binds to localhost when
  local, validates `Origin`, and authenticates.
- **Descriptions and results:** tool descriptions carry no hidden
  instructions; returned third-party content is marked as data.
- **Supply chain:** pin dependency versions.
