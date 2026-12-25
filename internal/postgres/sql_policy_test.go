package postgres

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

const pgxImport = "github.com/jackc/pgx/v5"

var positionalParameter = regexp.MustCompile(`\$[1-9][0-9]*`)

func TestSQLParameterPolicy(t *testing.T) {
	files := token.NewFileSet()
	err := filepath.WalkDir("..", func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		if filepath.Base(filepath.Dir(path)) != "postgres" || filepath.Ext(path) != ".go" || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		file, err := parser.ParseFile(files, path, nil, parser.SkipObjectResolution)
		if err != nil {
			return err
		}
		for _, problem := range sqlPolicyProblems(file) {
			t.Errorf("%s: %s", files.Position(problem.at), problem.message)
		}
		return nil
	})
	require.NoError(t, err)
}

type sqlPolicyProblem struct {
	at      token.Pos
	message string
}

func sqlPolicyProblems(file *ast.File) []sqlPolicyProblem {
	pgx := pgxAlias(file)
	var problems []sqlPolicyProblem
	ast.Inspect(file, func(node ast.Node) bool {
		switch expression := node.(type) {
		case *ast.SelectorExpr:
			if name, ok := expression.X.(*ast.Ident); ok && name.Name == pgx && expression.Sel.Name == "NamedArgs" {
				problems = append(problems, sqlPolicyProblem{expression.Pos(), "use pgx.StrictNamedArgs"})
			}
		case *ast.CallExpr:
			if query := queryText(expression); query != nil && positionalParameter.MatchString(query.Value) {
				problems = append(problems, sqlPolicyProblem{query.Pos(), "use named SQL parameters"})
			}
		}
		return true
	})
	return problems
}

func pgxAlias(file *ast.File) string {
	for _, spec := range file.Imports {
		if spec.Path.Value == strconv.Quote(pgxImport) {
			if spec.Name != nil {
				return spec.Name.Name
			}
			return "pgx"
		}
	}
	return ""
}

func queryText(call *ast.CallExpr) *ast.BasicLit {
	method, ok := call.Fun.(*ast.SelectorExpr)
	if !ok || len(call.Args) < 2 {
		return nil
	}
	switch method.Sel.Name {
	case "Exec", "Query", "QueryRow":
		if query, ok := call.Args[1].(*ast.BasicLit); ok && query.Kind == token.STRING {
			return query
		}
	}
	return nil
}

func TestSQLParameterPolicyDiagnostics(t *testing.T) {
	source := `package postgres
import db "github.com/jackc/pgx/v5"
func read() {
	pool.QueryRow(ctx, "SELECT $1", value)
	pool.Query(ctx, "SELECT @item", db.NamedArgs{"item": value})
	pool.Exec(ctx, "DELETE FROM items WHERE key = @item", db.StrictNamedArgs{"item": value})
}`
	file, err := parser.ParseFile(token.NewFileSet(), "fixture.go", source, parser.SkipObjectResolution)
	require.NoError(t, err)
	problems := sqlPolicyProblems(file)
	require.Len(t, problems, 2)
	require.Equal(t, "use named SQL parameters", problems[0].message)
	require.Equal(t, "use pgx.StrictNamedArgs", problems[1].message)
}
