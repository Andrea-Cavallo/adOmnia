# Published `mds/` notes

This folder holds **engineering notes that are committed** to the repository. They record design, delivery status, and remaining gaps. They are not the user documentation hub.

For install, workflows, and how-tos, start at [docs/README.md](../docs/README.md).

## What is published

| File | Contents |
| --- | --- |
| [LOAD-TESTING.md](LOAD-TESTING.md) | Load-testing engine design and delivery record. The user how-to is [docs/PERFORMANCE-LAB.md](../docs/PERFORMANCE-LAB.md). |
| [DATABASE-STUDIO-ENGINES.md](DATABASE-STUDIO-ENGINES.md) | Database engine registry and the 1.0.37 engines. The user guide is [docs/DATABASE-CONNECTIONS.md](../docs/DATABASE-CONNECTIONS.md). |
| [MONGODB-EXPLORER.md](MONGODB-EXPLORER.md) | MongoDB Explorer gap analysis and delivered work. |
| [DEBUG-SCENARIO.md](DEBUG-SCENARIO.md) | One-click Debug Request scenarios. Linked from [docs/LIVE-SESSION.md](../docs/LIVE-SESSION.md). |
| [ADOPTION-PLAN.md](ADOPTION-PLAN.md) | Adoption plan (in Italian): the "your agent writes the code, adOmnia proves it works" wedge, phases and their status. |
| [APACHE-CAMEL.md](APACHE-CAMEL.md) | Apache Camel in Code Studio: status and plan. |
| [SMART-SPLIT-WORKSPACE.md](SMART-SPLIT-WORKSPACE.md) | Smart Split product goal and layout pieces. |
| [CODE-STUDIO-TEMPLATES-UNDO.md](CODE-STUDIO-TEMPLATES-UNDO.md) | Live templates, Surround With, and workspace Undo. |
| [diagrams/code-studio-interactions.svg](diagrams/code-studio-interactions.svg) | Code Studio interaction diagram used by the notes above. |

## What is not published

Other `mds/*` names that appear in release notes, `docs/ISSUES.md`, or `CLAUDE.md` (for example `mds/MANUAL-CHECK.md`, `mds/FIX.md`, `mds/todo-ide.md`) are **local planning files**. They stay on the maintainer's machine and are not part of a clone. Public status lives in [docs/ISSUES.md](../docs/ISSUES.md), [docs/RELEASE.md](../docs/RELEASE.md), and [docs/ACCEPTANCE-DESKTOP.md](../docs/ACCEPTANCE-DESKTOP.md).

Keep these paths stable. Scripts, docs, and the documentation link checker already resolve `mds/` files that git tracks.
