package tests_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
)

func repoRoot(t *testing.T) string {
	t.Helper()
	wd, err := os.Getwd()
	if err != nil {
		t.Fatalf("getwd: %v", err)
	}
	dir := wd
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			t.Fatalf("go.mod not found above %s", wd)
		}
		dir = parent
	}
}

func walkGoFiles(t *testing.T, root string, includeTests bool, fn func(path string, fset *token.FileSet, file *ast.File)) {
	t.Helper()
	fset := token.NewFileSet()
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		if !strings.HasSuffix(path, ".go") {
			return nil
		}
		if !includeTests && strings.HasSuffix(path, "_test.go") {
			return nil
		}
		file, parseErr := parser.ParseFile(fset, path, nil, parser.ParseComments)
		if parseErr != nil {
			t.Fatalf("parse %s: %v", path, parseErr)
		}
		fn(path, fset, file)
		return nil
	})
	if err != nil {
		t.Fatalf("walk %s: %v", root, err)
	}
}

func TestInternalCatalogPurity(t *testing.T) {
	root := repoRoot(t)
	catalogDir := filepath.Join(root, "internal", "catalog")

	forbiddenPrefixes := []string{
		"net/http",
		"database/sql",
		"go.laravel.com/",
		"app/",
	}

	walkGoFiles(t, catalogDir, false, func(path string, _ *token.FileSet, file *ast.File) {
		for _, imp := range file.Imports {
			unquoted, err := strconv.Unquote(imp.Path.Value)
			if err != nil {
				continue
			}
			for _, prefix := range forbiddenPrefixes {
				if unquoted == strings.TrimSuffix(prefix, "/") || strings.HasPrefix(unquoted, prefix) {
					t.Errorf("%s imports forbidden package %q (internal/catalog must stay pure Go with zero HTTP/DB/framework deps)", path, unquoted)
				}
			}
		}
	})
}

func TestNoFloatMoneyInDomainPackages(t *testing.T) {
	root := repoRoot(t)
	dirs := []string{
		filepath.Join(root, "internal", "catalog"),
		filepath.Join(root, "models"),
		filepath.Join(root, "buyervisit"),
		filepath.Join(root, "offers"),
		filepath.Join(root, "catalogwrite"),
		filepath.Join(root, "pricelists"),
	}

	for _, dir := range dirs {
		walkGoFiles(t, dir, false, func(path string, fset *token.FileSet, file *ast.File) {
			ast.Inspect(file, func(n ast.Node) bool {
				ident, ok := n.(*ast.Ident)
				if !ok {
					return true
				}
				if ident.Name == "float32" || ident.Name == "float64" {
					pos := fset.Position(ident.Pos())
					t.Errorf("%s:%d uses %s; money and domain pricing must use integer minor units (int64 cents)", path, pos.Line, ident.Name)
				}
				return true
			})
		})
	}
}

func TestModelSecretFieldsHiddenFromJSON(t *testing.T) {
	root := repoRoot(t)
	modelsDir := filepath.Join(root, "models")
	secretTokens := []string{"password", "remembertoken", "pinhash", "secret"}

	walkGoFiles(t, modelsDir, false, func(path string, fset *token.FileSet, file *ast.File) {
		ast.Inspect(file, func(n ast.Node) bool {
			st, ok := n.(*ast.StructType)
			if !ok {
				return true
			}
			for _, field := range st.Fields.List {
				for _, name := range field.Names {
					lower := strings.ToLower(name.Name)
					isSecret := false
					for _, tok := range secretTokens {
						if strings.Contains(lower, tok) {
							isSecret = true
							break
						}
					}
					if !isSecret {
						continue
					}
					if field.Tag == nil {
						pos := fset.Position(name.Pos())
						t.Errorf("%s:%d secret field %s must have json:\"-\" tag", path, pos.Line, name.Name)
						continue
					}
					rawTag, err := strconv.Unquote(field.Tag.Value)
					if err != nil {
						continue
					}
					if reflect.StructTag(rawTag).Get("json") != "-" {
						pos := fset.Position(name.Pos())
						t.Errorf("%s:%d secret field %s must have json:\"-\" tag (got %q)", path, pos.Line, name.Name, rawTag)
					}
				}
			}
			return true
		})
	})
}

func TestHandlersNeverValidateIntoModels(t *testing.T) {
	root := repoRoot(t)
	handlersDir := filepath.Join(root, "handlers")

	walkGoFiles(t, handlersDir, false, func(path string, fset *token.FileSet, file *ast.File) {
		ast.Inspect(file, func(n ast.Node) bool {
			idx, ok := n.(*ast.IndexExpr)
			if !ok {
				return true
			}
			sel, ok := idx.X.(*ast.SelectorExpr)
			if !ok || (sel.Sel.Name != "Validate" && sel.Sel.Name != "Bind") {
				return true
			}
			typeSel, ok := idx.Index.(*ast.SelectorExpr)
			if !ok {
				return true
			}
			pkgIdent, ok := typeSel.X.(*ast.Ident)
			if ok && pkgIdent.Name == "models" {
				pos := fset.Position(idx.Pos())
				t.Errorf("%s:%d validates/binds directly into models.%s; use a dedicated input struct", path, pos.Line, typeSel.Sel.Name)
			}
			return true
		})
	})
}

func TestWorkspaceHandlersResolveAccess(t *testing.T) {
	root := repoRoot(t)

	// Packages where every exported HTTP handler (including sub-resource packages) must call admin.ResolveAdmin.
	adminOnlyPkgs := []string{
		"handlers/products",
		"handlers/pricelists",
		"handlers/members",
		"handlers/imports",
		"handlers/brand",
		"handlers/company",
		"handlers/clients",
	}

	// Packages where every exported HTTP handler must call admin.Resolve or admin.ResolveAdmin.
	memberPkgs := []string{
		"handlers/dashboard",
		"handlers/links",
		"handlers/quotes",
		"handlers/analytics",
		"handlers/pricebook",
	}

	checkPkg := func(rel string, requireAdminOnly bool) {
		rootDir := filepath.Join(root, rel)
		err := filepath.WalkDir(rootDir, func(dir string, d fs.DirEntry, err error) error {
			if err != nil || !d.IsDir() {
				return err
			}
			entries, err := os.ReadDir(dir)
			if err != nil {
				return err
			}
			fset := token.NewFileSet()
			funcs := map[string]*ast.FuncDecl{}
			for _, entry := range entries {
				if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".go") || strings.HasSuffix(entry.Name(), "_test.go") {
					continue
				}
				path := filepath.Join(dir, entry.Name())
				file, err := parser.ParseFile(fset, path, nil, 0)
				if err != nil {
					t.Fatalf("parse %s: %v", path, err)
				}
				for _, decl := range file.Decls {
					fn, ok := decl.(*ast.FuncDecl)
					if ok && fn.Recv == nil {
						funcs[fn.Name.Name] = fn
					}
				}
			}

			var inspectFunc func(name string, visited map[string]bool) (resolve, resolveAdmin bool)
			inspectFunc = func(name string, visited map[string]bool) (resolve, resolveAdmin bool) {
				if visited[name] {
					return false, false
				}
				visited[name] = true
				fn, ok := funcs[name]
				if !ok || fn.Body == nil {
					return false, false
				}
				ast.Inspect(fn.Body, func(n ast.Node) bool {
					call, ok := n.(*ast.CallExpr)
					if !ok {
						return true
					}
					switch fun := call.Fun.(type) {
					case *ast.SelectorExpr:
						pkgIdent, ok := fun.X.(*ast.Ident)
						if !ok || pkgIdent.Name != "admin" {
							return true
						}
						if fun.Sel.Name == "Resolve" {
							resolve = true
						}
						if fun.Sel.Name == "ResolveAdmin" {
							resolveAdmin = true
						}
					case *ast.Ident:
						if _, exists := funcs[fun.Name]; exists {
							r, ra := inspectFunc(fun.Name, visited)
							resolve = resolve || r
							resolveAdmin = resolveAdmin || ra
						}
					}
					return true
				})
				return resolve, resolveAdmin
			}

			relPkg, _ := filepath.Rel(root, dir)
			for name, fn := range funcs {
				if !fn.Name.IsExported() || !isWebHandler(fn) {
					continue
				}
				callsResolve, callsResolveAdmin := inspectFunc(name, map[string]bool{})
				if requireAdminOnly && !callsResolveAdmin {
					t.Errorf("%s: handler %s must call admin.ResolveAdmin(r)", relPkg, name)
				}
				if !requireAdminOnly && !callsResolve && !callsResolveAdmin {
					t.Errorf("%s: handler %s must call admin.Resolve(r) or admin.ResolveAdmin(r)", relPkg, name)
				}
			}
			return nil
		})
		if err != nil {
			t.Fatalf("walk %s: %v", rootDir, err)
		}
	}

	for _, pkg := range adminOnlyPkgs {
		checkPkg(pkg, true)
	}
	for _, pkg := range memberPkgs {
		checkPkg(pkg, false)
	}
}

func isWebHandler(fn *ast.FuncDecl) bool {
	if fn.Type.Params == nil || len(fn.Type.Params.List) != 1 {
		return false
	}
	if fn.Type.Results == nil || len(fn.Type.Results.List) != 1 {
		return false
	}
	paramStar, ok := fn.Type.Params.List[0].Type.(*ast.StarExpr)
	if !ok {
		return false
	}
	paramSel, ok := paramStar.X.(*ast.SelectorExpr)
	if !ok || paramSel.Sel.Name != "Request" {
		return false
	}
	resStar, ok := fn.Type.Results.List[0].Type.(*ast.StarExpr)
	if !ok {
		return false
	}
	resSel, ok := resStar.X.(*ast.SelectorExpr)
	return ok && resSel.Sel.Name == "Response"
}

func TestRegistrationsComplete(t *testing.T) {
	root := repoRoot(t)

	t.Run("migrations", func(t *testing.T) {
		migDir := filepath.Join(root, "database", "migrations")
		var defined []string
		var registered []string

		walkGoFiles(t, migDir, false, func(path string, _ *token.FileSet, file *ast.File) {
			if filepath.Base(path) == "migrations.go" {
				ast.Inspect(file, func(n ast.Node) bool {
					kv, ok := n.(*ast.KeyValueExpr)
					if !ok {
						return true
					}
					key, ok := kv.Key.(*ast.Ident)
					if !ok || key.Name != "Run" {
						return true
					}
					if val, ok := kv.Value.(*ast.Ident); ok {
						registered = append(registered, val.Name)
					}
					return true
				})
				return
			}
			for _, decl := range file.Decls {
				fn, ok := decl.(*ast.FuncDecl)
				if !ok || fn.Recv != nil {
					continue
				}
				if fn.Type.Params != nil && len(fn.Type.Params.List) == 1 &&
					fn.Type.Results != nil && len(fn.Type.Results.List) == 1 {
					if sel, ok := fn.Type.Params.List[0].Type.(*ast.SelectorExpr); ok && sel.Sel.Name == "Context" {
						defined = append(defined, fn.Name.Name)
					}
				}
			}
		})

		for _, name := range defined {
			if !slices.Contains(registered, name) {
				t.Errorf("migration function %s is not registered in database/migrations/migrations.go migrations.All", name)
			}
		}
	})

	t.Run("jobs", func(t *testing.T) {
		jobsDir := filepath.Join(root, "jobs")
		var defined []string
		var registered []string

		walkGoFiles(t, jobsDir, false, func(path string, _ *token.FileSet, file *ast.File) {
			if filepath.Base(path) == "jobs.go" {
				ast.Inspect(file, func(n ast.Node) bool {
					comp, ok := n.(*ast.CompositeLit)
					if !ok {
						return true
					}
					if ident, ok := comp.Type.(*ast.Ident); ok {
						registered = append(registered, ident.Name)
					}
					return true
				})
				return
			}
			for _, decl := range file.Decls {
				fn, ok := decl.(*ast.FuncDecl)
				if !ok || fn.Recv == nil || fn.Name.Name != "Handle" || len(fn.Recv.List) == 0 {
					continue
				}
				switch rt := fn.Recv.List[0].Type.(type) {
				case *ast.Ident:
					defined = append(defined, rt.Name)
				case *ast.StarExpr:
					if ident, ok := rt.X.(*ast.Ident); ok {
						defined = append(defined, ident.Name)
					}
				}
			}
		})

		for _, name := range defined {
			if !slices.Contains(registered, name) {
				t.Errorf("job %s implements Handle but is not registered in jobs/jobs.go jobs.All", name)
			}
		}
	})

	t.Run("listeners", func(t *testing.T) {
		listenersDir := filepath.Join(root, "listeners")
		var defined []string
		var registered []string

		walkGoFiles(t, listenersDir, false, func(path string, _ *token.FileSet, file *ast.File) {
			if filepath.Base(path) == "listeners.go" {
				ast.Inspect(file, func(n ast.Node) bool {
					call, ok := n.(*ast.CallExpr)
					if !ok || len(call.Args) == 0 {
						return true
					}
					if ident, ok := call.Args[0].(*ast.Ident); ok {
						registered = append(registered, ident.Name)
					}
					return true
				})
				return
			}
			for _, decl := range file.Decls {
				fn, ok := decl.(*ast.FuncDecl)
				if !ok || fn.Recv != nil || !fn.Name.IsExported() {
					continue
				}
				if strings.HasPrefix(fn.Name.Name, "Handle") {
					defined = append(defined, fn.Name.Name)
				}
			}
		})

		for _, name := range defined {
			if !slices.Contains(registered, name) {
				t.Errorf("listener %s is not registered in listeners/listeners.go listeners.All", name)
			}
		}
	})
}

func TestInertiaPagesExist(t *testing.T) {
	root := repoRoot(t)
	handlersDir := filepath.Join(root, "handlers")
	pagesDir := filepath.Join(root, "resources", "js", "pages")

	walkGoFiles(t, handlersDir, false, func(path string, fset *token.FileSet, file *ast.File) {
		ast.Inspect(file, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok || len(call.Args) < 1 {
				return true
			}
			sel, ok := call.Fun.(*ast.SelectorExpr)
			if !ok || sel.Sel.Name != "Render" {
				return true
			}
			pkgIdent, ok := sel.X.(*ast.Ident)
			if !ok || pkgIdent.Name != "inertia" {
				return true
			}
			lit, ok := call.Args[0].(*ast.BasicLit)
			if !ok || lit.Kind != token.STRING {
				return true
			}
			pageName, err := strconv.Unquote(lit.Value)
			if err != nil {
				return true
			}
			expected := filepath.Join(pagesDir, filepath.FromSlash(pageName)+".tsx")
			if _, err := os.Stat(expected); err != nil {
				pos := fset.Position(call.Pos())
				t.Errorf("%s:%d renders Inertia page %q, but %s does not exist", path, pos.Line, pageName, expected)
			}
			return true
		})
	})
}

func TestNoDeprecatedTailwindV3Utilities(t *testing.T) {
	root := repoRoot(t)

	for _, legacy := range []string{"tailwind.config.js", "tailwind.config.ts", "tailwind.config.mjs", "tailwind.config.cjs"} {
		if _, err := os.Stat(filepath.Join(root, legacy)); err == nil {
			t.Errorf("%s exists; Tailwind CSS v4 tokens belong in resources/css/app.css", legacy)
		}
	}

	deprecated := regexp.MustCompile(`\b(?:bg-opacity-\d+|text-opacity-\d+|border-opacity-\d+|flex-shrink-(?:0|\d+)|flex-grow-(?:0|\d+))\b`)
	for _, sub := range []string{filepath.Join(root, "resources", "js"), filepath.Join(root, "resources", "css")} {
		err := filepath.WalkDir(sub, func(path string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return err
			}
			ext := filepath.Ext(path)
			if ext != ".ts" && ext != ".tsx" && ext != ".css" {
				return nil
			}
			data, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			if match := deprecated.FindString(string(data)); match != "" {
				t.Errorf("%s uses deprecated Tailwind v3 utility %q; use Tailwind v4 equivalents", path, match)
			}
			return nil
		})
		if err != nil {
			t.Fatalf("walk %s: %v", sub, err)
		}
	}
}

func TestHandlersUseStandardCRUDVerbs(t *testing.T) {
	root := repoRoot(t)
	handlersDir := filepath.Join(root, "handlers")

	standardVerbs := map[string]bool{
		"Index":   true,
		"Create":  true,
		"Store":   true,
		"Show":    true,
		"Edit":    true,
		"Update":  true,
		"Destroy": true,
	}

	// Legacy non-CRUD handlers already shipped before this guard was added.
	// Do not add new entries; extract a sub-resource package with a CRUD verb instead.
	legacyAllowed := map[string]bool{
		"handlers/catalog/catalog.go:Unlock":           true,
		"handlers/catalog/events.go:RecordEvent":       true,
		"handlers/verification/verification.go:Notice": true,
		"handlers/verification/verification.go:Resend": true,
		"handlers/verification/verification.go:Verify": true,
	}

	walkGoFiles(t, handlersDir, false, func(path string, _ *token.FileSet, file *ast.File) {
		rel, _ := filepath.Rel(root, path)
		rel = filepath.ToSlash(rel)
		for _, decl := range file.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || fn.Recv != nil || !fn.Name.IsExported() || !isWebHandler(fn) {
				continue
			}
			if standardVerbs[fn.Name.Name] || legacyAllowed[rel+":"+fn.Name.Name] {
				continue
			}
			t.Errorf("%s: exported handler %s is not a standard CRUD verb (Index/Create/Store/Show/Edit/Update/Destroy); extract a focused sub-resource package instead", rel, fn.Name.Name)
		}
	})
}
