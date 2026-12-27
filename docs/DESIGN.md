# DESIGN.md

Declared design direction for adOmnia panels. Every new panel or surface
declares its dials here when it is built, so direction is a decision on record
instead of an implicit inheritance. Product soul and positioning live in
[SOUL.md](SOUL.md); branding in [BRANDING.md](BRANDING.md).

Dial scale: 0 = absent, 1 = minimal and purposeful, 2 = noticeable, 3 = loud.
Every dial above 0 must name its state-feedback purpose.

## AI Studio (tool tab in the request workspace)

Built inside the existing adOmnia design system: `surface` / `text` / `border`
tokens, the shared `Button` and form controls, and the existing skin files. No
new visual direction was invented; the dials below are inherited from the
desktop tool panels around it and declared here for the record.

- **ENERGY 1** — dense master-list + editor panes and metric tables; the numbers
  and the prompt text are the content, no hero or card grid.
- **RHYTHM 1** — one section visible at a time behind a segmented switcher;
  lists and forms, no page reload, no marketing rhythm.
- **MOTION 1** — hover color transitions and the stress progress bar only, each
  with a state-feedback purpose (hover intent, run progress). No decorative
  animation, glass, glow or shadows.

Icon: the tab and palette mark is `AiStudioIcon` (`frontend/src/components/ai/`
`AiStudioIcon.tsx`), a run-prompt glyph drawn for this panel because the panel
executes requests, stress runs and agent turns.

Accessibility commitments for this panel: WCAG AA contrast on the shipped
themes (verified numerically, see the antislop audit), native buttons/inputs
with visible focus, ARIA tabs keyboard pattern on the section switcher, and
error text on the semantic `text-danger` token so both themes keep contrast.

## Diagram Studio, Archify workbench panel

The *Archify* button in the Diagram Studio workspace bar runs the Archify CLI
behind the scenes on the active Code Studio project and shows its standalone
HTML workbench in an in-app panel. Built inside the existing Diagram Studio
design system: `diagram-dialog` shell, `surface` / `text` / `border` tokens and
the existing bar buttons. No new visual direction was invented; the dials are
inherited from the Diagram Studio dialogs around it and declared here for the
record.

- **ENERGY 1** — one toolbar row (title, analysis facts, network toggle, reload,
  open in browser, close) above the workbench iframe; the Archify output is the
  content, the chrome stays out of its way.
- **RHYTHM 1** — a single surface, no sections or card grids.
- **MOTION 1** — the button spinner while the analysis runs (run progress) and
  hover color transitions only. No decorative animation, glass, glow or shadows.

Icon: `Network` (lucide) on the button, chosen for the module dependency graph
the workbench visualizes, not as a generic glyph.

Accessibility commitments for this panel: native buttons with visible focus,
Escape and backdrop click close the dialog, `role="dialog"` with `aria-modal`
and a labelled iframe, and the iframe runs sandboxed with the network blocked
until the user allows it (the same policy as Code Studio's HTML preview).
