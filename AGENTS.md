# Bulto

Laravel for Go (`go.laravel.com`) + Inertia React/TS/Tailwind.

- Installed framework docs: `go list -m -f '{{.Dir}}/docs' go.laravel.com`
- Verify: `go test -trimpath ./...`, `go vet -trimpath ./...` (without `-trimpath`, every new worktree recompiles the whole app), `gofmt -w .`, `npm run types:check`, `npm run check`, `npm test`, `npm run build`
- Deploy: every merge to `main` ships to production (bulbasaur) through Solarbeam (`husseymarcos/solarbeam`) once CI passes. Manual Kamal needs the SSH host alias `bulbasaur` and Kamal 2.12: bulbasaur's kamal-proxy v0.9.2 rejects 2.13+.
