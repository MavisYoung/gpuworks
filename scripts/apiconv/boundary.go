package main

import (
	"fmt"
	"go/ast"
	"go/token"
	"go/types"
	"regexp"
	"strconv"
)

// errorFieldName matches lowercase snake_case error parameter field names,
// optionally with dotted paths or array indices (e.g. "nodes[0].uuid").
// Go embedded struct prefixes like "CreateRequest.Name" or PascalCase names
// like "ModelID" are refused.
var errorFieldName = regexp.MustCompile(`^[a-z][a-z0-9_]*(\.[a-z0-9_]+|\[[0-9]+\])*$`)

var queryParsers = map[string]map[string]bool{
	"strconv": {
		"Atoi":       true,
		"ParseBool":  true,
		"ParseFloat": true,
		"ParseInt":   true,
		"ParseUint":  true,
	},
	"time": {
		"ParseDuration": true,
	},
}

// checkBoundary enforces HTTP API boundary conventions that can be read off
// the AST and type information:
//
//   - query_parse_error: non-empty HTTP query values (url.Values.Get) must
//     never discard strconv.Parse*/Atoi or time.ParseDuration errors, nor
//     flow into error-discarding helpers like parseUint.
//   - error_field_name: literal "field" entries in error-parameter maps must
//     use lowercase snake_case / dotted JSON field paths, never Go struct
//     names or PascalCase identifiers.
func (c *checker) checkBoundary(file *ast.File) {
	for _, decl := range file.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Body == nil {
			continue
		}
		c.checkFuncBoundary(fn.Body)
	}
	// Also inspect package-level literals for error_field_name.
	for _, decl := range file.Decls {
		gd, ok := decl.(*ast.GenDecl)
		if !ok {
			continue
		}
		for _, spec := range gd.Specs {
			vs, ok := spec.(*ast.ValueSpec)
			if !ok {
				continue
			}
			for _, val := range vs.Values {
				c.checkErrorFieldLiterals(val)
			}
		}
	}
}

func (c *checker) checkFuncBoundary(body *ast.BlockStmt) {
	// queryVars tracks local variables whose value came from url.Values.Get
	// (directly or after strings.TrimSpace).
	queryVars := map[*types.Var]bool{}

	ast.Inspect(body, func(n ast.Node) bool {
		switch node := n.(type) {
		case *ast.AssignStmt:
			c.recordQueryVars(node, queryVars)
			c.checkIgnoredQueryParse(node, queryVars)
		case *ast.ValueSpec:
			for i, name := range node.Names {
				if i >= len(node.Values) {
					continue
				}
				if c.isQueryExpr(node.Values[i], queryVars) {
					if v, ok := c.info.Defs[name].(*types.Var); ok {
						queryVars[v] = true
					}
				}
			}
		case *ast.CallExpr:
			// Flag error-discarding helper parseUint(queryExpr).
			if id, ok := node.Fun.(*ast.Ident); ok && id.Name == "parseUint" && len(node.Args) == 1 {
				if c.isQueryExpr(node.Args[0], queryVars) {
					c.report(node.Pos(), "query_parse_error", "query parameter passed to error-discarding parseUint; validate and return 400 FIELD_INVALID")
				}
			}
		case *ast.CompositeLit:
			c.checkErrorFieldCompositeLit(node)
		}
		return true
	})
}

func (c *checker) checkErrorFieldLiterals(expr ast.Expr) {
	ast.Inspect(expr, func(n ast.Node) bool {
		if lit, ok := n.(*ast.CompositeLit); ok {
			c.checkErrorFieldCompositeLit(lit)
		}
		return true
	})
}

func (c *checker) checkErrorFieldCompositeLit(lit *ast.CompositeLit) {
	t := c.info.TypeOf(lit)
	if t == nil {
		return
	}
	m, ok := t.Underlying().(*types.Map)
	if !ok {
		return
	}
	if basic, ok := m.Key().Underlying().(*types.Basic); !ok || basic.Kind() != types.String {
		return
	}
	for _, el := range lit.Elts {
		kv, ok := el.(*ast.KeyValueExpr)
		if !ok {
			continue
		}
		kLit, ok := kv.Key.(*ast.BasicLit)
		if !ok || kLit.Kind != token.STRING {
			continue
		}
		key, err := strconv.Unquote(kLit.Value)
		if err != nil || key != "field" {
			continue
		}
		vLit, ok := kv.Value.(*ast.BasicLit)
		if !ok || vLit.Kind != token.STRING {
			continue
		}
		val, err := strconv.Unquote(vLit.Value)
		if err != nil || val == "" {
			continue
		}
		if !errorFieldName.MatchString(val) {
			c.report(vLit.Pos(), "error_field_name", fmt.Sprintf(`error params "field" value %q must be lowercase snake_case (no Go struct prefix)`, val))
		}
	}
}

func (c *checker) recordQueryVars(stmt *ast.AssignStmt, queryVars map[*types.Var]bool) {
	if len(stmt.Lhs) != len(stmt.Rhs) {
		return
	}
	for i, lhs := range stmt.Lhs {
		id, ok := lhs.(*ast.Ident)
		if !ok || id.Name == "_" {
			continue
		}
		if !c.isQueryExpr(stmt.Rhs[i], queryVars) {
			continue
		}
		if v, ok := c.info.Defs[id].(*types.Var); ok {
			queryVars[v] = true
		} else if v, ok := c.info.Uses[id].(*types.Var); ok {
			queryVars[v] = true
		}
	}
}

func (c *checker) checkIgnoredQueryParse(stmt *ast.AssignStmt, queryVars map[*types.Var]bool) {
	if len(stmt.Rhs) != 1 || len(stmt.Lhs) < 2 {
		return
	}
	errLhs, ok := stmt.Lhs[len(stmt.Lhs)-1].(*ast.Ident)
	if !ok || errLhs.Name != "_" {
		return
	}
	call, ok := stmt.Rhs[0].(*ast.CallExpr)
	if !ok || len(call.Args) == 0 {
		return
	}
	pkgPath, fnName := c.calledPkgFunc(call)
	funcs, ok := queryParsers[pkgPath]
	if !ok || !funcs[fnName] {
		return
	}
	if !c.isQueryExpr(call.Args[0], queryVars) {
		return
	}
	c.report(call.Pos(), "query_parse_error", fmt.Sprintf("ignored %s.%s error on HTTP query parameter; validate and return 400", pkgPath, fnName))
}

func (c *checker) isQueryExpr(expr ast.Expr, queryVars map[*types.Var]bool) bool {
	switch e := ast.Unparen(expr).(type) {
	case *ast.Ident:
		if v, ok := c.info.Uses[e].(*types.Var); ok {
			return queryVars[v]
		}
		return false
	case *ast.CallExpr:
		// strings.TrimSpace(queryExpr)
		pkgPath, fnName := c.calledPkgFunc(e)
		if pkgPath == "strings" && (fnName == "TrimSpace" || fnName == "ToLower" || fnName == "ToUpper") && len(e.Args) == 1 {
			return c.isQueryExpr(e.Args[0], queryVars)
		}
		// url.Values.Get(...)
		sel, ok := e.Fun.(*ast.SelectorExpr)
		if !ok || sel.Sel.Name != "Get" {
			return false
		}
		recvType := c.info.TypeOf(sel.X)
		if recvType == nil {
			return false
		}
		if named, ok := recvType.(*types.Named); ok && named.Obj().Pkg() != nil {
			return named.Obj().Pkg().Path() == "net/url" && named.Obj().Name() == "Values"
		}
		return false
	default:
		return false
	}
}

func (c *checker) calledPkgFunc(call *ast.CallExpr) (string, string) {
	sel, ok := call.Fun.(*ast.SelectorExpr)
	if !ok {
		return "", ""
	}
	fn, ok := c.info.Uses[sel.Sel].(*types.Func)
	if !ok || fn.Pkg() == nil {
		return "", ""
	}
	return fn.Pkg().Path(), fn.Name()
}
