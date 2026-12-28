package main

import (
	"os"
	"testing"
)

func TestClassifyBusFixDoesNotTrigger(t *testing.T) {
	rules, err := parseRules(mustRules(t))
	if err != nil {
		t.Fatal(err)
	}
	contract, decision := classify(rules, []string{
		"internal/server/bus/bus.go",
		"internal/server/bus/bus_test.go",
	})
	if len(contract) != 0 || len(decision) != 0 {
		t.Fatalf("bus fix triggered contract=%v decision=%v", contract, decision)
	}
}

func TestContractRequiresDocs(t *testing.T) {
	rules, err := parseRules(mustRules(t))
	if err != nil {
		t.Fatal(err)
	}
	files := []string{"internal/server/api/errors.go", "internal/server/api/errors_test.go"}
	contract, _ := classify(rules, files)
	if len(contract) != 1 || contract[0] != "internal/server/api/errors.go" {
		t.Fatalf("contract = %v", contract)
	}
	if contractSatisfied(files) {
		t.Fatal("test file must not satisfy the docs requirement")
	}
	if !contractSatisfied(append(files, "docs/reference/api.md")) {
		t.Fatal("docs/ change should satisfy")
	}
	if contractSatisfied([]string{"docs-en/reference/api.md"}) {
		t.Fatal("translation alone must not satisfy")
	}
}

func TestDecisionRecord(t *testing.T) {
	if decisionRecorded([]string{"---\ntitle: x\n---\n"}) {
		t.Fatal("missing fields")
	}
	body := "---\ndecision: keep the random port\nrejected: a fixed port range\n---\n\nwhy\n"
	if !decisionRecorded([]string{body}) {
		t.Fatal("both fields present")
	}
}

func TestRealRulesLeaveBusAlone(t *testing.T) {
	raw, err := os.ReadFile("../change-record-rules.txt")
	if err != nil {
		t.Fatal(err)
	}
	rules, err := parseRules(string(raw))
	if err != nil {
		t.Fatal(err)
	}
	contract, decision := classify(rules, []string{
		"internal/server/bus/bus.go",
		"internal/server/bus/bus_test.go",
	})
	if len(contract) != 0 || len(decision) != 0 {
		t.Fatalf("bus fix triggered contract=%v decision=%v", contract, decision)
	}
}

func TestMatchGlobSupportsMidPathDoublestar(t *testing.T) {
	glob := "internal/server/inferencecatalog/seed/catalog/models/**/model.yaml"
	for _, wantMatch := range []string{
		"internal/server/inferencecatalog/seed/catalog/models/model.yaml",
		"internal/server/inferencecatalog/seed/catalog/models/qwen/model.yaml",
		"internal/server/inferencecatalog/seed/catalog/models/deepseek-ai/deepseek-v4.1-flash-1214/model.yaml",
	} {
		if !matchGlob(glob, wantMatch) {
			t.Errorf("matchGlob(%q, %q) = false, want true", glob, wantMatch)
		}
	}
	for _, wantNoMatch := range []string{
		"internal/server/inferencecatalog/seed/catalog/models/deepseek-ai/deepseek-v4.1-flash-1214/README.en.md",
		"internal/server/inferencecatalog/seed/catalog/models/deepseek-ai/deepseek-v4.1-flash-1214/other.yaml",
		"other/models/deepseek-ai/deepseek-v4.1-flash-1214/model.yaml",
	} {
		if matchGlob(glob, wantNoMatch) {
			t.Errorf("matchGlob(%q, %q) = true, want false", glob, wantNoMatch)
		}
	}
}

func TestRealRulesRequireDecisionRecordForTemplatesAndRunnerImages(t *testing.T) {
	raw, err := os.ReadFile("../change-record-rules.txt")
	if err != nil {
		t.Fatal(err)
	}
	rules, err := parseRules(string(raw))
	if err != nil {
		t.Fatal(err)
	}
	modelYAML := "internal/server/inferencecatalog/seed/catalog/models/deepseek-ai/deepseek-v4.1-flash-1214/model.yaml"
	matrixYAML := "build/runner-images/matrix.yaml"
	readme := "internal/server/inferencecatalog/seed/catalog/models/deepseek-ai/deepseek-v4.1-flash-1214/README.en.md"
	testFile := "internal/server/inferencecatalog/seed/hygon_sglang_test.go"

	contract, decision := classify(rules, []string{modelYAML, matrixYAML, readme, testFile})
	if len(contract) != 0 {
		t.Fatalf("unexpected contract triggers: %v", contract)
	}
	if len(decision) != 2 || decision[0] != modelYAML || decision[1] != matrixYAML {
		t.Fatalf("decision = %v, want [%s %s]", decision, modelYAML, matrixYAML)
	}
}

func mustRules(t *testing.T) string {
	t.Helper()
	return `# comment
contract	internal/server/api/errors.go
decision	internal/agent/modelsync/**
`
}
