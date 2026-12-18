# Tokens

Values shared by every design, one file per kind: `colors.elyx`, `sizes.elyx`,
`numbers.elyx`, `strings.elyx`.

The app's palette lives in `resources/css/app.css`: neutrals with `light-dark()`,
a single emerald accent, and red only for destructive actions. Values without a
context are the dark theme's (the project uses `baseAppearance: dark`); the light
theme's go under `@context(appearance=light)`.
