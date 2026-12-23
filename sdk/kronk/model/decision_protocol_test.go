package model

import (
	"go/ast"
	"go/parser"
	"go/token"
	"maps"
	"slices"
	"strconv"
	"testing"

	"github.com/ardanlabs/kronk/sdk/kronk/model/internal/decision"
)

func TestDecisionProtocolCoverage(t *testing.T) {
	want := slices.Sorted(maps.Keys(decisionProtocols))
	if got := decision.Names(); !slices.Equal(got, want) {
		t.Errorf("factories: got %v, want %v", got, want)
	}
	for _, name := range []string{"", "unknown"} {
		if _, err := decision.New(decision.Runtime{Protocol: name}); err == nil {
			t.Errorf("New(%q): expected unregistered protocol error", name)
		}
	}

	// An explicit default policy and an unknown protocol have identical
	// public contracts. Check the declarations without exporting a new API.
	file, err := parser.ParseFile(token.NewFileSet(), "../modelprofile/decision_contract.go", nil, parser.SkipObjectResolution)
	if err != nil {
		t.Fatal(err)
	}
	var policies []string
	for _, decl := range file.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Name.Name != "DecisionContractFor" {
			continue
		}
		for node := range ast.Preorder(fn.Body) {
			clause, ok := node.(*ast.CaseClause)
			if !ok {
				continue
			}
			for _, expr := range clause.List {
				literal, ok := expr.(*ast.BasicLit)
				if !ok || literal.Kind != token.STRING {
					t.Fatalf("expected a protocol name in DecisionContractFor, got %T", expr)
				}
				name, err := strconv.Unquote(literal.Value)
				if err != nil {
					t.Fatal(err)
				}
				policies = append(policies, name)
			}
		}
	}
	slices.Sort(policies)
	if !slices.Equal(policies, want) {
		t.Errorf("explicit policies: got %v, want %v", policies, want)
	}
}
