# Mimic — Workspace design system

The interface uses blue-gray surfaces and one blue for actions and links. It has a dark
version, the default, and a light one that each person picks in the user menu.
This is the current reference for interface colors, typography, and layout.
The logo is being redesigned and does not set the palette.

## Direction

Applied the installed UI/UX Pro Max skill, requested from
https://github.com/nextlevelbuilder/ui-ux-pro-max-skill.
The verified `network operations dashboard professional` search matched Minimalism &
Swiss Style: functional layouts, clear typography, high contrast and restrained motion.
The enterprise dashboard search also matched Data-Dense Dashboard. Marketing page
recommendations were excluded because Mimic is an authenticated operations tool.

## Tokens and ownership

- `frontend/src/network/styles/tokens.css`: colors of every React screen, dark and light.
- `static/css/style.css`: the same palette for login, menu and the forms still rendered by Go.
- `static/css/workspace.css`: shared navigation, controls and login. Load after `style.css`.
- `static/js/theme.js`: applies the chosen version before the first paint.

Change a color in both `tokens.css` and `style.css`, in the dark and the light version.

| Role | Dark | Light |
| --- | --- | --- |
| Canvas | #0F172A | #F5F7FA |
| Surface | #172136 | #FFFFFF |
| Primary text | #F1F5F9 | #0F1B2D |
| Supporting text | #C3CFDF | #3F4F66 |
| Muted text | #94A3B8 | #56657B |
| Action and links | #7CC4FF | #0A5CA8 |

Inter handles headings and interface text. JetBrains Mono distinguishes IP addresses,
configuration content, timestamps and version data. Use 12–16px for operational text;
10–11px is reserved for supporting metadata and short uppercase labels.
Use the existing 4px spacing scale, 8px control radii and 12px card radii.
Blue is only for actions, links and the selected item. Green, amber and red are only for
status and for added or removed configuration lines, never for decoration.

## Workflows

The menu has six items: Visão geral, IA, Equipamentos, Mapa da rede, Endereços IP and
Configurações. AI comes first on the overview: the connections and a shortcut that opens
the person's own Claude with the problem. Mimic has no chat of its own.

- **Overview:** AI, how many devices are up to date (one bar per device), then what needs action.
- **AI:** cases, findings, reading queue and connections, in tabs.
- **Device:** backups, links, data and findings, in tabs. Two versions are compared side by side with the list.
- **New device:** one page for the four ways to add (SSH, file, CSV, no backup). Edit is the same page.
- **Search:** `Ctrl K` finds names, IPs and findings. The full page also searches the current configurations, with secrets masked.
- **Settings:** one list, without groups.

Filters live in the URL. Tables scroll inside their own container on mobile.
User, credential, routine, alert and SFTP forms are still rendered by Go, with the same palette.

## Interaction and accessibility

Keep actions at least 44px on touch surfaces. Use SVG navigation icons with visible
labels, explicit filter names and visible focus outlines. Modal and mobile navigation
trap keyboard focus, close on Escape and restore focus to their trigger. Keep content
behind the open mobile navigation inert. Status always includes text as well as color.
Respect reduced motion and keep failures visible with retry or inline feedback.

## Verification

Run frontend lint, tests and production build, plus `go test ./...` for template and
backend compatibility. Review every changed screen at 1440 and 360px, dark and light. Browser API fixtures belong
only in temporary review scripts; production components always use the real API.
