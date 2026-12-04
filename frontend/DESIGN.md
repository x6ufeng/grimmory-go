# Library visual system

This is a web app, not a native Apple client. The restyle follows Apple Human
Interface principles (accessibility, typography, layout, color, writing, dark
appearance, sidebars, search, and settings) and translates them to Angular and
CSS. It does not imitate iOS chrome, SF Symbols as a system font, or Apple Pay.

The subject is a personal ebook library: quiet chrome, typographic content,
covers and titles first.

## Tokens

### Color

Ink indigo is the single accent, used for primary actions, the selected sidebar
ribbon, and focus rings. Surfaces are cool linen paper, not cream and not a
neutral admin gray.

| Role | Light | Dark | Contrast (body on surface) |
| --- | --- | --- | --- |
| Page / paper | `#F2F3F0` | `#1C1C1A` | — |
| Card / elevated | `#FAFAF8` | `#222220` | — |
| App / sidebar | linen 100 / 150 mix | `#161615` | — |
| Ink / body text | `#1A1A18` (linen 950) | `#EDEDE8` | 15.7:1 light, 14.5:1 dark |
| Secondary text | `#55564F` | `#B4B4AE` | 6.7:1 light, 8.7:1 dark |
| Muted text | `#6E6F69` | `#8A8A84` | 4.6:1 light, ≥4.5:1 dark |
| Accent | `#2A4A6B` | `#8BA4C4` | 8.2:1 light, 7.1:1 dark |
| Accent on accent | `#FFFFFF` on `#2A4A6B` | `#111F30` on `#8BA4C4` | 9.2:1 / 6.5:1 |
| Danger | existing red scale | existing red scale | status only |

`prefers-contrast: more` further darkens light text and lightens dark secondary
text, and strengthens borders. Appearance follows the system setting by default
(`appearancePreference: system`), with an in-app light/dark override kept for
self-hosted browsers that may not match the reading environment.

### Type

- **Chrome / UI:** Inter plus a Chinese system stack (`PingFang SC`, `Noto Sans SC`, `Source Han Sans SC`). Root size is `100%` so the browser or OS text size is honored.
- **Content / titles:** Iowan Old Style / Palatino / Songti SC / Noto Serif SC. Used on cover placeholders and sign-in / first-run titles.
- Scale: `xs` 0.6563rem, `sm` 0.7656rem, `base` 0.875rem (14px at a 16px root, above the 13 pt desktop default and the 10 pt minimum), `lg` 0.9844rem. Weights stay at regular and above; light/thin are avoided for UI text.

### Layout

Desktop is a leading sidebar plus a searchable content pane. The sidebar can be
resized or collapsed, and hides itself in the compact (phone) shell, where row
height is 2.75rem (44px). Search stays in the primary toolbar.

```
+----------+----------------------------------+
| wordmark |  toolbar: search ........ actions |
| Library  +----------------------------------+
| shelves  |                                  |
| authors  |   cover grid                     |
| settings |                                  |
+----------+----------------------------------+
```

### Signature

A 3px ink “bookmark ribbon” on the selected sidebar row — the one element that
belongs to a library of physical books. Everything around it stays quiet.
Covers and serif titles carry the personality in the content layer.

### Motion

Existing transitions stay short. `prefers-reduced-motion: reduce` already
collapses animation and transition durations.
