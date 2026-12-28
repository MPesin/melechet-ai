---
paths:
  - "orchestrator/internal/tutorials/**"
  - "orchestrator/internal/engine/guide/**"
  - "orchestrator/internal/engine/guide.go"
  - "orchestrator/web/src/i18n/**"
  - "orchestrator/web/src/{pages,components}/**"
---

# Tutorials and agent guide

A change that adds, removes or alters a feature, page, label, button or rule is not done until both describe it, in the same commit.

- **Tutorials** (`orchestrator/internal/tutorials/content/`) are written to the user as "you". Change the one that covers the area. A new area gets a new file, listed in `order` in `tutorials.go`; its test fails on an unlisted file or a link to a missing tutorial. Link to another with `[Title](/tutorials/{id})`.
- **Agent guide** (`orchestrator/internal/engine/guide/`) is written for agents about "the customer", who read it through `read_guide`. A new topic is listed in `guideTopics` in `guide.go`.
- Use the app's exact labels: check them in `orchestrator/web/src/i18n/locales/en/`, not from memory.
