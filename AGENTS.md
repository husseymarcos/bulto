# Bulto

Laravel for Go (`go.laravel.com`) + Inertia React/TS/Tailwind.

- Installed framework docs: `go list -m -f '{{.Dir}}/docs' go.laravel.com`
- Check your changes: `scripts/check`, or `scripts/check frontend` / `scripts/check go [PKG]`. It formats, lints, vets and tests, prints one line per step and the log of what failed, and exits non-zero on a failure, so don't pipe it.
- Any other build or whole-app Go command: put `scripts/heavy` in front, as in `scripts/heavy go build -trimpath -o ~/.cache/bulto-out/bulto .`. Unqueued builds have run this machine out of memory. Write binaries under `~/.cache`, never `/tmp`, which is a small RAM disk.
- Join screenshots for a before and after: `node scripts/side-by-side.mjs OUT.png BEFORE.png AFTER.png`. Pillow, ImageMagick and ffmpeg are not installed.
- PR body: `## Summary` is the first line. A label or ranking the user wants "at the top" goes on the first line under it, because a hook rejects anything above.
- Deploy: every merge to `main` ships to production (bulbasaur) through Solarbeam (`husseymarcos/solarbeam`) once CI passes. Manual Kamal needs the SSH host alias `bulbasaur` and Kamal 2.12: bulbasaur's kamal-proxy v0.9.2 rejects 2.13+.
