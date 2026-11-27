package architecture

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"
)

type operation struct {
	ID        string         `yaml:"operationId"`
	Responses map[string]any `yaml:"responses"`
}

func TestOpenAPICoversHTTPRoutes(t *testing.T) {
	root := filepath.Join("..", "..")
	data, err := os.ReadFile(filepath.Join(root, "api", "openapi.yaml"))
	if err != nil {
		t.Fatal(err)
	}

	var spec struct {
		Paths map[string]map[string]yaml.Node `yaml:"paths"`
	}
	if err := yaml.Unmarshal(data, &spec); err != nil {
		t.Fatal(err)
	}
	documented := make(map[string]bool)
	operationIDs := make(map[string]bool)
	for path, methods := range spec.Paths {
		for method, n := range methods {
			if method == "parameters" {
				continue
			}
			var op operation
			if err := n.Decode(&op); err != nil {
				t.Fatal(err)
			}
			route := strings.ToUpper(method) + " " + path
			if op.ID == "" || operationIDs[op.ID] || len(op.Responses) == 0 {
				t.Errorf("invalid or duplicate operation %q at %s", op.ID, route)
			}
			operationIDs[op.ID] = true
			documented[route] = true
		}
	}

	// Development login is mounted by the application wrapper. Replication is
	// documented separately because paths and methods follow the CouchDB protocol.
	routes := map[string]bool{"POST /api/v1/auth/development": true}
	httpDir := filepath.Join(root, "internal", "httpapi")
	files, err := filepath.Glob(filepath.Join(httpDir, "*.go"))
	if err != nil {
		t.Fatal(err)
	}
	for _, file := range files {
		if strings.HasSuffix(file, "_test.go") {
			continue
		}
		src, err := parser.ParseFile(token.NewFileSet(), file, nil, parser.SkipObjectResolution)
		if err != nil {
			t.Fatal(err)
		}
		ast.Inspect(src, func(node ast.Node) bool {
			switch n := node.(type) {
			case *ast.CallExpr:
				selector, ok := n.Fun.(*ast.SelectorExpr)
				if !ok || (selector.Sel.Name != "Handle" && selector.Sel.Name != "HandleFunc") || len(n.Args) < 1 {
					break
				}
				pattern := routePattern(n.Args[0])
				if pattern != "" && !strings.HasPrefix(pattern, "/") && pattern != "GET /downloads/{artifact}" {
					routes[pattern] = true
				}
			case *ast.BasicLit:
				if filepath.Base(file) == "downloads.go" && n.Kind == token.STRING {
					name, err := strconv.Unquote(n.Value)
					if err != nil {
						t.Fatal(err)
					}
					if downloadFilename.MatchString(name) {
						routes["GET /downloads/"+name] = true
					}
				}
			}
			return true
		})
	}

	for route := range routes {
		if !documented[route] {
			t.Errorf("OpenAPI operation missing for %s", route)
		}
	}
	for route := range documented {
		if !routes[route] {
			t.Errorf("OpenAPI operation has no route for %s", route)
		}
	}

}

var downloadFilename = regexp.MustCompile(`^(reka\.[a-z]+|reka-[a-z-]+\.zip|SHA256SUMS|release\.json)$`)

func routePattern(expr ast.Expr) string {
	switch e := expr.(type) {
	case *ast.BasicLit:
		if e.Kind == token.STRING {
			value, _ := strconv.Unquote(e.Value)
			return value
		}
	case *ast.BinaryExpr:
		if e.Op == token.ADD {
			return routePattern(e.X) + routePattern(e.Y)
		}
	case *ast.SelectorExpr:
		if e.Sel.Name == "ModelVersion" {
			return "{version}"
		}
	case *ast.Ident:
		if e.Name == "name" {
			return "{artifact}"
		}
	}
	return ""
}
