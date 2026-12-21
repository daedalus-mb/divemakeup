# Dive Makeup Design System (`Glacier Fluent`)

## 1. Direction

Dive Makeup is a calm, light-first desktop companion built on **MyGo v1.0 Native GPU UI**. v0.4.2 replaces the old
3D "glass orb" look with **Glacier Fluent**, a hybrid of three materials, each used where it does its job best:

| Surface | Material | Why |
| --- | --- | --- |
| Illustrations (Onboarding, empty states, practice sheets) and sidebar icons | **Fluent 2 flat-layered color art** | Crisp at any size, warm, light/dark-neutral |
| Floating layers on the user's desktop (LiveBar, QuickInput, menus) | **Liquid Glass** via `plugins/glass` (falls back to opaque when the OS reduces transparency) | Reads as part of the OS, never a heavy box |
| Control Center, Onboarding window, Replay, Sandbox | **Solid ceramic**: white cards, 1px hairlines | Long reading sessions need contrast, not translucency |

The brand character is **Dive**, a flat two-tone blue mascot (sky `#38BDF8` → cobalt `#2563EB`). It appears in every
illustration and, painted live on the GPU, as the LiveBar status mascot whose face follows the session state. There is
no 3D shading, specular highlight or glass sphere anywhere.

## 2. Principles

- **Few, larger words.** Four type tiers only: Display 26 (page titles) · Title 16 (section/card titles) · Body 14 ·
  Caption 12 (status pills and keycaps only). Nothing smaller than 12. No engineering jargon in labels.
- **One container per idea.** Resting cards declare elevation with a hairline border only (no ghost shadow). Shadows
  are reserved for things that float or are selected.
- **Progressive disclosure.** Each page leads with its primary action; advanced fields sit below.
- **Every empty state is designed.** Replay without steps, missing permission, offline mode all show Dive + one line.
- **Motion with a purpose.** A 160 ms ease-out on state changes (hover, selection, progress) and one 260 ms page entrance
  (fade + 6px rise) when a Control Center tab or Onboarding step changes. The mascot bobs, blinks and breathes; all of
  it freezes under OS or in-app Reduce Motion (opacity still cross-fades).

## 3. Tokens (`internal/ui/theme.go`)

| Token | Light | Dark | Role |
| --- | --- | --- | --- |
| `Canvas` | `#F5F8FC` | `#0D1424` | Window background |
| `Sidebar` | `#EEF3FA` | `#101A2D` | Control Center navigation |
| `Surface` | `#FFFFFF` | `#152036` | Cards, inputs |
| `Border` | `#E1E8F2` | `#22314C` | 1px hairlines |
| `InkPrimary` / `InkSecondary` / `InkMuted` | `#0E1A33` / `#46566E` / `#5B6B82` | `#F3F6FB` / `#C5D0E0` / `#9AA9C0` | Text tiers |
| `Accent` | `#2563EB` | `#60A5FA` | Primary actions, selection |
| `Status OK / Warn / Danger` | `#059669` / `#D97706` / `#DC2626` | `#34D399` / `#FBBF24` / `#F87171` | Always paired with text |

Mascot moods (`internal/ui/orb.go`): idle = blue + happy arcs · listening = teal + open eyes + smile + breathing halo ·
acting = amber + open eyes · safety stop = red + alert dots · paused/stopped = slate + sleepy lines.

## 4. Surfaces

1. **LiveBar (`520×66`)**: Liquid Glass capsule, Dive mascot + status (drag handle), one primary pill, Stop, Ask, `•••`.
2. **Control Center (`920×640`)**: 236px sidebar with Fluent color icons, Display-size page titles, full-width segmented
   sub-navigation, 2×2 equal provider tiles, sticky footer with Close / Save.
3. **Onboarding (`680×600`)**: progress segments, a Dive illustration per step, one headline, one sentence, one primary CTA.
4. **QuickInput (`540×108`)**: pill-shaped Liquid Glass command bar with round send button.
5. **Replay (`640×360`)** and **Practice Sandbox (`860×580`)**: illustrated empty state; practice sheets show their art in
   a region that never overlaps a graded target.
6. **Isolated approval (`dive-approval`)**: intentionally keeps a distinct dark "security slate + amber" identity so a
   model-driven overlay can never imitate it.

## 5. Assets (`internal/ui/assets`, ~1.6 MB)

Original Clean-Room art generated for this project (`MITNC-1.0`, `LicenseRef-MITNC-1.0`, Source-Available; historical releases `v0.2.0`–`v0.7.6` remain under Apache-2.0) with GPT Image 2.5 via the maintainer's image gateway,
then trimmed and stored as full-RGBA PNG (palette quantisation visibly banded the gradients). Decoded lazily and never
load-bearing for any control or safety path. No third-party logos are used; providers are shown with original glyphs.

## 6. Accessibility, Motion & Security Invariants

- Body text ≥ 4.5:1 contrast in both themes; status is never color-only.
- Every animation respects `Painter.ReduceMotion()` and the in-app Reduce Motion toggle.
- `plugins/glass` degrades to opaque surfaces when the OS reduces transparency.
- All `AGENTS.md` boundaries (Zero-MyGo core, M1 read-only AST gates, `SetContentProtection(true)` plus capture-side
  exclusion, UI main-thread Signal writes) are unchanged by this redesign.
