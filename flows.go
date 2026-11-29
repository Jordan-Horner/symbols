package main

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"unicode"
)

// ── Data structures ────────────────────────────────────────────────────────

// SymbolNode identifies a unique symbol in the project call graph.
type SymbolNode struct {
	File     string `json:"file"`
	Name     string `json:"name"`
	Kind     string `json:"kind"`
	Line     int    `json:"line"`
	Start    int    `json:"start_line,omitempty"`
	End      int    `json:"end_line,omitempty"`
	Exported bool   `json:"exported"`
}

// CallGraph is a symbol-level directed graph.
type CallGraph struct {
	Root    string
	Nodes   map[string]*SymbolNode // key = "relFile:Name"
	Callees map[string][]string    // forward: key → keys it calls
	Callers map[string][]string    // reverse: key → keys that call it
	Hubs    map[string]bool        // nodes with caller count in top 5% — utility sinks
}

// FlowStep is a single step in an execution flow.
type FlowStep struct {
	Name string `json:"name"`
	File string `json:"file"`
	Line int    `json:"line"`
	Kind string `json:"kind"`
}

// FlowTrace is a single execution path through the call graph.
type FlowTrace struct {
	Label    string     `json:"label"`
	Steps    []FlowStep `json:"steps"`
	Length   int        `json:"length"`
	CrossDir bool       `json:"cross_directory"`
}

// FlowsResult is the top-level output of the flows command.
type FlowsResult struct {
	TotalSymbols   int         `json:"total_symbols"`
	TotalCallEdges int         `json:"total_call_edges"`
	Entrypoints    int         `json:"entrypoints_evaluated"`
	Flows          []FlowTrace `json:"flows"`
}

// FlowTree is a merged tree of execution flows from a common root.
type FlowTree struct {
	Step     FlowStep    `json:"step"`
	Children []*FlowTree `json:"children,omitempty"`
	Leaf     bool        `json:"leaf,omitempty"` // true if a flow terminates here
}

// FlowTreeResult wraps a tree with metadata.
type FlowTreeResult struct {
	Root      *FlowTree `json:"root"`
	FlowCount int       `json:"flow_count"`
	MaxDepth  int       `json:"max_depth"`
}

// BuildFlowTree merges flat FlowTraces into a tree structure.
func BuildFlowTree(flows []FlowTrace) *FlowTreeResult {
	if len(flows) == 0 {
		return nil
	}

	// All flows share the same root step (first step of first flow)
	rootStep := flows[0].Steps[0]
	root := &FlowTree{Step: rootStep}

	maxDepth := 0
	for _, flow := range flows {
		if flow.Length > maxDepth {
			maxDepth = flow.Length
		}
		node := root
		for _, step := range flow.Steps[1:] {
			// Find or create child
			var child *FlowTree
			for _, c := range node.Children {
				if c.Step.File == step.File && c.Step.Name == step.Name {
					child = c
					break
				}
			}
			if child == nil {
				child = &FlowTree{Step: step}
				node.Children = append(node.Children, child)
			}
			node = child
		}
		node.Leaf = true
	}

	return &FlowTreeResult{
		Root:      root,
		FlowCount: len(flows),
		MaxDepth:  maxDepth,
	}
}

// FormatFlowTree renders a flow tree as indented text.
func FormatFlowTree(query string, result *FlowTreeResult) string {
	if result == nil || result.Root == nil {
		return fmt.Sprintf("No execution flows found from \"%s\"\n", query)
	}

	var b strings.Builder
	fmt.Fprintf(&b, "Execution flows from \"%s\": %d flows, max depth %d\n\n",
		query, result.FlowCount, result.MaxDepth)

	var render func(node *FlowTree, prefix string, isLast bool, isRoot bool)
	render = func(node *FlowTree, prefix string, isLast bool, isRoot bool) {
		if isRoot {
			fmt.Fprintf(&b, "%s  %s:%d\n", node.Step.Name, node.Step.File, node.Step.Line)
		} else {
			connector := "├→ "
			if isLast {
				connector = "└→ "
			}
			fmt.Fprintf(&b, "%s%s%s  %s:%d\n", prefix, connector, node.Step.Name, node.Step.File, node.Step.Line)
		}

		childPrefix := prefix
		if !isRoot {
			if isLast {
				childPrefix += "   "
			} else {
				childPrefix += "│  "
			}
		}

		for i, child := range node.Children {
			render(child, childPrefix, i == len(node.Children)-1, false)
		}
	}

	render(result.Root, "", true, true)
	return b.String()
}

// ── Call graph construction ────────────────────────────────────────────────

func nodeKey(relFile, name string) string {
	return relFile + ":" + name
}

// fileContentsCache reads files in parallel and returns a map of absPath → lines.
type fileCache struct {
	mu    sync.RWMutex
	lines map[string][]string
}

func newFileCache() *fileCache {
	return &fileCache{lines: make(map[string][]string)}
}

func (fc *fileCache) load(absPath string) []string {
	fc.mu.RLock()
	if lines, ok := fc.lines[absPath]; ok {
		fc.mu.RUnlock()
		return lines
	}
	fc.mu.RUnlock()

	data, err := os.ReadFile(absPath)
	if err != nil {
		return nil
	}
	lines := strings.Split(string(data), "\n")

	fc.mu.Lock()
	fc.lines[absPath] = lines
	fc.mu.Unlock()
	return lines
}

// BuildCallGraph builds a symbol-level call graph for a project.
func BuildCallGraph(root string, files []string) *CallGraph {
	absRoot, _ := filepath.Abs(root)
	relPath := func(abs string) string {
		r, err := filepath.Rel(absRoot, abs)
		if err != nil {
			return abs
		}
		return filepath.ToSlash(r)
	}

	// Step 1: Extract symbols with ranges + exports
	symbolResults := ExtractSymbolsParallelWithExports(files, ExtractionOptions{IncludeRanges: true})

	// Step 2: Build file-level dep graph
	depGraph := BuildGraph(root, files)

	// Step 3: Build symbol lookup structures
	cg := &CallGraph{
		Root:    absRoot,
		Nodes:   make(map[string]*SymbolNode),
		Callees: make(map[string][]string),
		Callers: make(map[string][]string),
	}

	// Map from absPath → []SymbolNode (for scanning candidates)
	fileSymbols := make(map[string][]*SymbolNode)

	for _, sr := range symbolResults {
		absFile, err := filepath.Abs(sr.File)
		if err != nil {
			continue
		}
		rel := relPath(absFile)
		for _, sym := range sr.Symbols {
			exported := sym.Exported != nil && *sym.Exported
			start := 0
			end := 0
			if sym.StartLine != nil {
				start = *sym.StartLine
			}
			if sym.EndLine != nil {
				end = *sym.EndLine
			}
			bareName := symbolBaseName(sym.Name)
			node := &SymbolNode{
				File:     rel,
				Name:     bareName,
				Kind:     normalizeKind(sym.Kind),
				Line:     sym.Line,
				Start:    start,
				End:      end,
				Exported: exported,
			}
			key := nodeKey(rel, bareName)
			cg.Nodes[key] = node
			fileSymbols[absFile] = append(fileSymbols[absFile], node)
		}
	}

	// Step 4: Build call edges by scanning function bodies
	fc := newFileCache()
	var mu sync.Mutex
	var wg sync.WaitGroup
	sem := make(chan struct{}, 32)

	for absFile, nodes := range fileSymbols {
		wg.Add(1)
		go func(absFile string, nodes []*SymbolNode) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()

			rel := relPath(absFile)
			lines := fc.load(absFile)
			if lines == nil {
				return
			}

			// Collect candidate symbols from imported files + same file
			importedFiles := make(map[string]bool)
			importedFiles[absFile] = true // same-file calls
			if deps := depGraph.Edges[absFile]; deps != nil {
				for dep := range deps {
					importedFiles[dep] = true
				}
			}

			// Build candidate name → keys mapping (scoped by imports)
			candidates := make(map[string][]string) // bareName → []key
			for depFile := range importedFiles {
				for _, sym := range fileSymbols[depFile] {
					if len(sym.Name) < 3 {
						continue // skip short names like id, ok, err
					}
					key := nodeKey(sym.File, sym.Name)
					candidates[sym.Name] = append(candidates[sym.Name], key)
				}
			}

			if len(candidates) == 0 {
				return
			}

			// Build regex from candidate names
			pattern := buildCandidatePattern(candidates)
			if pattern == nil {
				return
			}

			// For each function in this file, scan its body
			for _, fn := range nodes {
				if !isFlowFunctionKind(fn.Kind) {
					continue
				}
				if fn.Start == 0 || fn.End == 0 || fn.End < fn.Start {
					continue
				}
				fnKey := nodeKey(rel, fn.Name)

				// Scan body lines (1-indexed to 0-indexed)
				startIdx := fn.Start - 1
				endIdx := fn.End
				if endIdx > len(lines) {
					endIdx = len(lines)
				}
				if startIdx < 0 {
					startIdx = 0
				}

				seen := make(map[string]bool) // dedupe edges per function
				for i := startIdx; i < endIdx; i++ {
					matches := pattern.FindAllString(lines[i], -1)
					for _, m := range matches {
						if m == fn.Name {
							continue // skip self-reference
						}
						keys := candidates[m]
						for _, targetKey := range keys {
							if targetKey == fnKey {
								continue
							}
							if !seen[targetKey] {
								seen[targetKey] = true
								mu.Lock()
								cg.Callees[fnKey] = append(cg.Callees[fnKey], targetKey)
								cg.Callers[targetKey] = append(cg.Callers[targetKey], fnKey)
								mu.Unlock()
							}
						}
					}
				}
			}
		}(absFile, nodes)
	}
	wg.Wait()

	// Compute hub nodes: K-Core for dense clusters + caller-count for sinks.
	cg.Hubs = computeHubs(cg)

	return cg
}

// computeHubs identifies utility sinks using two complementary signals:
//
//  1. K-Core decomposition — finds the dense utility core (nodes in the
//     innermost k-core are tightly interconnected utilities).
//  2. Caller-count threshold — catches high-in-degree leaf sinks that
//     k-core misses because they're not in a dense clique (e.g. _text,
//     record_kind — many callers, few callees).
//
// A node is a hub if either signal fires.
func computeHubs(cg *CallGraph) map[string]bool {
	if len(cg.Nodes) == 0 {
		return nil
	}

	hubs := make(map[string]bool)

	// ── Signal 1: K-Core decomposition ──────────────────────────────────
	degree := make(map[string]int, len(cg.Nodes))
	for key := range cg.Nodes {
		degree[key] = len(cg.Callers[key]) + len(cg.Callees[key])
	}

	coreNum := make(map[string]int, len(degree))
	removed := make(map[string]bool)
	maxCore := 0

	type nd struct {
		key string
		deg int
	}
	var ordered []nd
	for key, d := range degree {
		ordered = append(ordered, nd{key, d})
	}
	sort.Slice(ordered, func(i, j int) bool {
		if ordered[i].deg == ordered[j].deg {
			return ordered[i].key < ordered[j].key
		}
		return ordered[i].deg < ordered[j].deg
	})

	for _, n := range ordered {
		if removed[n.key] {
			continue
		}
		k := degree[n.key]
		coreNum[n.key] = k
		if k > maxCore {
			maxCore = k
		}
		removed[n.key] = true
		for _, callee := range cg.Callees[n.key] {
			if !removed[callee] && degree[callee] > k {
				degree[callee]--
			}
		}
		for _, caller := range cg.Callers[n.key] {
			if !removed[caller] && degree[caller] > k {
				degree[caller]--
			}
		}
	}

	if maxCore >= 4 {
		coreThreshold := maxCore * 3 / 4
		if coreThreshold < 4 {
			coreThreshold = 4
		}
		for key, core := range coreNum {
			if core >= coreThreshold {
				hubs[key] = true
			}
		}
	}

	// ── Signal 2: High in-degree sinks ──────────────────────────────────
	// Nodes with many callers relative to callees are utility sinks.
	// Threshold: >= 6 callers AND callers >= 3× callees.
	for key := range cg.Nodes {
		callerCount := len(cg.Callers[key])
		calleeCount := len(cg.Callees[key])
		if callerCount >= 6 && callerCount >= 3*(calleeCount+1) {
			hubs[key] = true
		}
	}

	if len(hubs) == 0 {
		return nil
	}
	return hubs
}

// buildCandidatePattern builds a single regex matching any of the candidate names
// with word boundaries.
func buildCandidatePattern(candidates map[string][]string) *regexp.Regexp {
	names := make([]string, 0, len(candidates))
	for name := range candidates {
		names = append(names, regexp.QuoteMeta(name))
	}
	if len(names) == 0 {
		return nil
	}
	// Sort longest first so regex engine prefers longer matches
	sort.Slice(names, func(i, j int) bool { return len(names[i]) > len(names[j]) })
	pattern := `\b(` + strings.Join(names, "|") + `)\b`
	re, err := regexp.Compile(pattern)
	if err != nil {
		return nil
	}
	return re
}

func isFlowFunctionKind(kind string) bool {
	k := strings.ToLower(kind)
	switch {
	case k == "function", k == "def", k == "async def", k == "method",
		k == "async function", k == "export function":
		return true
	case strings.Contains(k, "function"), strings.Contains(k, "def"):
		return true
	}
	return false
}

// ── Entrypoint scoring ─────────────────────────────────────────────────────

type scoredEntry struct {
	Key   string
	Node  *SymbolNode
	Score float64
}

var testPathParts = []string{
	"/test/", "/tests/", "/__tests__/", "/test_", "_test.",
	".test.", ".spec.", "/spec/", "/specs/",
}

func isTestFile(path string) bool {
	lp := "/" + strings.ToLower(filepath.ToSlash(path))
	for _, part := range testPathParts {
		if strings.Contains(lp, part) {
			return true
		}
	}
	return false
}

// Boost patterns: likely entrypoints
var boostPrefixes = []string{
	"handle", "dispatch", "process", "execute", "perform",
	"run", "start", "bootstrap", "init", "setup", "configure",
	"trigger", "fire", "emit", "serve",
}
var boostSuffixes = []string{
	"handler", "controller", "route", "endpoint", "action",
	"command", "task", "job", "worker", "service",
}
var boostExact = map[string]bool{
	"main": true, "app": true,
}

// Penalize patterns: utility functions
var penalizePrefixes = []string{
	"get", "set", "is", "has", "can", "should", "will", "did",
	"format", "parse", "validate", "convert", "transform",
	"log", "debug", "error", "warn", "info",
	"to", "from", "encode", "decode", "serialize", "deserialize",
	"clone", "copy", "merge", "extend", "assign",
	"filter", "map", "reduce", "sort", "find",
}
var penalizeSuffixes = []string{
	"helper", "util", "utils", "utility",
}

func nameMultiplier(name string) float64 {
	lower := strings.ToLower(name)

	if boostExact[lower] {
		return 3.0
	}
	for _, p := range boostPrefixes {
		if strings.HasPrefix(lower, p) {
			return 2.0
		}
	}
	for _, s := range boostSuffixes {
		if strings.HasSuffix(lower, s) {
			return 2.0
		}
	}
	for _, p := range penalizePrefixes {
		if strings.HasPrefix(lower, p) && len(lower) > len(p) && unicode.IsUpper(rune(name[len(p)])) {
			return 0.3
		}
	}
	for _, s := range penalizeSuffixes {
		if strings.HasSuffix(lower, s) {
			return 0.3
		}
	}
	return 1.0
}

// ScoreEntrypoints scores all function-like symbols and returns top candidates.
func ScoreEntrypoints(cg *CallGraph, limit int) []scoredEntry {
	var candidates []scoredEntry

	for key, node := range cg.Nodes {
		if !isFlowFunctionKind(node.Kind) {
			continue
		}
		if isTestFile(node.File) {
			continue
		}

		calleeCount := float64(len(cg.Callees[key]))
		callerCount := float64(len(cg.Callers[key]))

		if calleeCount == 0 {
			continue // leaf nodes can't be entrypoints
		}

		score := calleeCount / (callerCount + 1.0)

		// Export multiplier
		if node.Exported {
			score *= 2.0
		}

		// Name multiplier
		score *= nameMultiplier(node.Name)

		candidates = append(candidates, scoredEntry{Key: key, Node: node, Score: score})
	}

	sort.Slice(candidates, func(i, j int) bool {
		if candidates[i].Score == candidates[j].Score {
			return candidates[i].Key < candidates[j].Key
		}
		return candidates[i].Score > candidates[j].Score
	})

	if len(candidates) > limit {
		candidates = candidates[:limit]
	}
	return candidates
}

// ── Flow tracing ───────────────────────────────────────────────────────────

const (
	defaultMaxDepth   = 10
	defaultMaxBranch  = 4
	defaultMinLength  = 3
	defaultMaxFlows   = 75
	defaultEntryLimit = 200
)

// TraceFlows traces execution flows from scored entrypoints.
func TraceFlows(cg *CallGraph, entrypoints []scoredEntry, maxDepth int) []FlowTrace {
	if maxDepth <= 0 {
		maxDepth = defaultMaxDepth
	}

	var allTraces []FlowTrace
	seen := make(map[string]bool) // deduplicate identical traces

	for _, entry := range entrypoints {
		traces := traceFrom(cg, entry.Key, maxDepth)
		for _, t := range traces {
			sig := traceSignature(t)
			if !seen[sig] {
				seen[sig] = true
				allTraces = append(allTraces, t)
			}
		}
	}

	// Deduplication passes
	allTraces = removeSubsetTraces(allTraces)
	allTraces = dedupByEndpoints(allTraces)

	// Sort by length descending, then label
	sort.Slice(allTraces, func(i, j int) bool {
		if allTraces[i].Length != allTraces[j].Length {
			return allTraces[i].Length > allTraces[j].Length
		}
		return allTraces[i].Label < allTraces[j].Label
	})

	if len(allTraces) > defaultMaxFlows {
		allTraces = allTraces[:defaultMaxFlows]
	}
	return allTraces
}

func traceFrom(cg *CallGraph, startKey string, maxDepth int) []FlowTrace {
	var traces []FlowTrace
	visited := make(map[string]bool)
	visited[startKey] = true

	var walk func(path []string)
	walk = func(path []string) {
		if len(traces) >= defaultMaxFlows {
			return
		}
		current := path[len(path)-1]

		// Hub pruning: if we just stepped into a hub node (not the start),
		// treat it as a terminal — include it but don't follow its callees.
		if current != startKey && cg.Hubs[current] {
			if len(path) >= defaultMinLength {
				traces = append(traces, buildFlowTrace(cg, path))
			}
			return
		}

		callees := cg.Callees[current]

		if len(callees) == 0 || len(path) >= min(maxDepth, 64) {
			if len(path) >= defaultMinLength {
				traces = append(traces, buildFlowTrace(cg, path))
			}
			return
		}

		// Sort callees: prefer non-hub nodes with more callees (deeper paths)
		type calleeSortable struct {
			key   string
			count int
			isHub bool
		}
		sorted := make([]calleeSortable, 0, len(callees))
		for _, c := range callees {
			if !visited[c] {
				sorted = append(sorted, calleeSortable{c, len(cg.Callees[c]), cg.Hubs[c]})
			}
		}
		sort.Slice(sorted, func(i, j int) bool {
			// Non-hubs first, then by callee count
			if sorted[i].isHub != sorted[j].isHub {
				return !sorted[i].isHub
			}
			if sorted[i].count == sorted[j].count {
				return sorted[i].key < sorted[j].key
			}
			return sorted[i].count > sorted[j].count
		})

		if len(sorted) == 0 {
			// All callees lead to cycles
			if len(path) >= defaultMinLength {
				traces = append(traces, buildFlowTrace(cg, path))
			}
			return
		}

		limit := defaultMaxBranch
		if limit > len(sorted) {
			limit = len(sorted)
		}
		for i := 0; i < limit; i++ {
			c := sorted[i].key
			visited[c] = true
			walk(append(path, c))
			delete(visited, c)
		}
	}

	walk([]string{startKey})
	return traces
}

func buildFlowTrace(cg *CallGraph, path []string) FlowTrace {
	steps := make([]FlowStep, len(path))
	dirs := make(map[string]bool)

	for i, key := range path {
		node := cg.Nodes[key]
		if node == nil {
			steps[i] = FlowStep{Name: key, File: "?", Kind: "?"}
			continue
		}
		steps[i] = FlowStep{
			Name: node.Name,
			File: node.File,
			Line: node.Line,
			Kind: node.Kind,
		}
		dirs[filepath.Dir(node.File)] = true
	}

	entry := steps[0].Name
	terminal := steps[len(steps)-1].Name

	return FlowTrace{
		Label:    entry + " -> " + terminal,
		Steps:    steps,
		Length:   len(steps),
		CrossDir: len(dirs) > 1,
	}
}

func traceSignature(t FlowTrace) string {
	parts := make([]string, len(t.Steps))
	for i, s := range t.Steps {
		parts[i] = s.File + ":" + s.Name
	}
	return strings.Join(parts, "→")
}

type flowStepKey struct{ file, name string }

// removeSubsetTraces removes traces that are strict subsets of longer traces.
func removeSubsetTraces(traces []FlowTrace) []FlowTrace {
	// Sort longest first
	sort.Slice(traces, func(i, j int) bool {
		return traces[i].Length > traces[j].Length
	})

	var kept []FlowTrace
	keptSigs := make([][]flowStepKey, 0)

	for _, t := range traces {
		sig := make([]flowStepKey, len(t.Steps))
		for i, s := range t.Steps {
			sig[i] = flowStepKey{s.File, s.Name}
		}

		isSubset := false
		for _, longer := range keptSigs {
			if isSubsequence(sig, longer) {
				isSubset = true
				break
			}
		}
		if !isSubset {
			kept = append(kept, t)
			keptSigs = append(keptSigs, sig)
		}
	}
	return kept
}

func isSubsequence(short, long []flowStepKey) bool {
	if len(short) >= len(long) {
		return false
	}
	// Check if short appears as a contiguous subsequence in long
	for i := 0; i <= len(long)-len(short); i++ {
		match := true
		for j := 0; j < len(short); j++ {
			if long[i+j] != short[j] {
				match = false
				break
			}
		}
		if match {
			return true
		}
	}
	return false
}

// dedupByEndpoints keeps only the longest trace for each entry→terminal pair.
func dedupByEndpoints(traces []FlowTrace) []FlowTrace {
	type endpoint struct{ entry, terminal string }
	best := make(map[endpoint]int) // endpoint → index in traces

	// Already sorted longest first from removeSubsetTraces
	for i, t := range traces {
		if len(t.Steps) == 0 {
			continue
		}
		ep := endpoint{
			entry:    t.Steps[0].File + ":" + t.Steps[0].Name,
			terminal: t.Steps[len(t.Steps)-1].File + ":" + t.Steps[len(t.Steps)-1].Name,
		}
		if _, exists := best[ep]; !exists {
			best[ep] = i
		}
	}

	kept := make(map[int]bool)
	for _, idx := range best {
		kept[idx] = true
	}

	var result []FlowTrace
	for i, t := range traces {
		if kept[i] {
			result = append(result, t)
		}
	}
	return result
}

// ── Trace from a specific symbol ───────────────────────────────────────────

// TraceSymbol finds a symbol and traces forward from it.
func TraceSymbol(cg *CallGraph, query string, maxDepth int) []FlowTrace {
	if maxDepth <= 0 {
		maxDepth = defaultMaxDepth
	}

	// Find matching nodes
	queryLower := strings.ToLower(query)
	var matches []string
	for key, node := range cg.Nodes {
		if strings.ToLower(node.Name) == queryLower {
			matches = append(matches, key)
		}
	}

	if len(matches) == 0 {
		// Try prefix match
		for key, node := range cg.Nodes {
			if strings.HasPrefix(strings.ToLower(node.Name), queryLower) {
				matches = append(matches, key)
			}
		}
	}

	var allTraces []FlowTrace
	seen := make(map[string]bool)

	sort.Strings(matches)
	for _, key := range matches {
		traces := traceFrom(cg, key, maxDepth)
		for _, t := range traces {
			sig := traceSignature(t)
			if !seen[sig] {
				seen[sig] = true
				allTraces = append(allTraces, t)
			}
		}
	}

	allTraces = removeSubsetTraces(allTraces)
	allTraces = dedupByEndpoints(allTraces)

	sort.Slice(allTraces, func(i, j int) bool {
		if allTraces[i].Length != allTraces[j].Length {
			return allTraces[i].Length > allTraces[j].Length
		}
		return allTraces[i].Label < allTraces[j].Label
	})

	return allTraces
}

// ── Formatting ─────────────────────────────────────────────────────────────

// FormatFlowsText formats flows as human-readable text output.
func FormatFlowsText(result FlowsResult) string {
	var b strings.Builder

	fmt.Fprintf(&b, "Execution flows: %d (%d symbols, %d call edges, %d entrypoints)\n\n",
		len(result.Flows), result.TotalSymbols, result.TotalCallEdges, result.Entrypoints)

	if len(result.Flows) == 0 {
		b.WriteString("  (no flows detected)\n")
		return b.String()
	}

	for i, flow := range result.Flows {
		meta := fmt.Sprintf("[%d steps", flow.Length)
		if flow.CrossDir {
			meta += ", cross-directory"
		}
		meta += "]"

		fmt.Fprintf(&b, " %2d. %s\n", i+1, flow.Label)
		fmt.Fprintf(&b, "     %s\n", meta)

		// Find max name length for alignment
		maxName := 0
		for _, s := range flow.Steps {
			if len(s.Name) > maxName {
				maxName = len(s.Name)
			}
		}

		for _, s := range flow.Steps {
			fmt.Fprintf(&b, "     %-*s  %s:%d\n", maxName, s.Name, s.File, s.Line)
		}
		b.WriteString("\n")
	}

	return b.String()
}

// FormatTraceText formats trace results for a single symbol query.
func FormatTraceText(query string, flows []FlowTrace) string {
	var b strings.Builder

	if len(flows) == 0 {
		fmt.Fprintf(&b, "No execution flows found from \"%s\"\n", query)
		return b.String()
	}

	fmt.Fprintf(&b, "Execution flows from \"%s\": %d found\n\n", query, len(flows))

	for i, flow := range flows {
		meta := fmt.Sprintf("[%d steps", flow.Length)
		if flow.CrossDir {
			meta += ", cross-directory"
		}
		meta += "]"

		fmt.Fprintf(&b, " %2d. %s\n", i+1, flow.Label)
		fmt.Fprintf(&b, "     %s\n", meta)

		maxName := 0
		for _, s := range flow.Steps {
			if len(s.Name) > maxName {
				maxName = len(s.Name)
			}
		}

		for _, s := range flow.Steps {
			fmt.Fprintf(&b, "     %-*s  %s:%d\n", maxName, s.Name, s.File, s.Line)
		}
		b.WriteString("\n")
	}

	return b.String()
}

// ── Convenience: full pipeline ─────────────────────────────────────────────

// DetectFlows runs the full flow detection pipeline.
func DetectFlows(root string, files []string, maxDepth int, maxFlows int) FlowsResult {
	cg := BuildCallGraph(root, files)

	entrypoints := ScoreEntrypoints(cg, defaultEntryLimit)

	flows := TraceFlows(cg, entrypoints, maxDepth)
	if maxFlows > 0 && len(flows) > maxFlows {
		flows = flows[:maxFlows]
	}

	totalEdges := 0
	for _, callees := range cg.Callees {
		totalEdges += len(callees)
	}

	return FlowsResult{
		TotalSymbols:   len(cg.Nodes),
		TotalCallEdges: totalEdges,
		Entrypoints:    len(entrypoints),
		Flows:          flows,
	}
}
