package app

import (
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// edgePackages may import internal/app; nothing else under internal/ may
// import app or the edge packages (see the package doc). Checking this
// statically catches a violation before it turns into an import cycle on
// the integration branch.
var edgePackages = map[string]bool{"app": true, "adminapi": true, "publicapi": true, "portalapi": true}

const modulePath = "tekmapayamak/internal/"

// importViolations walks root (an internal/ directory) and lists every
// non-test file that breaks the import rule.
func importViolations(root string) ([]string, error) {
	var out []string
	fset := token.NewFileSet()
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		top := strings.SplitN(rel, "/", 2)[0]
		f, err := parser.ParseFile(fset, path, nil, parser.ImportsOnly)
		if err != nil {
			return err
		}
		for _, imp := range f.Imports {
			p, _ := strconv.Unquote(imp.Path.Value)
			target, ok := strings.CutPrefix(p, modulePath)
			if !ok {
				continue
			}
			targetTop := strings.SplitN(target, "/", 2)[0]
			if !edgePackages[targetTop] || targetTop == top {
				continue
			}
			if targetTop == "app" && (top == "adminapi" || top == "publicapi" || top == "portalapi") {
				continue // edge packages build their routers from *app.App
			}
			out = append(out, rel+" imports "+p)
		}
		return nil
	})
	return out, err
}

func TestModuleImportBoundaries(t *testing.T) {
	got, err := importViolations("..")
	if err != nil {
		t.Fatal(err)
	}
	for _, v := range got {
		t.Errorf("%s: domain modules must not import internal/app, internal/adminapi, internal/publicapi or internal/portalapi, and app must not import the edge packages", v)
	}
}

func TestImportViolationsDetects(t *testing.T) {
	src := func(imports ...string) string {
		var b strings.Builder
		b.WriteString("package x\n\nimport (\n")
		for _, i := range imports {
			b.WriteString("\t_ \"" + i + "\"\n")
		}
		b.WriteString(")\n")
		return b.String()
	}
	tests := []struct {
		name  string
		file  string // relative to the fake internal/
		code  string
		wants int
	}{
		{"module importing app", "messaging/send.go", src("tekmapayamak/internal/app"), 1},
		{"module importing adminapi", "messaging/admin.go", src("tekmapayamak/internal/adminapi"), 1},
		{"module importing publicapi subpackage", "dlr/x.go", src("tekmapayamak/internal/publicapi/gen"), 1},
		{"app importing an edge package", "app/wire_x.go", src("tekmapayamak/internal/adminapi"), 1},
		{"edge importing another edge", "adminapi/x.go", src("tekmapayamak/internal/publicapi"), 1},
		{"adminapi importing app", "adminapi/router.go", src("tekmapayamak/internal/app"), 0},
		{"publicapi importing app", "publicapi/router.go", src("tekmapayamak/internal/app"), 0},
		{"module importing iam", "messaging/x.go", src("tekmapayamak/internal/iam", "tekmapayamak/internal/platform/httpx"), 0},
		{"test files are exempt", "messaging/x_test.go", src("tekmapayamak/internal/app"), 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			root := t.TempDir()
			path := filepath.Join(root, filepath.FromSlash(tt.file))
			if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, []byte(tt.code), 0o644); err != nil {
				t.Fatal(err)
			}
			got, err := importViolations(root)
			if err != nil {
				t.Fatal(err)
			}
			if len(got) != tt.wants {
				t.Fatalf("violations = %v, want %d", got, tt.wants)
			}
		})
	}
}
