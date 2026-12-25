package klinechart

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

const (
	moduleImportPrefix   = "github.com/shenjing023/KLineChart-nsgo/"
	internalImportPrefix = moduleImportPrefix + "internal/"
	modelImportPath      = moduleImportPrefix + "model"
)

type internalBoundaryRule struct {
	allowedInternal map[string]bool
	allowedExternal map[string]bool
}

var internalBoundaryMatrix = map[string]internalBoundaryRule{
	"internal/gfx":  {},
	"internal/data": {},
	"internal/compute": {
		allowedInternal: map[string]bool{
			"internal/data": true,
		},
	},
	"internal/scene": {
		allowedInternal: map[string]bool{
			"internal/data":    true,
			"internal/compute": true,
		},
	},
	"internal/interact": {
		allowedInternal: map[string]bool{
			"internal/data":  true,
			"internal/scene": true,
			"internal/gfx":   true,
		},
	},
	"internal/raster": {
		allowedInternal: map[string]bool{
			"internal/gfx": true,
		},
		allowedExternal: map[string]bool{
			"golang.org/x/image": true,
		},
	},
	"internal/render": {
		allowedInternal: map[string]bool{
			"internal/gfx":      true,
			"internal/data":     true,
			"internal/compute":  true,
			"internal/scene":    true,
			"internal/interact": true,
			"internal/raster":   true,
		},
		allowedExternal: map[string]bool{
			"github.com/nsgo-dev/nsgo/core": true,
		},
	},
}

func importAllowedExternal(importPath string, allowed map[string]bool) bool {
	for prefix := range allowed {
		if importPath == prefix || strings.HasPrefix(importPath, prefix+"/") {
			return true
		}
	}
	return false
}

func TestArchitectureBoundaries(t *testing.T) {
	t.Run("ModelLeafPackageStdlibOnly", func(t *testing.T) {
		fset := token.NewFileSet()
		err := filepath.WalkDir("model", func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return nil
			}
			f, err := parser.ParseFile(fset, path, nil, parser.ImportsOnly)
			if err != nil {
				return err
			}
			for _, imp := range f.Imports {
				importPath, err := strconv.Unquote(imp.Path.Value)
				if err != nil {
					return err
				}
				if strings.Contains(importPath, ".") {
					t.Errorf("%s imports non-stdlib package %q; model must remain zero-dependency", filepath.ToSlash(path), importPath)
				}
			}
			return nil
		})
		if err != nil {
			t.Fatalf("walk model: %v", err)
		}
	})

	t.Run("InternalPackageDependencyMatrix", func(t *testing.T) {
		entries, err := os.ReadDir("internal")
		if err != nil {
			t.Fatalf("read internal dir: %v", err)
		}
		fset := token.NewFileSet()
		for _, entry := range entries {
			if !entry.IsDir() {
				continue
			}
			pkgDir := "internal/" + entry.Name()
			rule, ok := internalBoundaryMatrix[pkgDir]
			if !ok {
				t.Errorf("unregistered internal package %q; add it to internalBoundaryMatrix", pkgDir)
				continue
			}
			err := filepath.WalkDir(filepath.FromSlash(pkgDir), func(path string, d fs.DirEntry, err error) error {
				if err != nil {
					return err
				}
				if d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
					return nil
				}
				f, err := parser.ParseFile(fset, path, nil, parser.ImportsOnly)
				if err != nil {
					return err
				}
				for _, imp := range f.Imports {
					importPath, err := strconv.Unquote(imp.Path.Value)
					if err != nil {
						return err
					}
					if !strings.Contains(importPath, ".") {
						continue
					}
					if strings.HasPrefix(importPath, internalImportPrefix) {
						rel := strings.TrimPrefix(importPath, moduleImportPrefix)
						if rel == pkgDir || strings.HasPrefix(rel, pkgDir+"/") {
							continue
						}
						if !rule.allowedInternal[rel] {
							t.Errorf("%s imports disallowed internal package %q", filepath.ToSlash(path), importPath)
						}
						continue
					}
					if importPath == modelImportPath {
						continue
					}
					if strings.HasPrefix(importPath, moduleImportPrefix) || importPath == strings.TrimSuffix(moduleImportPrefix, "/") {
						t.Errorf("%s imports disallowed module package %q", filepath.ToSlash(path), importPath)
						continue
					}
					if !importAllowedExternal(importPath, rule.allowedExternal) {
						t.Errorf("%s imports disallowed external package %q", filepath.ToSlash(path), importPath)
					}
				}
				return nil
			})
			if err != nil {
				t.Fatalf("walk %s: %v", pkgDir, err)
			}
		}
	})

	t.Run("HostsDoNotImportInternal", func(t *testing.T) {
		fset := token.NewFileSet()
		for _, dir := range []string{"examples", "cmd"} {
			err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
				if err != nil {
					return err
				}
				if d.IsDir() || !strings.HasSuffix(path, ".go") {
					return nil
				}
				f, err := parser.ParseFile(fset, path, nil, parser.ImportsOnly)
				if err != nil {
					return err
				}
				for _, imp := range f.Imports {
					importPath, err := strconv.Unquote(imp.Path.Value)
					if err != nil {
						return err
					}
					if strings.HasPrefix(importPath, internalImportPrefix) {
						t.Errorf("%s imports internal package %q; host apps must use only the public klinechart API", filepath.ToSlash(path), importPath)
					}
				}
				return nil
			})
			if err != nil {
				t.Fatalf("walk %s: %v", dir, err)
			}
		}
	})

	t.Run("AgentsDocLinksExist", func(t *testing.T) {
		raw, err := os.ReadFile("AGENTS.md")
		if err != nil {
			t.Fatalf("read AGENTS.md: %v", err)
		}
		linkRe := regexp.MustCompile(`\]\(([^)#]+)(?:#[^)]+)?\)`)
		matches := linkRe.FindAllStringSubmatch(string(raw), -1)
		if len(matches) == 0 {
			t.Fatal("AGENTS.md contains no markdown links")
		}
		for _, m := range matches {
			target := strings.TrimSpace(m[1])
			if target == "" || strings.HasPrefix(target, "http://") || strings.HasPrefix(target, "https://") {
				continue
			}
			if _, err := os.Stat(filepath.FromSlash(target)); err != nil {
				t.Errorf("AGENTS.md links to missing path %q: %v", target, err)
			}
		}
	})

	t.Run("DocsRelativeLinksExist", func(t *testing.T) {
		linkRe := regexp.MustCompile(`\]\(([^)]+)\)`)
		err := filepath.WalkDir(".", func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() {
				name := d.Name()
				if name == ".git" || name == "Microsoft" || name == "node_modules" || name == "_repo_export" || filepath.ToSlash(path) == "docs/archive" {
					return filepath.SkipDir
				}
				return nil
			}
			if !strings.HasSuffix(strings.ToLower(d.Name()), ".md") {
				return nil
			}
			raw, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			for _, m := range linkRe.FindAllStringSubmatch(string(raw), -1) {
				target := strings.TrimSpace(m[1])
				if target == "" || strings.HasPrefix(target, "#") {
					continue
				}
				if i := strings.IndexAny(target, " \t"); i >= 0 {
					target = target[:i]
				}
				target = strings.Trim(target, "<>")
				if target == "" || strings.Contains(target, "://") || strings.HasPrefix(target, "mailto:") || strings.HasPrefix(target, "tel:") || strings.HasPrefix(target, "data:") {
					continue
				}
				if i := strings.IndexByte(target, '#'); i >= 0 {
					target = target[:i]
				}
				if target == "" {
					continue
				}
				resolved := filepath.FromSlash(target)
				if !filepath.IsAbs(resolved) && !strings.HasPrefix(target, "/") {
					resolved = filepath.Join(filepath.Dir(path), resolved)
				}
				if strings.HasPrefix(target, "/") {
					resolved = filepath.FromSlash(strings.TrimPrefix(target, "/"))
				}
				if _, err := os.Stat(resolved); err != nil {
					t.Errorf("%s links to missing path %q (resolved %q): %v", filepath.ToSlash(path), target, filepath.ToSlash(resolved), err)
				}
			}
			return nil
		})
		if err != nil {
			t.Fatalf("walk markdown files: %v", err)
		}
	})

	t.Run("TestFileNamingContract", func(t *testing.T) {
		versionPrefixRe := regexp.MustCompile(`^v\d+_.*_test\.go$`)
		err := filepath.WalkDir(".", func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() {
				name := d.Name()
				if name == ".git" || name == "Microsoft" {
					return filepath.SkipDir
				}
				return nil
			}
			base := d.Name()
			if !strings.HasSuffix(base, "_test.go") {
				return nil
			}
			if versionPrefixRe.MatchString(base) {
				t.Errorf("%s uses version-prefixed test filename; name tests by domain (<domain>_test.go)", filepath.ToSlash(path))
			}
			if strings.HasSuffix(base, "_followup_test.go") {
				t.Errorf("%s uses temporary _followup_test.go suffix; use <domain>_test.go or <domain>_regression_test.go", filepath.ToSlash(path))
			}
			return nil
		})
		if err != nil {
			t.Fatalf("walk repo for test naming check: %v", err)
		}
	})

	t.Run("DocsTopLevelWhitelist", func(t *testing.T) {
		allowedFiles := map[string]bool{
			"API-STABILITY.md": true,
			"COMPATIBILITY.md": true,
			"INTEGRATION.md":   true,
			"PERFORMANCE.md":   true,
		}
		allowedDirs := map[string]bool{
			"adr":         true,
			"archive":     true,
			"plans":       true,
			"screenshots": true,
		}
		entries, err := os.ReadDir("docs")
		if err != nil {
			t.Fatalf("read docs dir: %v", err)
		}
		for _, entry := range entries {
			name := entry.Name()
			if entry.IsDir() {
				if !allowedDirs[name] {
					t.Errorf("docs/%s is not an allowed subdirectory", name)
				}
				continue
			}
			if !allowedFiles[name] {
				t.Errorf("docs/%s is not an allowed top-level baseline doc; move process docs to docs/plans or docs/archive", name)
			}
		}
	})

	t.Run("CorePackagesNoNetworkImports", func(t *testing.T) {
		fset := token.NewFileSet()
		checkFile := func(path string) {
			f, err := parser.ParseFile(fset, path, nil, parser.ImportsOnly)
			if err != nil {
				t.Errorf("parse %s: %v", filepath.ToSlash(path), err)
				return
			}
			for _, imp := range f.Imports {
				importPath, err := strconv.Unquote(imp.Path.Value)
				if err != nil {
					t.Errorf("unquote import in %s: %v", filepath.ToSlash(path), err)
					continue
				}
				if importPath == "net" || strings.HasPrefix(importPath, "net/") {
					t.Errorf("%s imports network package %q; chart core must remain offline", filepath.ToSlash(path), importPath)
				}
			}
		}
		rootEntries, err := os.ReadDir(".")
		if err != nil {
			t.Fatalf("read repo root: %v", err)
		}
		for _, entry := range rootEntries {
			if !entry.IsDir() && strings.HasSuffix(entry.Name(), ".go") && !strings.HasSuffix(entry.Name(), "_test.go") {
				checkFile(entry.Name())
			}
		}
		for _, dir := range []string{"model", "internal"} {
			err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
				if err != nil {
					return err
				}
				if d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
					return nil
				}
				checkFile(path)
				return nil
			})
			if err != nil {
				t.Fatalf("walk %s: %v", dir, err)
			}
		}
	})

	t.Run("PublicAPINoInternalTypes", func(t *testing.T) {
		fset := token.NewFileSet()
		entries, err := os.ReadDir(".")
		if err != nil {
			t.Fatalf("read repo root: %v", err)
		}
		for _, entry := range entries {
			name := entry.Name()
			if entry.IsDir() || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
				continue
			}
			f, err := parser.ParseFile(fset, name, nil, 0)
			if err != nil {
				t.Fatalf("parse %s: %v", name, err)
			}
			internalAliases := map[string]bool{}
			for _, imp := range f.Imports {
				importPath, err := strconv.Unquote(imp.Path.Value)
				if err != nil || !strings.HasPrefix(importPath, internalImportPrefix) {
					continue
				}
				alias := filepath.Base(importPath)
				if imp.Name != nil && imp.Name.Name != "_" && imp.Name.Name != "." {
					alias = imp.Name.Name
				}
				internalAliases[alias] = true
			}
			if len(internalAliases) == 0 {
				continue
			}
			var checkTypeExpr func(expr ast.Expr, context string)
			checkTypeExpr = func(expr ast.Expr, context string) {
				if expr == nil {
					return
				}
				switch e := expr.(type) {
				case *ast.SelectorExpr:
					if id, ok := e.X.(*ast.Ident); ok && internalAliases[id.Name] {
						pos := fset.Position(e.Pos())
						t.Errorf("%s:%d exported %s exposes internal type %s.%s", name, pos.Line, context, id.Name, e.Sel.Name)
					}
				case *ast.StarExpr:
					checkTypeExpr(e.X, context)
				case *ast.ArrayType:
					checkTypeExpr(e.Elt, context)
				case *ast.Ellipsis:
					checkTypeExpr(e.Elt, context)
				case *ast.MapType:
					checkTypeExpr(e.Key, context)
					checkTypeExpr(e.Value, context)
				case *ast.ChanType:
					checkTypeExpr(e.Value, context)
				case *ast.FuncType:
					if e.Params != nil {
						for _, field := range e.Params.List {
							checkTypeExpr(field.Type, context)
						}
					}
					if e.Results != nil {
						for _, field := range e.Results.List {
							checkTypeExpr(field.Type, context)
						}
					}
				case *ast.StructType:
					if e.Fields != nil {
						for _, field := range e.Fields.List {
							if len(field.Names) == 0 {
								checkTypeExpr(field.Type, context)
								continue
							}
							for _, n := range field.Names {
								if ast.IsExported(n.Name) {
									checkTypeExpr(field.Type, context+"."+n.Name)
									break
								}
							}
						}
					}
				case *ast.InterfaceType:
					if e.Methods != nil {
						for _, field := range e.Methods.List {
							if len(field.Names) == 0 || ast.IsExported(field.Names[0].Name) {
								checkTypeExpr(field.Type, context)
							}
						}
					}
				case *ast.IndexExpr:
					checkTypeExpr(e.X, context)
					checkTypeExpr(e.Index, context)
				case *ast.IndexListExpr:
					checkTypeExpr(e.X, context)
					for _, idx := range e.Indices {
						checkTypeExpr(idx, context)
					}
				}
			}
			for _, decl := range f.Decls {
				switch d := decl.(type) {
				case *ast.FuncDecl:
					if !ast.IsExported(d.Name.Name) {
						continue
					}
					if d.Recv != nil && len(d.Recv.List) > 0 && !receiverIsExported(d.Recv.List[0].Type) {
						continue
					}
					checkTypeExpr(d.Type, "func "+d.Name.Name)
				case *ast.GenDecl:
					for _, spec := range d.Specs {
						switch s := spec.(type) {
						case *ast.TypeSpec:
							if ast.IsExported(s.Name.Name) {
								checkTypeExpr(s.Type, "type "+s.Name.Name)
							}
						case *ast.ValueSpec:
							for _, n := range s.Names {
								if ast.IsExported(n.Name) {
									checkTypeExpr(s.Type, "value "+n.Name)
									break
								}
							}
						}
					}
				}
			}
		}
	})

	t.Run("ChartGetterNamingContract", func(t *testing.T) {
		fset := token.NewFileSet()
		entries, err := os.ReadDir(".")
		if err != nil {
			t.Fatalf("read repo root: %v", err)
		}
		for _, entry := range entries {
			name := entry.Name()
			if entry.IsDir() || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
				continue
			}
			f, err := parser.ParseFile(fset, name, nil, 0)
			if err != nil {
				t.Fatalf("parse %s: %v", name, err)
			}
			for _, decl := range f.Decls {
				fn, ok := decl.(*ast.FuncDecl)
				if !ok || fn.Recv == nil || len(fn.Recv.List) == 0 {
					continue
				}
				if receiverTypeName(fn.Recv.List[0].Type) != "Chart" {
					continue
				}
				if ast.IsExported(fn.Name.Name) && strings.HasPrefix(fn.Name.Name, "Get") {
					pos := fset.Position(fn.Pos())
					t.Errorf("%s:%d exported (*Chart).%s must omit Get prefix", name, pos.Line, fn.Name.Name)
				}
			}
		}
	})

	t.Run("DynamicChartCreationUsesUntracked", func(t *testing.T) {
		const (
			rootImport = "github.com/shenjing023/KLineChart-nsgo"
			coreImport = "github.com/nsgo-dev/nsgo/core"
		)
		fset := token.NewFileSet()
		for _, dir := range []string{"examples", "cmd"} {
			err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
				if err != nil {
					return err
				}
				if d.IsDir() || !strings.HasSuffix(path, ".go") {
					return nil
				}
				f, err := parser.ParseFile(fset, path, nil, 0)
				if err != nil {
					return err
				}
				var chartAliases, coreAliases map[string]bool
				for _, imp := range f.Imports {
					importPath, err := strconv.Unquote(imp.Path.Value)
					if err != nil {
						continue
					}
					switch importPath {
					case rootImport:
						if chartAliases == nil {
							chartAliases = map[string]bool{}
						}
						alias := "klinechart"
						if imp.Name != nil && imp.Name.Name != "_" && imp.Name.Name != "." {
							alias = imp.Name.Name
						}
						chartAliases[alias] = true
					case coreImport:
						if coreAliases == nil {
							coreAliases = map[string]bool{}
						}
						alias := "core"
						if imp.Name != nil && imp.Name.Name != "_" && imp.Name.Name != "." {
							alias = imp.Name.Name
						}
						coreAliases[alias] = true
					}
				}
				if len(chartAliases) == 0 || len(coreAliases) == 0 {
					return nil
				}
				var walk func(n ast.Node, dynamicDepth, untrackedDepth int)
				walk = func(n ast.Node, dynamicDepth, untrackedDepth int) {
					if n == nil {
						return
					}
					if call, ok := n.(*ast.CallExpr); ok {
						if sel, ok := call.Fun.(*ast.SelectorExpr); ok {
							if id, ok := sel.X.(*ast.Ident); ok {
								if coreAliases[id.Name] && sel.Sel.Name == "Dynamic" {
									for _, arg := range call.Args {
										walk(arg, dynamicDepth+1, untrackedDepth)
									}
									return
								}
								if coreAliases[id.Name] && sel.Sel.Name == "Untracked" {
									for _, arg := range call.Args {
										walk(arg, dynamicDepth, untrackedDepth+1)
									}
									return
								}
								if chartAliases[id.Name] && sel.Sel.Name == "New" && dynamicDepth > 0 && untrackedDepth == 0 {
									pos := fset.Position(call.Pos())
									t.Errorf("%s:%d calls %s.New inside core.Dynamic without core.Untracked", filepath.ToSlash(path), pos.Line, id.Name)
								}
							}
						}
					}
					ast.Inspect(n, func(child ast.Node) bool {
						if child == nil || child == n {
							return true
						}
						walk(child, dynamicDepth, untrackedDepth)
						return false
					})
				}
				walk(f, 0, 0)
				return nil
			})
			if err != nil {
				t.Fatalf("walk %s: %v", dir, err)
			}
		}
	})
}

func receiverTypeName(expr ast.Expr) string {
	switch e := expr.(type) {
	case *ast.Ident:
		return e.Name
	case *ast.StarExpr:
		return receiverTypeName(e.X)
	case *ast.IndexExpr:
		return receiverTypeName(e.X)
	case *ast.IndexListExpr:
		return receiverTypeName(e.X)
	default:
		return ""
	}
}

func receiverIsExported(expr ast.Expr) bool {
	name := receiverTypeName(expr)
	return name != "" && ast.IsExported(name)
}
