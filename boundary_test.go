package klinechart

import (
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
				if name == ".git" || name == "Microsoft" || name == "node_modules" || filepath.ToSlash(path) == "docs/archive" {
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
}
