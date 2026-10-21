# Mimic — Workspace design system

The complete interface uses graphite surfaces, purple navigation and lavender actions,
aligned with the Mimic website and the purple/green logo palette.
This is the current reference for interface colors, typography, and layout.
The original Mimic logo remains the brand asset.

## Direction

Applied the installed UI/UX Pro Max skill, requested from
https://github.com/nextlevelbuilder/ui-ux-pro-max-skill.
The verified `network operations dashboard professional` search matched Minimalism &
Swiss Style: functional layouts, clear typography, high contrast and restrained motion.
The enterprise dashboard search also matched Data-Dense Dashboard. Marketing page
recommendations were excluded because Mimic is an authenticated operations tool.

## Tokens and ownership

- `static/css/style.css`: canonical semantic color, spacing and typography tokens,
  plus server-rendered operational components.
- `static/css/workspace.css`: shared navigation, controls, responsive behavior,
  login, setup and legacy page refinements. Load after the legacy stylesheet.
- `frontend/src/styles/app.css`: React page composition and component styling.

| Role | Token | Value |
| --- | --- | --- |
| Canvas | `--bg` | #101216 |
| Surface | `--bg-secondary` | #181B21 |
| Raised/muted surface | `--bg-tertiary` | #20232B |
| Navigation | `--sidebar-bg` | #15131C |
| Primary text | `--text` | #EFEFE8 |
| Supporting text | `--text-secondary` | #C2BFCE |
| Muted text | `--text-muted` | #9EA2AB |
| Brand/action | `--accent` | #B5A5ED |
| Success | `--success` | #B2EB88 |
| Warning | `--warning` | #E3C687 |
| Error | `--danger` | #EAA8AB |

Inter handles headings and interface text. JetBrains Mono distinguishes IP addresses,
configuration content, timestamps and version data. Use 12–16px for operational text;
10–11px is reserved for supporting metadata and short uppercase labels.
Use the existing 4px spacing scale, 8px control radii and 12px card radii.
Use lavender for navigation, links and primary actions; green is reserved for
healthy status, successful backups and added configuration lines. Warnings remain
amber and failures/deletions remain rose. Filled lavender controls use dark text
(`--on-accent`) to retain readable contrast. Native inputs use `color-scheme: dark`.
The website and app share canvas, lavender and green values; the app keeps its
existing dense layouts and Inter typography.

## Workflows

Overview presents fleet metrics, readiness, actionable failures, reliability history,
coverage, upcoming executions, configuration changes and audit activity in that order.
Inventory keeps search, filters and their current state together. URL query parameters
preserve shareable filtered views. Tables scroll inside their own container on mobile.
Settings has one entry in the primary navigation and a dedicated internal section
navigation, with context for every section. Credentials, routines, audit logs and profile
are accessed inside Settings. User identity displays are informational, not settings shortcuts.
Forms rendered by Go retain their existing routes and validation behavior, sharing the
same controls and surfaces as React. Login and initial setup use the same split layout.

## Interaction and accessibility

Keep actions at least 44px on touch surfaces. Use SVG navigation icons with visible
labels, explicit filter names and visible focus outlines. Modal and mobile navigation
trap keyboard focus, close on Escape and restore focus to their trigger. Keep content
behind the open mobile navigation inert. Status always includes text as well as color.
Respect reduced motion and keep failures visible with retry or inline feedback.

## Verification

Run frontend lint, tests and production build, plus `go test ./...` for template and
backend compatibility. Review React at 375, 768, 1024 and 1440px. Review Go login,
setup, import and operational forms at desktop and 375px. Browser API fixtures belong
only in temporary review scripts; production components always use the real API.
