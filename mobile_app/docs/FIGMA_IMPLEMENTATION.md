# Figma implementation

Source file: [REKA](https://www.figma.com/design/0HAef8ND0DuxW0jXPDYmBy/REKA). All nine requested nodes were read through authenticated Figma MCP using `get_design_context`, including screenshots, code, positions, colors, and original SVG URLs. The design was translated to Flutter layouts using the existing repository, source-link service, theme controller, and shared components.

| Frame | UI | Implementation |
| --- | --- | --- |
| [8-2](https://www.figma.com/design/0HAef8ND0DuxW0jXPDYmBy/REKA?node-id=8-2) | Today | [lib/screens/today_screen.dart](../lib/screens/today_screen.dart) |
| [8-6](https://www.figma.com/design/0HAef8ND0DuxW0jXPDYmBy/REKA?node-id=8-6) | Speak your answer | [lib/screens/practice_screen.dart](../lib/screens/practice_screen.dart) |
| [8-10](https://www.figma.com/design/0HAef8ND0DuxW0jXPDYmBy/REKA?node-id=8-10) | Evaluating recall | [lib/screens/practice_screen.dart](../lib/screens/practice_screen.dart) |
| [8-14](https://www.figma.com/design/0HAef8ND0DuxW0jXPDYmBy/REKA?node-id=8-14) | Evidence & feedback | [lib/screens/practice_screen.dart](../lib/screens/practice_screen.dart) |
| [8-18](https://www.figma.com/design/0HAef8ND0DuxW0jXPDYmBy/REKA?node-id=8-18) | Knowledge vault | [lib/screens/vault_screens.dart](../lib/screens/vault_screens.dart) |
| [8-22](https://www.figma.com/design/0HAef8ND0DuxW0jXPDYmBy/REKA?node-id=8-22) | Document & concepts | [lib/screens/note_overview_screen.dart](../lib/screens/note_overview_screen.dart) |
| [8-26](https://www.figma.com/design/0HAef8ND0DuxW0jXPDYmBy/REKA?node-id=8-26) | Retention analytics | [lib/screens/progress_screen.dart](../lib/screens/progress_screen.dart) |
| [8-30](https://www.figma.com/design/0HAef8ND0DuxW0jXPDYmBy/REKA?node-id=8-30) | Wallet & AI | [lib/screens/account_screen.dart](../lib/screens/account_screen.dart) |
| [8-580](https://www.figma.com/design/0HAef8ND0DuxW0jXPDYmBy/REKA?node-id=8-580) | Full document reader | [lib/screens/content_screens.dart](../lib/screens/content_screens.dart) |

## Connected implementation

The approved nine-screen layout remains the visual baseline, including Inter, charcoal/lavender/mint colors and both themes. Production data now comes through authenticated HTTP repositories and Bloc/Cubit state; see [the app README](../README.md) for current behavior and [deployment](DEPLOYMENT.md) for configuration.

Practice advances after durable server acceptance while feedback evaluates independently. Reports show server evidence and scheduling. Content, concepts, learning preferences, analytics and billing are connected to Core. The separate Obsidian plugin owns publishing/synchronization. API-key entry remains absent.

Twenty-four used Figma SVGs remain bundled. Unused status-bar marks, static chart fragments and duplicate navigation assets were removed. Android owns system bars and device chrome. Original source PNGs and earlier preview renders in `design_previews/` remain historical design references; they are not runtime data or a claim of live account verification.
