package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func setupSearchProject(t *testing.T) (string, []string) {
	t.Helper()
	dir := t.TempDir()

	files := map[string]string{
		"app.py":       "def handle_request(): pass\nclass RequestHandler: pass\nAPI_URL = 'http://'\n",
		"utils.py":     "def format_date(): pass\ndef handle_error(): pass\n",
		"models.py":    "class User: pass\nclass UserProfile: pass\n",
		"src/index.ts": "export function handleClick() {}\nexport function handleSubmit() {}\n",
	}
	var paths []string
	for name, content := range files {
		p := filepath.Join(dir, name)
		os.MkdirAll(filepath.Dir(p), 0755)
		os.WriteFile(p, []byte(content), 0644)
		paths = append(paths, p)
	}
	return dir, paths
}

func TestSearchExactMatch(t *testing.T) {
	dir, files := setupSearchProject(t)
	results := SearchSymbols(dir, files, "User")

	if len(results) == 0 {
		t.Fatal("expected results")
	}
	// Exact match should come first
	if results[0].Symbol.Name != "User" {
		t.Errorf("first result = %q, want exact match 'User'", results[0].Symbol.Name)
	}
}

func TestSearchPrefixMatch(t *testing.T) {
	dir, files := setupSearchProject(t)
	results := SearchSymbols(dir, files, "handle")

	if len(results) < 3 {
		t.Fatalf("expected at least 3 results for 'handle', got %d", len(results))
	}
}

func TestSearchContainsMatch(t *testing.T) {
	dir, files := setupSearchProject(t)
	results := SearchSymbols(dir, files, "request")

	found := false
	for _, r := range results {
		if r.Symbol.Name == "RequestHandler" || r.Symbol.Name == "handle_request()" {
			found = true
			break
		}
	}
	if !found {
		t.Errorf("expected to find RequestHandler or handle_request, got: %+v", results)
	}
}

func TestSearchCaseInsensitive(t *testing.T) {
	dir, files := setupSearchProject(t)
	results := SearchSymbols(dir, files, "user")
	if len(results) == 0 {
		t.Fatal("expected case-insensitive match for 'user'")
	}
}

func TestSearchNoResults(t *testing.T) {
	dir, files := setupSearchProject(t)
	results := SearchSymbols(dir, files, "zzzznonexistent")
	if len(results) != 0 {
		t.Errorf("expected 0 results, got %d", len(results))
	}
}

func TestSearchRanking(t *testing.T) {
	dir, files := setupSearchProject(t)
	results := SearchSymbols(dir, files, "User")

	// Should have exact "User" before prefix "UserProfile"
	if len(results) < 2 {
		t.Fatalf("expected at least 2 results, got %d", len(results))
	}

	exactIdx := -1
	prefixIdx := -1
	for i, r := range results {
		name := r.Symbol.Name
		if name == "User" {
			exactIdx = i
		}
		if name == "UserProfile" {
			prefixIdx = i
		}
	}
	if exactIdx < 0 || prefixIdx < 0 {
		t.Fatal("expected both User and UserProfile in results")
	}
	if exactIdx > prefixIdx {
		t.Error("exact match should rank before prefix match")
	}
}

func TestSearchConstants(t *testing.T) {
	dir, files := setupSearchProject(t)
	results := SearchSymbols(dir, files, "API_URL")
	if len(results) == 0 {
		t.Fatal("expected to find API_URL constant")
	}
	if results[0].Symbol.Kind != "constant" {
		t.Errorf("expected kind 'constant', got %q", results[0].Symbol.Kind)
	}
}

func TestSearchRelativePaths(t *testing.T) {
	dir, files := setupSearchProject(t)
	results := SearchSymbols(dir, files, "handleClick")
	if len(results) == 0 {
		t.Fatal("expected results")
	}
	// Should use relative paths, not absolute
	for _, r := range results {
		if filepath.IsAbs(r.File) {
			t.Errorf("expected relative path, got %q", r.File)
		}
	}
}

func TestSearchWithKindFilter(t *testing.T) {
	dir, files := setupSearchProject(t)
	results := SearchSymbolsWithKinds(dir, files, "User", []string{"class"})
	if len(results) == 0 {
		t.Fatal("expected class results")
	}
	for _, r := range results {
		if r.Symbol.Kind != "class" {
			t.Fatalf("expected only class results, got kind %q", r.Symbol.Kind)
		}
	}
}

func TestSearchWithRangesOptIn(t *testing.T) {
	dir, files := setupSearchProject(t)
	results := SearchSymbolsWithKindsAndOptions(dir, files, "User", []string{"class"}, ExtractionOptions{IncludeRanges: true})
	if len(results) == 0 {
		t.Fatal("expected search results")
	}
	s := results[0].Symbol
	if s.StartLine == nil || s.EndLine == nil {
		t.Fatalf("expected range fields, got %+v", s)
	}
}

// Kind filter normalization: "function" should match "async def", "async function", "export function".
func TestSearchKindFilterNormalization(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "a.py"), []byte("async def fetch(): pass\ndef helper(): pass\n"), 0644)
	files := []string{filepath.Join(dir, "a.py")}

	results := SearchSymbolsWithKinds(dir, files, "fetch", []string{"def"})
	if len(results) == 0 {
		t.Fatal("filter 'def' should match 'async def'")
	}
}

func TestFilterKindMatchesAsyncFunction(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "a.js"), []byte("async function load() {}\nfunction save() {}\n"), 0644)
	files := []string{filepath.Join(dir, "a.js")}

	results := SearchSymbolsWithKinds(dir, files, "load", []string{"function"})
	if len(results) == 0 {
		t.Fatal("filter 'function' should match 'async function'")
	}
}

func TestFilterKindMatchesExportFunction(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "a.ts"), []byte("export function greet() {}\n"), 0644)
	files := []string{filepath.Join(dir, "a.ts")}

	results := SearchSymbolsWithKinds(dir, files, "greet", []string{"function"})
	if len(results) == 0 {
		t.Fatal("filter 'function' should match 'export function'")
	}
}

func TestFormatSearchText(t *testing.T) {
	results := []SearchResult{
		{File: "app.py", Symbol: Symbol{Name: "foo", Kind: "def", Line: 1}},
	}
	out := FormatSearchText(results, "foo")
	if out == "" {
		t.Error("expected non-empty output")
	}
}

func TestFormatSearchTextEmpty(t *testing.T) {
	out := FormatSearchText(nil, "missing")
	if out == "" {
		t.Error("expected non-empty output for no results")
	}
}

func TestSearchHelp(t *testing.T) {
	// The search FlagSet exits the process after printing help.
	if os.Getenv("SYMS_TEST_SEARCH_HELP") == "1" {
		cmdSearch([]string{"--help"})
		return
	}
	cmd := exec.Command(os.Args[0], "-test.run=^TestSearchHelp$")
	cmd.Env = append(os.Environ(), "SYMS_TEST_SEARCH_HELP=1")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("search --help: %v\n%s", err, out)
	}
	for _, want := range []string{
		"syms search - Search for symbols by name", "Usage: syms search ", "<query>",
		"Flags:", "Filter symbols by kind", "Examples:",
		"syms search --filter class User", "syms search --filter class,function User",
	} {
		if !strings.Contains(string(out), want) {
			t.Errorf("search help missing %q:\n%s", want, out)
		}
	}
}
