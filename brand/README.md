# Inferion — Brand identity v1.0.0

**Independent nodes. Collective intelligence.**

Descriptor: Distributed AI Inference Infrastructure.

## Identity
The canonical mark combines three indigo/violet compute pillars and a cyan orbital network. The wordmark uses original geometric vector paths. Use the name **Inferion**, not INFERION except in display headings. The assets are a clean vector reconstruction of the approved visual concept, not a pixel trace of the concept board.

## Assets and usage
- `svg/logo-dark-background.svg`: full color logo for dark surfaces; `logo-light-background.svg` for light surfaces.
- `symbol.svg`: standalone icon; use monochrome variants for one-color printing and tray glyphs.
- `app-icon.svg`: rounded dark application icon. PNG and Windows ICO derivatives are included in the downloadable brand kit.
- Keep the aspect ratio; leave clear space at least 1/8 of the symbol height. Minimum recommended full lockup width 160px; use symbol-only below that. At 16–24px use the simplified/mono tray glyph when needed.
- Use SVG for web, PNG for bitmap-only contexts, ICO for Windows resources. Avoid stretching, rotating, recoloring arbitrarily, or adding excessive glow.

## Design system
| Token | Hex | Role |
|---|---|---|
| Deep Indigo | #4338CA | Primary brand, actions |
| Violet | #8B5CF6 | Accents, compute pillars |
| Cyan | #22D3EE | Network connections and emphasis |
| Graphite | #0B0F1A | Dark brand canvas |
| Soft Light | #E5E7F0 | Text on dark |
| Ink | #111827 | Text on light |

Use Inter if available, then Segoe UI, Arial, sans-serif. Headings 32–48px/700, section headings 24–32px/600, body 14–16px/400, interface labels 12–14px/500. Keep semantic warning/error/success colors independent of brand accents. Maintain WCAG AA contrast and visible focus; cyan on white is not a body-text color. Dark promotional surfaces do not require all application screens to be dark.

## Platform
The canonical identity applies to GitHub, documentation, Web Portal, Desktop, Launcher, Installer and distribution packaging. Do not substitute three generic bars for the orbital mark. UI changes must not alter RPC, update signing, model execution, telemetry meaning, or production behavior. Rebuild, test and verify signed artifacts through the normal release pipeline before distributing new binaries.

## Asset maintenance
This directory is the canonical source. The SVG copies in the web public directory and Desktop frontend are checked-in runtime assets: synchronize them whenever the master changes. The portal and current Desktop frontend use the new identity at source level. Existing PNG/ICO resources, legacy UI, launcher, installer and published binaries are migration targets, not evidence of a completed rollout.

## Name and marks
Apache-2.0 section 6 does not grant trademark rights except as described in that section. Do not imply endorsement or official affiliation; use distinct branding for independent distributions. No trademark registration or clearance is asserted here. The policy does not revoke existing source-code license rights.

## Claims
Use accurate development status. Do not claim production readiness, vendor sponsorship, or unmeasured performance. The reference concept board is visual inspiration only; any illustrative product or vendor claims on it are not approved marketing copy.
