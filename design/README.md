# Design

Bulto's designs in Elyx (`.elyx`). The Elyx project is the whole repository
(`elyx.json` at the root), so designs can use the React components in
`resources/js/components`, the images in `resources/images` and `public`, and the
fonts in `design/fonts`.

| Folder        | What goes there                                              |
| ------------- | ------------------------------------------------------------ |
| `tokens/`     | Shared colors, sizes, numbers and strings, one file per kind |
| `components/` | Reusable pieces: buttons, fields, badges, cards, rows        |
| `blocks/`     | Sections built from components: sidebar, grid, cart          |
| `screens/`    | One full screen per file, named after the screen             |
| `images/`     | New images and icons for the designs                         |
| `fonts/`      | Font files (Geist, Geist Mono)                               |

`index.elyx` is the design system overview: colors, typography, sizes, controls
and blocks, in dark (the base) and in light.

Imports without `./` resolve from the repository root, for example
`import "design/tokens/colors.elyx" as color`.
