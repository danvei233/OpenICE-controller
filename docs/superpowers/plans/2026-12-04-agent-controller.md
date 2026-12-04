# OPENICE Agent / Controller Implementation Plan

> **For agentic workers:** Use superpowers:executing-plans for integration and bounded independent work. Steps use checkbox syntax for tracking.

**Goal:** Move the existing Agent intact and deliver a Controller that manages multiple real Agent nodes with a nested group tree and a shared plugin runtime.

**Architecture:** Preserve `module openice` and the existing binary/API in `Agent/`. `Controller/` has its own Go and Vite builds; its application layer owns node, group, task and access rules. HTTPS and plugin ports are wired in the composition root.

**Tech stack:** Go 1.25, Gin, validator/v10, GORM, React + TypeScript + Vite + shadcn/ui.

**Spec:** [Milestone brief](../../openice-agent-controller-brief.md).

## Global constraints

- Keep `openice/sdk`, the plugin binary protocol, ZIP layouts, contract semantics, and old `--home` data compatible. Preserve existing local working services while developing.
- Scope: Controller directly manages Agents. Echo VM operations are explicitly simulated. Use authenticated Agent APIs for actual management and verify TLS.
- SQLite defaults below each home at `data/db/core/main.sqlite`. Runtime and credentials remain separate per home; never ship local databases, keys or dev artifacts.

## Review focus

- Duplicate/invalid group paths, moving into descendants, and deleting occupied groups.
- Unauthorized writes, malformed endpoints, non-trusted certificates and incorrect Agent authentication.
- Remote write timeout/restart: preserve an honest uncertain task result rather than retrying a mutation.
- Credential redaction and core versus local/remote plugin boundaries.
- Verify the migrated Agent CLI/build, both persistent node records, and the independent Controller plugin runtime.

## Tasks

- [x] Move tracked Agent sources into `Agent/`; maintain linked docs, launch flags, release scripts, ignored runtime paths and Air; run baseline Go tests in the new directory.
- [x] Implement Controller domain, application and GORM store for nodes/groups/tags, audit and tasks. Start with tests for nested groups and task result persistence. Verify `go test ./internal/...` in Controller.
- [x] Build the real Agent adapter with `clientauth`, TLS, fixed operation mapping, capability detection and honest upstream error categories. Test with a TLS protocol harness and two running binaries.
- [x] Expose authenticated Gin API, login and task operations; implement React/Vite/shadcn sidebar dashboard with node browser, group tree, detail, plugin controls, logs and tasks; production-embed the build.
- [x] Add a public shared runtime host inside `Agent/` and wire it into the Controller. Verify a packaged plugin can start in the sandbox, publish a route, and withdraw it on disable.
- [x] Run both Go suites/builds, front-end build, integration smoke and review. Document actual outcomes and deliver the new layout.

## Verification

- Both Go suites and `go vet` passed. The Windows Agent desktop build and both Linux amd64 headless builds passed.
- Both Vite builds and the Controller's Edge Playwright cases passed. Sign-in, session, and sign-out were also exercised against the live embedded and Vite entry points.
- The Windows live test launched one Controller and two TLS Agents. It verified nested group moves and partial updates, authentication and offline states, real sandbox plugins, configuration and route updates, isolated Controller plugin state, individual task status after restart, and the Echo VM simulation including independent route switches.
