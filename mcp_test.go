package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func decodeStructured(t *testing.T, result mcpToolResult, out interface{}) {
	t.Helper()
	if result.StructuredContent == nil {
		t.Fatal("expected structuredContent")
	}
	data, err := json.Marshal(result.StructuredContent)
	if err != nil {
		t.Fatalf("failed to marshal structuredContent: %v", err)
	}
	// jsonResult() wraps slices in {"items": [...]} for MCP protocol compliance.
	// Unwrap before decoding into the target type.
	var wrapper map[string]json.RawMessage
	if json.Unmarshal(data, &wrapper) == nil {
		if items, ok := wrapper["items"]; ok {
			if json.Unmarshal(items, out) == nil {
				return
			}
		}
	}
	if err := json.Unmarshal(data, out); err != nil {
		t.Fatalf("failed to decode structuredContent: %v", err)
	}
}

func TestMCPTools(t *testing.T) {
	tools := mcpTools()
	expectedTools := []string{
		"syms_list",
		"syms_imports",
		"syms_deps",
		"syms_dependents",
		"syms_impact",
		"syms_search",
		"syms_refs",
		"syms_graph",
		"syms_exports",
		"syms_changed",
		"syms_flows",
		"syms_trace",
		"syms_communities",
		"syms_community",
		"syms_rename",
	}
	if len(tools) != len(expectedTools) {
		t.Fatalf("expected %d tools, got %d", len(expectedTools), len(tools))
	}

	names := make(map[string]bool)
	for _, tool := range tools {
		names[tool.Name] = true
		if tool.Description == "" {
			t.Errorf("tool %s has empty description", tool.Name)
		}
		if tool.InputSchema == nil {
			t.Errorf("tool %s has nil input schema", tool.Name)
		}
	}

	for _, want := range expectedTools {
		if !names[want] {
			t.Errorf("missing tool %s", want)
		}
	}
}

func TestHandleList(t *testing.T) {
	dir := t.TempDir()
	f := filepath.Join(dir, "test.py")
	os.WriteFile(f, []byte("def foo(): pass\nclass Bar: pass\n"), 0644)

	args, _ := json.Marshal(map[string]interface{}{"paths": []string{f}})
	result := handleToolCall("syms_list", args)

	if result.IsError {
		t.Fatalf("unexpected error: %s", result.Content[0].Text)
	}
	if result.StructuredContent == nil {
		t.Fatal("missing structuredContent")
	}

	var results []SymbolResult
	decodeStructured(t, result, &results)
	if len(results) != 1 {
		t.Fatalf("expected 1 file result, got %d", len(results))
	}
	if len(results[0].Symbols) == 0 {
		t.Error("expected symbols, got none")
	}
}

func TestHandleImports(t *testing.T) {
	dir := t.TempDir()
	f := filepath.Join(dir, "test.py")
	os.WriteFile(f, []byte("import os\nfrom sys import argv\n"), 0644)

	args, _ := json.Marshal(map[string]interface{}{"paths": []string{f}})
	result := handleToolCall("syms_imports", args)

	if result.IsError {
		t.Fatalf("unexpected error: %s", result.Content[0].Text)
	}

	var results []ImportResult
	decodeStructured(t, result, &results)
	if len(results[0].Imports) != 2 {
		t.Errorf("expected 2 imports, got %d", len(results[0].Imports))
	}
}

func TestHandleDeps(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "main.py"), []byte("from lib import utils\n"), 0644)
	os.MkdirAll(filepath.Join(dir, "lib"), 0755)
	os.WriteFile(filepath.Join(dir, "lib", "__init__.py"), []byte(""), 0644)
	os.WriteFile(filepath.Join(dir, "lib", "utils.py"), []byte(""), 0644)

	args, _ := json.Marshal(map[string]interface{}{
		"file": filepath.Join(dir, "main.py"),
		"root": dir,
	})
	result := handleToolCall("syms_deps", args)

	if result.IsError {
		t.Fatalf("unexpected error: %s", result.Content[0].Text)
	}

	var parsed map[string]interface{}
	decodeStructured(t, result, &parsed)
	if parsed["file"] == nil {
		t.Error("result missing 'file' field")
	}
}

func TestHandleDependents(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "main.py"), []byte("from lib import utils\n"), 0644)
	os.MkdirAll(filepath.Join(dir, "lib"), 0755)
	os.WriteFile(filepath.Join(dir, "lib", "__init__.py"), []byte(""), 0644)
	os.WriteFile(filepath.Join(dir, "lib", "utils.py"), []byte(""), 0644)

	args, _ := json.Marshal(map[string]interface{}{
		"file": filepath.Join(dir, "lib", "utils.py"),
		"root": dir,
	})
	result := handleToolCall("syms_dependents", args)

	if result.IsError {
		t.Fatalf("unexpected error: %s", result.Content[0].Text)
	}
}

func TestHandleImpact(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "a.py"), []byte("import b\n"), 0644)
	os.WriteFile(filepath.Join(dir, "b.py"), []byte(""), 0644)

	args, _ := json.Marshal(map[string]interface{}{
		"file": filepath.Join(dir, "b.py"),
		"root": dir,
	})
	result := handleToolCall("syms_impact", args)

	if result.IsError {
		t.Fatalf("unexpected error: %s", result.Content[0].Text)
	}

	var parsed ImpactResult
	decodeStructured(t, result, &parsed)
}

func TestHandleGraph(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "a.py"), []byte("import b\n"), 0644)
	os.WriteFile(filepath.Join(dir, "b.py"), []byte(""), 0644)

	args, _ := json.Marshal(map[string]interface{}{"root": dir})
	result := handleToolCall("syms_graph", args)

	if result.IsError {
		t.Fatalf("unexpected error: %s", result.Content[0].Text)
	}

	var parsed GraphSummary
	decodeStructured(t, result, &parsed)
	if parsed.TotalFiles == 0 {
		t.Error("expected files in graph")
	}
}

func TestHandleExports(t *testing.T) {
	dir := t.TempDir()
	f := filepath.Join(dir, "test.py")
	os.WriteFile(f, []byte("def _private(): pass\ndef public(): pass\n"), 0644)

	args, _ := json.Marshal(map[string]interface{}{"paths": []string{f}})
	result := handleToolCall("syms_exports", args)

	if result.IsError {
		t.Fatalf("unexpected error: %s", result.Content[0].Text)
	}

	var results []SymbolResult
	decodeStructured(t, result, &results)
	if len(results) != 1 {
		t.Fatalf("expected 1 file result, got %d", len(results))
	}
	for _, s := range results[0].Symbols {
		if s.Exported == nil || !*s.Exported {
			t.Errorf("symbol %q should be exported", s.Name)
		}
	}
}

func TestHandleUnknownTool(t *testing.T) {
	result := handleToolCall("nonexistent", nil)
	if !result.IsError {
		t.Error("expected error for unknown tool")
	}
}

func TestHandleListNoFiles(t *testing.T) {
	args, _ := json.Marshal(map[string]interface{}{"paths": []string{"/nonexistent"}})
	result := handleToolCall("syms_list", args)
	if result.IsError {
		t.Error("should not be an error, just empty")
	}
}

func TestHandleListRecursive(t *testing.T) {
	dir := t.TempDir()
	sub := filepath.Join(dir, "sub")
	os.MkdirAll(sub, 0755)
	os.WriteFile(filepath.Join(sub, "mod.py"), []byte("def f(): pass\n"), 0644)

	args, _ := json.Marshal(map[string]interface{}{
		"paths":     []string{dir},
		"recursive": true,
	})
	result := handleToolCall("syms_list", args)

	if result.IsError {
		t.Fatalf("unexpected error: %s", result.Content[0].Text)
	}

	var results []SymbolResult
	decodeStructured(t, result, &results)
	if len(results) != 1 {
		t.Errorf("expected 1 result, got %d", len(results))
	}
}

func TestHandleListKindFilter(t *testing.T) {
	dir := t.TempDir()
	f := filepath.Join(dir, "test.py")
	os.WriteFile(f, []byte("class User: pass\nAPI_URL = 'x'\n"), 0644)

	args, _ := json.Marshal(map[string]interface{}{
		"paths": []string{f},
		"kinds": []string{"class"},
	})
	result := handleToolCall("syms_list", args)
	if result.IsError {
		t.Fatalf("unexpected error: %s", result.Content[0].Text)
	}

	var results []SymbolResult
	decodeStructured(t, result, &results)
	if len(results) != 1 {
		t.Fatalf("expected 1 file result, got %d", len(results))
	}
	if len(results[0].Symbols) != 1 {
		t.Fatalf("expected 1 symbol after filter, got %d", len(results[0].Symbols))
	}
	if results[0].Symbols[0].Kind != "class" {
		t.Fatalf("expected class symbol, got %q", results[0].Symbols[0].Kind)
	}
}

func TestHandleSearchKindFilter(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "models.py"), []byte("class User: pass\nAPI_URL = 'x'\n"), 0644)

	args, _ := json.Marshal(map[string]interface{}{
		"query": "User",
		"root":  dir,
		"kinds": []string{"class"},
	})
	result := handleToolCall("syms_search", args)
	if result.IsError {
		t.Fatalf("unexpected error: %s", result.Content[0].Text)
	}

	var results []SearchResult
	decodeStructured(t, result, &results)
	if len(results) == 0 {
		t.Fatal("expected search results")
	}
	for _, r := range results {
		if r.Symbol.Kind != "class" {
			t.Fatalf("expected only class results, got %q", r.Symbol.Kind)
		}
	}
}

func TestHandleRefs(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "a.py"), []byte("def foo(x):\n    return x\n"), 0644)
	os.WriteFile(filepath.Join(dir, "b.py"), []byte("from a import foo\nfoo(1)\n"), 0644)

	args, _ := json.Marshal(map[string]interface{}{
		"query": "foo",
		"root":  dir,
	})
	result := handleToolCall("syms_refs", args)
	if result.IsError {
		t.Fatalf("unexpected error: %s", result.Content[0].Text)
	}

	var parsed SymbolEdgesResult
	decodeStructured(t, result, &parsed)
	if len(parsed.Definitions) == 0 {
		t.Fatal("expected definitions")
	}
	if len(parsed.References) == 0 {
		t.Fatal("expected references")
	}
}

func TestHandleListIncludeRanges(t *testing.T) {
	dir := t.TempDir()
	f := filepath.Join(dir, "test.go")
	os.WriteFile(f, []byte("package main\nfunc main() {}\n"), 0644)

	args, _ := json.Marshal(map[string]interface{}{
		"paths":          []string{f},
		"include_ranges": true,
	})
	result := handleToolCall("syms_list", args)
	if result.IsError {
		t.Fatalf("unexpected error: %s", result.Content[0].Text)
	}

	var results []SymbolResult
	decodeStructured(t, result, &results)
	if len(results) != 1 || len(results[0].Symbols) == 0 {
		t.Fatalf("unexpected results: %+v", results)
	}
	s := results[0].Symbols[0]
	if s.StartLine == nil || s.EndLine == nil || s.StartCol == nil || s.EndCol == nil {
		t.Fatalf("expected range fields in symbol, got %+v", s)
	}
}

func TestHandleChanged(t *testing.T) {
	dir := t.TempDir()

	// Requires a real git repo
	if err := exec.Command("git", "-C", dir, "init").Run(); err != nil {
		t.Skip("git not available")
	}
	exec.Command("git", "-C", dir, "config", "user.email", "test@test.com").Run()
	exec.Command("git", "-C", dir, "config", "user.name", "Test").Run()

	// Commit initial state
	os.WriteFile(filepath.Join(dir, "a.py"), []byte("import b\n"), 0644)
	os.WriteFile(filepath.Join(dir, "b.py"), []byte("def foo(): pass\n"), 0644)
	exec.Command("git", "-C", dir, "add", ".").Run()
	exec.Command("git", "-C", dir, "commit", "-m", "init").Run()

	// Modify a tracked file so it shows in git diff
	os.WriteFile(filepath.Join(dir, "b.py"), []byte("def foo(): pass\ndef bar(): pass\n"), 0644)

	args, _ := json.Marshal(map[string]interface{}{"root": dir})
	result := handleToolCall("syms_changed", args)

	if result.IsError {
		t.Fatalf("unexpected error: %s", result.Content[0].Text)
	}

	var parsed map[string]interface{}
	decodeStructured(t, result, &parsed)
	if parsed["changed_files"] == nil {
		t.Error("result missing 'changed_files'")
	}
	if parsed["total_impact"] == nil {
		t.Error("result missing 'total_impact'")
	}
}

func TestHandleChangedNoGit(t *testing.T) {
	// Non-git directory should return an error, not panic
	dir := t.TempDir()
	args, _ := json.Marshal(map[string]interface{}{"root": dir})
	result := handleToolCall("syms_changed", args)
	if !result.IsError {
		t.Error("expected error for non-git directory")
	}
}

func TestHandleInvalidArgs(t *testing.T) {
	result := handleToolCall("syms_list", []byte(`{invalid json`))
	if !result.IsError {
		t.Error("expected error for invalid JSON")
	}
}

func TestTextResult(t *testing.T) {
	r := textResult("hello")
	if r.IsError {
		t.Error("unexpected error")
	}
	if r.Content[0].Text != "hello" {
		t.Errorf("got %q, want 'hello'", r.Content[0].Text)
	}
	if r.StructuredContent != nil {
		t.Error("expected no structuredContent for textResult")
	}
}

func TestErrResult(t *testing.T) {
	r := errResult("bad")
	if !r.IsError {
		t.Error("expected isError=true")
	}
	if r.Content[0].Text != "bad" {
		t.Errorf("got %q, want 'bad'", r.Content[0].Text)
	}
	if r.StructuredContent != nil {
		t.Error("expected no structuredContent for errResult")
	}
}

func TestReadRPCMessageLineMode(t *testing.T) {
	input := `{"jsonrpc":"2.0","id":1,"method":"ping"}` + "\n"
	msg, mode, err := readRPCMessage(bufio.NewReader(strings.NewReader(input)))
	if err != nil {
		t.Fatalf("readRPCMessage error: %v", err)
	}
	if mode != transportLine {
		t.Fatalf("expected line mode, got %q", mode)
	}
	var req jsonRPCRequest
	if err := json.Unmarshal(msg, &req); err != nil {
		t.Fatalf("invalid json payload: %v", err)
	}
	if req.Method != "ping" {
		t.Fatalf("expected ping method, got %q", req.Method)
	}
}

func TestReadRPCMessageHeaderMode(t *testing.T) {
	body := `{"jsonrpc":"2.0","id":1,"method":"ping"}`
	input := "Content-Length: " + strconv.Itoa(len(body)) + "\r\n\r\n" + body
	msg, mode, err := readRPCMessage(bufio.NewReader(strings.NewReader(input)))
	if err != nil {
		t.Fatalf("readRPCMessage error: %v", err)
	}
	if mode != transportHeader {
		t.Fatalf("expected header mode, got %q", mode)
	}
	if string(msg) != body {
		t.Fatalf("unexpected body: %q", string(msg))
	}
}

func TestWriteRPCResponseHeaderMode(t *testing.T) {
	resp := jsonRPCResponse{
		JSONRPC: "2.0",
		ID:      json.RawMessage("1"),
		Result:  map[string]string{"ok": "yes"},
	}
	var out bytes.Buffer
	if err := writeRPCResponse(&out, transportHeader, resp); err != nil {
		t.Fatalf("writeRPCResponse error: %v", err)
	}
	s := out.String()
	if !strings.HasPrefix(s, "Content-Length: ") {
		t.Fatalf("missing content-length header: %q", s)
	}
	if !strings.Contains(s, "\r\n\r\n") {
		t.Fatalf("missing header/body separator: %q", s)
	}
}

func TestWriteRPCResponseLineMode(t *testing.T) {
	resp := jsonRPCResponse{
		JSONRPC: "2.0",
		ID:      json.RawMessage("1"),
		Result:  map[string]string{"ok": "yes"},
	}
	var out bytes.Buffer
	if err := writeRPCResponse(&out, transportLine, resp); err != nil {
		t.Fatalf("writeRPCResponse error: %v", err)
	}
	s := out.String()
	if !strings.HasSuffix(s, "\n") {
		t.Fatalf("expected newline-delimited output, got %q", s)
	}
	var parsed jsonRPCResponse
	if err := json.Unmarshal([]byte(strings.TrimSpace(s)), &parsed); err != nil {
		t.Fatalf("line response is not valid json: %v", err)
	}
}
