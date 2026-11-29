package main

import (
	"os"
	"path/filepath"
	"testing"
)

// ── Helpers ────────────────────────────────────────────────────────────────

// writeFile creates a file with content in the given directory.
func writeFile(t *testing.T, dir, relPath, content string) {
	t.Helper()
	full := filepath.Join(dir, relPath)
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

// buildTestCallGraph creates a CallGraph from Python files in a temp dir.
func buildTestCallGraph(t *testing.T, files map[string]string) (*CallGraph, string) {
	t.Helper()
	dir := t.TempDir()
	// Create pyproject.toml so findProjectRoot works
	writeFile(t, dir, "pyproject.toml", "[project]\nname = \"test\"\n")
	var paths []string
	for relPath, content := range files {
		writeFile(t, dir, relPath, content)
		paths = append(paths, filepath.Join(dir, relPath))
	}
	cg := BuildCallGraph(dir, paths)
	return cg, dir
}

// ── BuildCallGraph tests ───────────────────────────────────────────────────

func TestCallGraphSameFileCall(t *testing.T) {
	cg, _ := buildTestCallGraph(t, map[string]string{
		"app.py": `
def helper():
    return 42

def main():
    x = helper()
    return x
`,
	})

	mainKey := "app.py:main"
	helperKey := "app.py:helper"

	if cg.Nodes[mainKey] == nil {
		t.Fatal("main not found in call graph")
	}
	if cg.Nodes[helperKey] == nil {
		t.Fatal("helper not found in call graph")
	}

	callees := cg.Callees[mainKey]
	found := false
	for _, c := range callees {
		if c == helperKey {
			found = true
			break
		}
	}
	if !found {
		t.Errorf("main should call helper, callees = %v", callees)
	}
}

func TestCallGraphCrossFileCall(t *testing.T) {
	cg, _ := buildTestCallGraph(t, map[string]string{
		"utils.py": `
def validate(data):
    return bool(data)
`,
		"handler.py": `
from utils import validate

def handle_request(data):
    if validate(data):
        return "ok"
    return "error"
`,
	})

	handlerKey := "handler.py:handle_request"
	validateKey := "utils.py:validate"

	callees := cg.Callees[handlerKey]
	found := false
	for _, c := range callees {
		if c == validateKey {
			found = true
			break
		}
	}
	if !found {
		t.Errorf("handle_request should call validate, callees = %v", callees)
	}
}

func TestCallGraphSkipsShortNames(t *testing.T) {
	cg, _ := buildTestCallGraph(t, map[string]string{
		"app.py": `
def ok():
    return True

def run():
    x = ok()
    return x
`,
	})

	// "ok" is 2 chars, should be skipped
	runKey := "app.py:run"
	callees := cg.Callees[runKey]
	for _, c := range callees {
		if c == "app.py:ok" {
			t.Error("should skip short symbol name 'ok'")
		}
	}
}

func TestCallGraphSkipsSelfReference(t *testing.T) {
	cg, _ := buildTestCallGraph(t, map[string]string{
		"app.py": `
def recursive():
    return recursive()
`,
	})

	key := "app.py:recursive"
	for _, c := range cg.Callees[key] {
		if c == key {
			t.Error("should not have self-reference edge")
		}
	}
}

func TestCallGraphNoEdgeWithoutImport(t *testing.T) {
	// Two files, neither imports the other — no cross-file edges
	cg, _ := buildTestCallGraph(t, map[string]string{
		"a.py": `
def process():
    return 1
`,
		"b.py": `
def process():
    return 2
`,
	})

	aKey := "a.py:process"
	bKey := "b.py:process"
	for _, c := range cg.Callees[aKey] {
		if c == bKey {
			t.Error("should not have cross-file edge without import")
		}
	}
}

// ── Entrypoint scoring tests ───────────────────────────────────────────────

func TestNameMultiplierBoost(t *testing.T) {
	cases := []struct {
		name string
		want float64
	}{
		{"main", 3.0},
		{"handleRequest", 2.0},
		{"dispatchTask", 2.0},
		{"processEvent", 2.0},
		{"executeJob", 2.0},
		{"runWorker", 2.0},
		{"TaskHandler", 2.0},
		{"UserController", 2.0},
	}
	for _, tc := range cases {
		got := nameMultiplier(tc.name)
		if got != tc.want {
			t.Errorf("nameMultiplier(%q) = %v, want %v", tc.name, got, tc.want)
		}
	}
}

func TestNameMultiplierPenalize(t *testing.T) {
	cases := []string{
		"getValue", "setName", "isValid", "hasPermission",
		"formatDate", "parseJSON", "stringHelper", "pathUtils",
	}
	for _, name := range cases {
		got := nameMultiplier(name)
		if got != 0.3 {
			t.Errorf("nameMultiplier(%q) = %v, want 0.3", name, got)
		}
	}
}

func TestNameMultiplierNeutral(t *testing.T) {
	cases := []string{"doSomething", "build", "create", "render"}
	for _, name := range cases {
		got := nameMultiplier(name)
		if got != 1.0 {
			t.Errorf("nameMultiplier(%q) = %v, want 1.0", name, got)
		}
	}
}

func TestScoreEntrypointsExcludesTests(t *testing.T) {
	cg := &CallGraph{
		Nodes: map[string]*SymbolNode{
			"app.py:handle":                 {File: "app.py", Name: "handle", Kind: "function", Exported: true},
			"tests/test_app.py:test_handle": {File: "tests/test_app.py", Name: "test_handle", Kind: "function", Exported: true},
		},
		Callees: map[string][]string{
			"app.py:handle":                 {"app.py:helper"},
			"tests/test_app.py:test_handle": {"app.py:handle"},
		},
		Callers: map[string][]string{
			"app.py:handle": {"tests/test_app.py:test_handle"},
		},
	}

	entries := ScoreEntrypoints(cg, 200)
	for _, e := range entries {
		if e.Node.File == "tests/test_app.py" {
			t.Error("test files should be excluded from entrypoints")
		}
	}
}

func TestScoreEntrypointsExcludesLeafNodes(t *testing.T) {
	cg := &CallGraph{
		Nodes: map[string]*SymbolNode{
			"app.py:leaf": {File: "app.py", Name: "leaf", Kind: "function"},
		},
		Callees: map[string][]string{},
		Callers: map[string][]string{
			"app.py:leaf": {"app.py:caller"},
		},
	}

	entries := ScoreEntrypoints(cg, 200)
	if len(entries) != 0 {
		t.Error("leaf nodes (0 callees) should not be entrypoints")
	}
}

// ── Flow tracing tests ─────────────────────────────────────────────────────

func newTestCG() *CallGraph {
	// A -> B -> C -> D -> E (linear chain of 5, in different dirs for CrossDir)
	cg := &CallGraph{
		Nodes: map[string]*SymbolNode{
			"api/a.py:start":   {File: "api/a.py", Name: "start", Kind: "function", Line: 1, Exported: true},
			"svc/b.py:step1":   {File: "svc/b.py", Name: "step1", Kind: "function", Line: 1},
			"svc/c.py:step2":   {File: "svc/c.py", Name: "step2", Kind: "function", Line: 1},
			"repo/d.py:step3":  {File: "repo/d.py", Name: "step3", Kind: "function", Line: 1},
			"repo/e.py:finish": {File: "repo/e.py", Name: "finish", Kind: "function", Line: 1},
		},
		Callees: map[string][]string{
			"api/a.py:start":  {"svc/b.py:step1"},
			"svc/b.py:step1":  {"svc/c.py:step2"},
			"svc/c.py:step2":  {"repo/d.py:step3"},
			"repo/d.py:step3": {"repo/e.py:finish"},
		},
		Callers: map[string][]string{
			"svc/b.py:step1":   {"api/a.py:start"},
			"svc/c.py:step2":   {"svc/b.py:step1"},
			"repo/d.py:step3":  {"svc/c.py:step2"},
			"repo/e.py:finish": {"repo/d.py:step3"},
		},
	}
	return cg
}

func TestTraceLinearChain(t *testing.T) {
	cg := newTestCG()
	flows := TraceSymbol(cg, "start", 10)

	if len(flows) != 1 {
		t.Fatalf("expected 1 flow, got %d", len(flows))
	}
	f := flows[0]
	if f.Length != 5 {
		t.Errorf("expected 5 steps, got %d", f.Length)
	}
	if f.Label != "start -> finish" {
		t.Errorf("expected label 'start -> finish', got %q", f.Label)
	}
	if !f.CrossDir {
		t.Error("flow spans multiple directories, should be cross_directory=true")
	}
}

func TestTraceMinLength(t *testing.T) {
	// Chain of 2: A -> B (below minLength=3)
	cg := &CallGraph{
		Nodes: map[string]*SymbolNode{
			"a.py:start": {File: "a.py", Name: "start", Kind: "function", Line: 1},
			"b.py:end":   {File: "b.py", Name: "end", Kind: "function", Line: 1},
		},
		Callees: map[string][]string{
			"a.py:start": {"b.py:end"},
		},
		Callers: map[string][]string{
			"b.py:end": {"a.py:start"},
		},
	}

	flows := TraceSymbol(cg, "start", 10)
	if len(flows) != 0 {
		t.Errorf("chain of 2 should produce 0 flows (minLength=3), got %d", len(flows))
	}
}

func TestTraceDepthLimit(t *testing.T) {
	cg := newTestCG()
	// Trace with depth limit 3 — should truncate the 5-step chain
	flows := TraceSymbol(cg, "start", 3)

	if len(flows) != 1 {
		t.Fatalf("expected 1 flow, got %d", len(flows))
	}
	if flows[0].Length != 3 {
		t.Errorf("expected 3 steps with depth=3, got %d", flows[0].Length)
	}
}

func TestTraceCycleDetection(t *testing.T) {
	// A -> B -> C -> A (cycle)
	cg := &CallGraph{
		Nodes: map[string]*SymbolNode{
			"a.py:alpha": {File: "a.py", Name: "alpha", Kind: "function", Line: 1},
			"b.py:beta":  {File: "b.py", Name: "beta", Kind: "function", Line: 1},
			"c.py:gamma": {File: "c.py", Name: "gamma", Kind: "function", Line: 1},
		},
		Callees: map[string][]string{
			"a.py:alpha": {"b.py:beta"},
			"b.py:beta":  {"c.py:gamma"},
			"c.py:gamma": {"a.py:alpha"},
		},
		Callers: map[string][]string{
			"b.py:beta":  {"a.py:alpha"},
			"c.py:gamma": {"b.py:beta"},
			"a.py:alpha": {"c.py:gamma"},
		},
	}

	flows := TraceSymbol(cg, "alpha", 10)
	if len(flows) != 1 {
		t.Fatalf("expected 1 flow (cycle stops at visited), got %d", len(flows))
	}
	if flows[0].Length != 3 {
		t.Errorf("expected 3 steps (alpha->beta->gamma, stops before revisiting alpha), got %d", flows[0].Length)
	}
}

func TestTraceBranching(t *testing.T) {
	// A calls B and C, both call D
	cg := &CallGraph{
		Nodes: map[string]*SymbolNode{
			"a.py:entry": {File: "a.py", Name: "entry", Kind: "function", Line: 1},
			"b.py:left":  {File: "b.py", Name: "left", Kind: "function", Line: 1},
			"c.py:right": {File: "c.py", Name: "right", Kind: "function", Line: 1},
			"d.py:merge": {File: "d.py", Name: "merge", Kind: "function", Line: 1},
		},
		Callees: map[string][]string{
			"a.py:entry": {"b.py:left", "c.py:right"},
			"b.py:left":  {"d.py:merge"},
			"c.py:right": {"d.py:merge"},
		},
		Callers: map[string][]string{
			"b.py:left":  {"a.py:entry"},
			"c.py:right": {"a.py:entry"},
			"d.py:merge": {"b.py:left", "c.py:right"},
		},
	}

	flows := TraceSymbol(cg, "entry", 10)
	// Both branches share the same endpoint (entry→merge), so dedupByEndpoints
	// keeps only the longest. Expect 1 flow.
	if len(flows) != 1 {
		t.Fatalf("expected 1 flow (same endpoint deduped), got %d", len(flows))
	}
	if flows[0].Length != 3 {
		t.Errorf("flow should be 3 steps, got %d", flows[0].Length)
	}
}

// ── Deduplication tests ────────────────────────────────────────────────────

func TestRemoveSubsetTraces(t *testing.T) {
	long := FlowTrace{
		Label: "a -> d",
		Steps: []FlowStep{
			{Name: "a", File: "a.py"},
			{Name: "b", File: "b.py"},
			{Name: "c", File: "c.py"},
			{Name: "d", File: "d.py"},
		},
		Length: 4,
	}
	short := FlowTrace{
		Label: "b -> c",
		Steps: []FlowStep{
			{Name: "b", File: "b.py"},
			{Name: "c", File: "c.py"},
		},
		Length: 2,
	}

	result := removeSubsetTraces([]FlowTrace{long, short})
	if len(result) != 1 {
		t.Fatalf("expected 1 (subset removed), got %d", len(result))
	}
	if result[0].Label != "a -> d" {
		t.Error("should keep the longer trace")
	}
}

func TestDedupByEndpoints(t *testing.T) {
	longer := FlowTrace{
		Label: "a -> c",
		Steps: []FlowStep{
			{Name: "a", File: "x.py"},
			{Name: "b", File: "y.py"},
			{Name: "c", File: "z.py"},
		},
		Length: 3,
	}
	shorter := FlowTrace{
		Label: "a -> c",
		Steps: []FlowStep{
			{Name: "a", File: "x.py"},
			{Name: "c", File: "z.py"},
		},
		Length: 2,
	}

	// Longer first — dedup should keep it
	result := dedupByEndpoints([]FlowTrace{longer, shorter})
	if len(result) != 1 {
		t.Fatalf("expected 1 (same endpoints), got %d", len(result))
	}
	if result[0].Length != 3 {
		t.Error("should keep the longer trace")
	}
}

// ── isFlowFunctionKind tests ───────────────────────────────────────────────

func TestIsFlowFunctionKind(t *testing.T) {
	yes := []string{"function", "def", "async def", "method", "async function", "export function"}
	for _, k := range yes {
		if !isFlowFunctionKind(k) {
			t.Errorf("isFlowFunctionKind(%q) should be true", k)
		}
	}
	no := []string{"class", "variable", "constant", "type", "interface", "enum"}
	for _, k := range no {
		if isFlowFunctionKind(k) {
			t.Errorf("isFlowFunctionKind(%q) should be false", k)
		}
	}
}

// ── isTestFile tests ───────────────────────────────────────────────────────

func TestIsTestFile(t *testing.T) {
	yes := []string{
		"tests/test_app.py", "src/__tests__/foo.ts", "app.test.js",
		"app.spec.ts", "lib/test_utils.py",
	}
	for _, p := range yes {
		if !isTestFile(p) {
			t.Errorf("isTestFile(%q) should be true", p)
		}
	}
	no := []string{"app.py", "src/handler.ts", "utils/format.js"}
	for _, p := range no {
		if isTestFile(p) {
			t.Errorf("isTestFile(%q) should be false", p)
		}
	}
}

// ── End-to-end: BuildCallGraph + TraceSymbol ───────────────────────────────

func TestEndToEndFlowDetection(t *testing.T) {
	cg, _ := buildTestCallGraph(t, map[string]string{
		"handlers.py": `
from service import process_order

def handle_request(data):
    result = process_order(data)
    return result
`,
		"service.py": `
from repo import save_order

def process_order(data):
    validated = validate_order(data)
    return save_order(validated)

def validate_order(data):
    return data
`,
		"repo.py": `
def save_order(order):
    return {"saved": True}
`,
	})

	flows := TraceSymbol(cg, "handle_request", 10)
	if len(flows) == 0 {
		t.Fatal("expected at least 1 flow from handle_request")
	}

	// Should find a chain: handle_request -> process_order -> save_order (3+ steps)
	foundDeep := false
	for _, f := range flows {
		if f.Length >= 3 {
			foundDeep = true
			break
		}
	}
	if !foundDeep {
		t.Error("expected at least one flow with 3+ steps")
	}
}

func TestCommunitiesHaveStableLookupIDs(t *testing.T) {
	graph, _ := buildTestCallGraph(t, map[string]string{
		"équipe/one.py": "def alpha(): return bravo()\ndef bravo(): return charlie()\ndef charlie(): return alpha()\n",
		"équipe/two.py": "def delta(): return echoing()\ndef echoing(): return foxtrot()\ndef foxtrot(): return delta()\n",
	})
	for range 5 {
		groups := DetectCommunities(graph, 1)
		if len(groups.Communities) != 2 {
			t.Fatalf("expected two disjoint groups, got %+v", groups)
		}
		for i, group := range groups.Communities {
			if group.Label != "Équipe" || FindCommunity(groups, group.ID) != &groups.Communities[i] {
				t.Fatalf("incorrect label or ambiguous ID: %+v", group)
			}
		}
	}
}
