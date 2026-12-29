package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
)

// ── Skip directories ────────────────────────────────────────────────────────

var skipDirs = map[string]bool{
	".git": true, "node_modules": true, "__pycache__": true,
	"dist": true, "build": true, ".venv": true, "venv": true,
	".tox": true, ".mypy_cache": true, ".next": true, ".nuxt": true,
	"storybook-static": true, "coverage": true, ".turbo": true,
	".parcel-cache": true, "target": true, "vendor": true,
	"Pods": true, ".gradle": true, "bin": true, "obj": true,
}

// ── File collection ─────────────────────────────────────────────────────────

func collectFiles(paths []string, recursive bool) []string {
	var files []string
	for _, p := range paths {
		info, err := os.Stat(p)
		if err != nil {
			fmt.Fprintf(os.Stderr, "warning: %s not found\n", p)
			continue
		}
		if !info.IsDir() {
			ext := strings.ToLower(filepath.Ext(p))
			if sourceExts[ext] {
				abs, err := filepath.Abs(p)
				if err != nil {
					fmt.Fprintf(os.Stderr, "warning: %s: %v\n", p, err)
					continue
				}
				files = append(files, abs)
			}
			continue
		}
		if recursive {
			filepath.Walk(p, func(path string, info os.FileInfo, err error) error {
				if err != nil {
					fmt.Fprintf(os.Stderr, "warning: %s: %v\n", path, err)
					return nil
				}
				if info.IsDir() {
					name := info.Name()
					if skipDirs[name] || (strings.HasPrefix(name, ".") && name != ".") {
						return filepath.SkipDir
					}
					return nil
				}
				ext := strings.ToLower(filepath.Ext(path))
				if sourceExts[ext] {
					abs, err := filepath.Abs(path)
					if err != nil {
						fmt.Fprintf(os.Stderr, "warning: %s: %v\n", path, err)
						return nil
					}
					files = append(files, abs)
				}
				return nil
			})
		} else {
			entries, err := os.ReadDir(p)
			if err != nil {
				continue
			}
			for _, e := range entries {
				if e.IsDir() {
					continue
				}
				ext := strings.ToLower(filepath.Ext(e.Name()))
				if sourceExts[ext] {
					abs, err := filepath.Abs(filepath.Join(p, e.Name()))
					if err != nil {
						fmt.Fprintf(os.Stderr, "warning: %s: %v\n", e.Name(), err)
						continue
					}
					files = append(files, abs)
				}
			}
		}
	}
	sort.Strings(files)
	return files
}

func findProjectRoot(start string) string {
	abs, err := filepath.Abs(start)
	if err != nil {
		return start
	}
	info, err := os.Stat(abs)
	if err == nil && !info.IsDir() {
		abs = filepath.Dir(abs)
	}
	current := abs
	for {
		for _, marker := range []string{".git", "package.json", "pyproject.toml", "tsconfig.json", "jsconfig.json"} {
			if _, err := os.Stat(filepath.Join(current, marker)); err == nil {
				return current
			}
		}
		parent := filepath.Dir(current)
		if parent == current {
			break
		}
		current = parent
	}
	return abs
}

func printJSON(v interface{}, pretty bool) {
	enc := json.NewEncoder(os.Stdout)
	if pretty {
		enc.SetIndent("", "  ")
	}
	enc.Encode(v)
}

// ── Subcommands ─────────────────────────────────────────────────────────────

// parseFlags separates flags from positional args since Go's flag package
// stops at the first non-flag argument. This allows `syms file.py --json`.
func parseFlags(args []string, fs *flag.FlagSet) []string {
	// Build set of flags that take values
	valuedFlags := make(map[string]bool)
	fs.VisitAll(func(f *flag.Flag) {
		if f.DefValue != "false" && f.DefValue != "true" {
			valuedFlags[f.Name] = true
		}
	})

	var positional []string
	var flagArgs []string
	for i := 0; i < len(args); i++ {
		if args[i] == "--" {
			positional = append(positional, args[i+1:]...)
			break
		}
		if strings.HasPrefix(args[i], "-") {
			flagArgs = append(flagArgs, args[i])
			// If this flag takes a value and next arg exists, consume it
			name := strings.TrimLeft(args[i], "-")
			if eqIdx := strings.Index(name, "="); eqIdx >= 0 {
				// --root=value form, already included
			} else if valuedFlags[name] && i+1 < len(args) {
				i++
				flagArgs = append(flagArgs, args[i])
			}
		} else {
			positional = append(positional, args[i])
		}
	}
	fs.Parse(flagArgs)
	return positional
}

type stringListFlag []string

func (s *stringListFlag) String() string {
	return strings.Join(*s, ",")
}

func (s *stringListFlag) Set(value string) error {
	*s = append(*s, value)
	return nil
}

func cmdList(args []string) {
	fs := flag.NewFlagSet("list", flag.ExitOnError)
	fs.Usage = func() {
		fmt.Fprintln(os.Stderr, "syms list - Extract top-level symbols from files")
		fmt.Fprintln(os.Stderr, "")
		fmt.Fprintln(os.Stderr, "Usage: syms list [-r] [--json] [--pretty] [--ranges] [--count] [--filter KIND[,KIND...]] <paths...>")
		fmt.Fprintln(os.Stderr, "")
		fmt.Fprintln(os.Stderr, "Flags:")
		fs.PrintDefaults()
	}
	recursive := fs.Bool("r", false, "Recursive directory scan")
	jsonOut := fs.Bool("json", false, "JSON output")
	pretty := fs.Bool("pretty", false, "Pretty-print JSON output (with --json)")
	ranges := fs.Bool("ranges", false, "Include symbol range metadata (start/end line/column)")
	count := fs.Bool("count", false, "Print symbol count instead of symbols")
	var filters stringListFlag
	fs.Var(&filters, "filter", "Filter symbols by kind (repeatable or comma-separated)")
	paths := parseFlags(args, fs)
	if len(paths) == 0 {
		fs.Usage()
		os.Exit(1)
	}

	files := collectFiles(paths, *recursive)
	if len(files) == 0 {
		fmt.Fprintln(os.Stderr, "No supported files found.")
		os.Exit(1)
	}

	results := filterSymbolResultsByKind(ExtractSymbolsParallelWithOptions(files, ExtractionOptions{IncludeRanges: *ranges}), []string(filters))
	if *count {
		if *jsonOut {
			type CountResult struct {
				File  string `json:"file"`
				Count int    `json:"count"`
			}
			var counts []CountResult
			for _, r := range results {
				counts = append(counts, CountResult{File: r.File, Count: len(r.Symbols)})
			}
			printJSON(counts, *pretty)
		} else {
			for _, r := range results {
				fmt.Printf("%s: %d symbols\n", r.File, len(r.Symbols))
			}
		}
	} else {
		if *jsonOut {
			printJSON(results, *pretty)
		} else {
			for _, r := range results {
				fmt.Println(FormatSymbolResult(r))
			}
		}
	}
}

func cmdImports(args []string) {
	fs := flag.NewFlagSet("imports", flag.ExitOnError)
	fs.Usage = func() {
		fmt.Fprintln(os.Stderr, "syms imports - Show imports for files")
		fmt.Fprintln(os.Stderr, "")
		fmt.Fprintln(os.Stderr, "Usage: syms imports [-r] [--json] [--pretty] <paths...>")
		fmt.Fprintln(os.Stderr, "")
		fmt.Fprintln(os.Stderr, "Flags:")
		fs.PrintDefaults()
	}
	recursive := fs.Bool("r", false, "Recursive directory scan")
	jsonOut := fs.Bool("json", false, "JSON output")
	pretty := fs.Bool("pretty", false, "Pretty-print JSON output (with --json)")
	paths := parseFlags(args, fs)
	if len(paths) == 0 {
		fs.Usage()
		os.Exit(1)
	}

	files := collectFiles(paths, *recursive)
	if len(files) == 0 {
		fmt.Fprintln(os.Stderr, "No supported files found.")
		os.Exit(1)
	}

	var results []ImportResult
	for _, f := range files {
		data, err := os.ReadFile(f)
		if err != nil {
			results = append(results, ImportResult{File: f, Error: err.Error()})
			continue
		}
		results = append(results, ExtractImports(f, string(data)))
	}

	if *jsonOut {
		printJSON(results, *pretty)
	} else {
		for _, r := range results {
			fmt.Println(FormatImportsText(r))
		}
	}
}

func buildGraphForFile(target string, root string) (*DepGraph, string) {
	if root == "" {
		root = findProjectRoot(target)
	}
	files := collectFiles([]string{root}, true)
	return BuildGraph(root, files), root
}

func cmdDeps(args []string) {
	fs := flag.NewFlagSet("deps", flag.ExitOnError)
	fs.Usage = func() {
		fmt.Fprintln(os.Stderr, "syms deps - Show what files a given file depends on")
		fmt.Fprintln(os.Stderr, "")
		fmt.Fprintln(os.Stderr, "Usage: syms deps [-t] [--root DIR] [--json] [--pretty] <file>")
		fmt.Fprintln(os.Stderr, "")
		fmt.Fprintln(os.Stderr, "Flags:")
		fs.PrintDefaults()
	}
	transitive := fs.Bool("t", false, "Include transitive deps")
	root := fs.String("root", "", "Project root (auto-detected if omitted)")
	jsonOut := fs.Bool("json", false, "JSON output")
	pretty := fs.Bool("pretty", false, "Pretty-print JSON output (with --json)")
	positional := parseFlags(args, fs)

	if len(positional) == 0 {
		fs.Usage()
		os.Exit(1)
	}
	file := positional[0]

	graph, graphRoot := buildGraphForFile(file, *root)
	deps := graph.Deps(file, *transitive)

	if *jsonOut {
		relDeps := make([]string, len(deps))
		for i, d := range deps {
			relDeps[i] = graph.rel(d)
		}
		printJSON(map[string]interface{}{"file": file, "deps": relDeps}, *pretty)
	} else {
		label := "depends on"
		if *transitive {
			label = "depends on (transitive)"
		}
		fmt.Println(FormatDepsText(file, deps, graphRoot, label))
	}
}

func cmdDependents(args []string) {
	fs := flag.NewFlagSet("dependents", flag.ExitOnError)
	fs.Usage = func() {
		fmt.Fprintln(os.Stderr, "syms dependents - What depends on this file?")
		fmt.Fprintln(os.Stderr, "")
		fmt.Fprintln(os.Stderr, "Usage: syms dependents [-t] [--root DIR] [--json] [--pretty] <file>")
		fmt.Fprintln(os.Stderr, "")
		fmt.Fprintln(os.Stderr, "Flags:")
		fs.PrintDefaults()
	}
	transitive := fs.Bool("t", false, "Include transitive dependents")
	root := fs.String("root", "", "Project root (auto-detected if omitted)")
	jsonOut := fs.Bool("json", false, "JSON output")
	pretty := fs.Bool("pretty", false, "Pretty-print JSON output (with --json)")
	positional := parseFlags(args, fs)

	if len(positional) == 0 {
		fs.Usage()
		os.Exit(1)
	}
	file := positional[0]

	graph, graphRoot := buildGraphForFile(file, *root)
	deps := graph.Dependents(file, *transitive)

	if *jsonOut {
		relDeps := make([]string, len(deps))
		for i, d := range deps {
			relDeps[i] = graph.rel(d)
		}
		printJSON(map[string]interface{}{"file": file, "dependents": relDeps}, *pretty)
	} else {
		label := "depended on by"
		if *transitive {
			label = "depended on by (transitive)"
		}
		fmt.Println(FormatDepsText(file, deps, graphRoot, label))
	}
}

func cmdImpact(args []string) {
	fs := flag.NewFlagSet("impact", flag.ExitOnError)
	fs.Usage = func() {
		fmt.Fprintln(os.Stderr, "syms impact - Impact analysis for a file")
		fmt.Fprintln(os.Stderr, "")
		fmt.Fprintln(os.Stderr, "Usage: syms impact [--root DIR] [--json] [--pretty] <file>")
		fmt.Fprintln(os.Stderr, "")
		fmt.Fprintln(os.Stderr, "Flags:")
		fs.PrintDefaults()
	}
	root := fs.String("root", "", "Project root (auto-detected if omitted)")
	jsonOut := fs.Bool("json", false, "JSON output")
	pretty := fs.Bool("pretty", false, "Pretty-print JSON output (with --json)")
	positional := parseFlags(args, fs)

	if len(positional) == 0 {
		fs.Usage()
		os.Exit(1)
	}
	file := positional[0]

	graph, _ := buildGraphForFile(file, *root)
	result := graph.Impact(file)

	if *jsonOut {
		printJSON(result, *pretty)
	} else {
		fmt.Println(FormatImpactText(result))
	}
}

func cmdGraph(args []string) {
	fs := flag.NewFlagSet("graph", flag.ExitOnError)
	fs.Usage = func() {
		fmt.Fprintln(os.Stderr, "syms graph - Project-wide dependency graph summary")
		fmt.Fprintln(os.Stderr, "")
		fmt.Fprintln(os.Stderr, "Usage: syms graph [--root DIR] [--json] [--pretty] [dir]")
		fmt.Fprintln(os.Stderr, "")
		fmt.Fprintln(os.Stderr, "Flags:")
		fs.PrintDefaults()
	}
	root := fs.String("root", "", "Project root (auto-detected if omitted)")
	jsonOut := fs.Bool("json", false, "JSON output")
	pretty := fs.Bool("pretty", false, "Pretty-print JSON output (with --json)")
	positional := parseFlags(args, fs)

	dir := "."
	if len(positional) > 0 {
		dir = positional[0]
	}

	graphRoot := *root
	if graphRoot == "" {
		graphRoot = findProjectRoot(dir)
	}
	files := collectFiles([]string{graphRoot}, true)
	graph := BuildGraph(graphRoot, files)
	summary := graph.Summary()

	if *jsonOut {
		printJSON(summary, *pretty)
	} else {
		fmt.Println(FormatSummaryText(summary))
	}
}

func cmdSearch(args []string) {
	fs := flag.NewFlagSet("search", flag.ExitOnError)
	fs.Usage = func() {
		fmt.Fprintln(os.Stderr, "syms search - Search for symbols by name across a project")
		fmt.Fprintln(os.Stderr, "")
		fmt.Fprintln(os.Stderr, "Usage: syms search [--root DIR] [--json] [--pretty] [--ranges] [--filter KIND[,KIND...]] <query>")
		fmt.Fprintln(os.Stderr, "")
		fmt.Fprintln(os.Stderr, "Flags:")
		fs.PrintDefaults()
		fmt.Fprintln(os.Stderr, "")
		fmt.Fprintln(os.Stderr, "Examples:")
		fmt.Fprintln(os.Stderr, "  syms search --filter class User")
		fmt.Fprintln(os.Stderr, "  syms search --filter class,function User")
	}
	root := fs.String("root", "", "Project root (auto-detected if omitted)")
	jsonOut := fs.Bool("json", false, "JSON output")
	pretty := fs.Bool("pretty", false, "Pretty-print JSON output (with --json)")
	ranges := fs.Bool("ranges", false, "Include symbol range metadata (start/end line/column)")
	var filters stringListFlag
	fs.Var(&filters, "filter", "Filter symbols by kind (repeatable or comma-separated)")
	positional := parseFlags(args, fs)

	if len(positional) == 0 {
		fs.Usage()
		os.Exit(1)
	}
	query := positional[0]

	searchRoot := *root
	if searchRoot == "" {
		searchRoot = findProjectRoot(".")
	}
	files := collectFiles([]string{searchRoot}, true)
	results := SearchSymbolsWithKindsAndOptions(searchRoot, files, query, []string(filters), ExtractionOptions{IncludeRanges: *ranges})

	if *jsonOut {
		printJSON(results, *pretty)
	} else {
		fmt.Print(FormatSearchText(results, query))
	}
}

func cmdRefs(args []string) {
	fs := flag.NewFlagSet("refs", flag.ExitOnError)
	root := fs.String("root", "", "Project root (auto-detected if omitted)")
	jsonOut := fs.Bool("json", false, "JSON output")
	pretty := fs.Bool("pretty", false, "Pretty-print JSON output (with --json)")
	ranges := fs.Bool("ranges", false, "Include symbol range metadata on definitions")
	includeDefinitions := fs.Bool("include-definitions", false, "Include definition lines in reference matches")
	positional := parseFlags(args, fs)

	if len(positional) == 0 {
		fmt.Fprintln(os.Stderr, "Usage: syms refs [--root DIR] [--json] [--pretty] [--ranges] [--include-definitions] <symbol>")
		os.Exit(1)
	}
	query := positional[0]

	searchRoot := *root
	if searchRoot == "" {
		searchRoot = findProjectRoot(".")
	}
	files := collectFiles([]string{searchRoot}, true)
	result := FindSymbolEdges(searchRoot, files, query, ExtractionOptions{IncludeRanges: *ranges}, *includeDefinitions)

	if *jsonOut {
		printJSON(result, *pretty)
	} else {
		fmt.Print(FormatSymbolEdgesText(result))
	}
}

func cmdExports(args []string) {
	fs := flag.NewFlagSet("exports", flag.ExitOnError)
	fs.Usage = func() {
		fmt.Fprintln(os.Stderr, "syms exports - Show public API surface (exported symbols only)")
		fmt.Fprintln(os.Stderr, "")
		fmt.Fprintln(os.Stderr, "Usage: syms exports [-r] [--json] [--pretty] [--ranges] [--filter KIND[,KIND...]] <paths...>")
		fmt.Fprintln(os.Stderr, "")
		fmt.Fprintln(os.Stderr, "Flags:")
		fs.PrintDefaults()
	}
	recursive := fs.Bool("r", false, "Recursive directory scan")
	jsonOut := fs.Bool("json", false, "JSON output")
	pretty := fs.Bool("pretty", false, "Pretty-print JSON output (with --json)")
	ranges := fs.Bool("ranges", false, "Include symbol range metadata (start/end line/column)")
	var filters stringListFlag
	fs.Var(&filters, "filter", "Filter symbols by kind (repeatable or comma-separated)")
	paths := parseFlags(args, fs)
	if len(paths) == 0 {
		fs.Usage()
		os.Exit(1)
	}

	files := collectFiles(paths, *recursive)
	if len(files) == 0 {
		fmt.Fprintln(os.Stderr, "No supported files found.")
		os.Exit(1)
	}

	results := ExtractSymbolsParallelWithExports(files, ExtractionOptions{IncludeRanges: *ranges})
	results = FilterExported(results)
	results = filterSymbolResultsByKind(results, []string(filters))

	if *jsonOut {
		printJSON(results, *pretty)
	} else {
		for _, r := range results {
			fmt.Println(FormatSymbolResult(r))
		}
	}
}

// Use NUL delimiters so Git emits the original filename bytes on every OS.
func changedSourceFiles(root string, staged bool, ref string) ([]string, error) {
	args := []string{"diff", "--name-only", "--relative", "-z"}
	if staged {
		args = append(args, "--cached")
	}
	if ref != "" {
		if strings.HasPrefix(ref, "-") {
			return nil, fmt.Errorf("invalid git ref %q", ref)
		}
		args = append(args, ref)
	}
	cmd := exec.Command("git", append(args, "--", ".")...)
	cmd.Dir = root
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("git diff failed: %w", err)
	}
	var files []string
	for name := range strings.SplitSeq(string(out), "\x00") {
		if sourceExts[strings.ToLower(filepath.Ext(name))] {
			files = append(files, filepath.Join(root, filepath.FromSlash(name)))
		}
	}
	return files, nil
}

func cmdChanged(args []string) {
	fs := flag.NewFlagSet("changed", flag.ExitOnError)
	fs.Usage = func() {
		fmt.Fprintln(os.Stderr, "syms changed - Impact analysis for uncommitted or staged changes")
		fmt.Fprintln(os.Stderr, "")
		fmt.Fprintln(os.Stderr, "Usage: syms changed [--staged] [--ref REF] [--root DIR] [--json] [--pretty]")
		fmt.Fprintln(os.Stderr, "")
		fmt.Fprintln(os.Stderr, "Flags:")
		fs.PrintDefaults()
	}
	staged := fs.Bool("staged", false, "Only staged changes (git diff --cached)")
	ref := fs.String("ref", "", "Diff against a specific ref (e.g. main, HEAD~3)")
	root := fs.String("root", "", "Project root (auto-detected if omitted)")
	jsonOut := fs.Bool("json", false, "JSON output")
	pretty := fs.Bool("pretty", false, "Pretty-print JSON output (with --json)")
	parseFlags(args, fs)

	changedRoot := *root
	if changedRoot == "" {
		changedRoot = findProjectRoot(".")
	}

	changedFiles, err := changedSourceFiles(changedRoot, *staged, *ref)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}

	if len(changedFiles) == 0 {
		if *jsonOut {
			printJSON(map[string]interface{}{
				"changed_files": []string{},
				"total_impact":  0,
				"impacts":       []ImpactResult{},
			}, *pretty)
		} else {
			fmt.Println("No changed source files.")
		}
		return
	}

	// Build graph and compute impact for each changed file
	files := collectFiles([]string{changedRoot}, true)
	graph := BuildGraph(changedRoot, files)

	// Deduplicate: collect all impacted files across all changed files
	allImpacted := make(map[string]bool)
	var impacts []ImpactResult
	for _, f := range changedFiles {
		impact := graph.Impact(f)
		impacts = append(impacts, impact)
		for _, d := range impact.Direct {
			allImpacted[d] = true
		}
		for _, d := range impact.Indirect {
			allImpacted[d] = true
		}
	}

	relChanged := make([]string, len(changedFiles))
	for i, f := range changedFiles {
		if r, err := filepath.Rel(changedRoot, f); err == nil {
			relChanged[i] = filepath.ToSlash(r)
		} else {
			relChanged[i] = f
		}
	}

	if *jsonOut {
		printJSON(map[string]interface{}{
			"changed_files": relChanged,
			"total_impact":  len(allImpacted),
			"impacts":       impacts,
		}, *pretty)
	} else {
		fmt.Printf("Changed source files: %d\n", len(changedFiles))
		for _, f := range relChanged {
			fmt.Printf("  %s\n", f)
		}
		fmt.Printf("\nTotal blast radius: %d files\n", len(allImpacted))
		for _, impact := range impacts {
			if impact.DirectDependents > 0 || impact.TransitiveDependents > 0 {
				fmt.Printf("\n")
				fmt.Print(FormatImpactText(impact))
			}
		}
	}
}

// ── Flows / Trace ──────────────────────────────────────────────────────────

func cmdFlows(args []string) {
	fs := flag.NewFlagSet("flows", flag.ExitOnError)
	fs.Usage = func() {
		fmt.Fprintln(os.Stderr, "syms flows - Detect execution flows through the codebase")
		fmt.Fprintln(os.Stderr, "")
		fmt.Fprintln(os.Stderr, "Usage: syms flows [--root DIR] [--limit N] [--depth N] [--json] [--pretty] [dir]")
		fmt.Fprintln(os.Stderr, "")
		fmt.Fprintln(os.Stderr, "Flags:")
		fs.PrintDefaults()
	}
	root := fs.String("root", "", "Project root (auto-detected if omitted)")
	limit := fs.Int("limit", 75, "Maximum number of flows to output")
	depth := fs.Int("depth", 10, "Maximum trace depth")
	jsonOut := fs.Bool("json", false, "JSON output")
	pretty := fs.Bool("pretty", false, "Pretty-print JSON output (with --json)")
	positional := parseFlags(args, fs)

	dir := "."
	if len(positional) > 0 {
		dir = positional[0]
	}

	flowRoot := *root
	if flowRoot == "" {
		flowRoot = findProjectRoot(dir)
	}
	files := collectFiles([]string{flowRoot}, true)
	result := DetectFlows(flowRoot, files, *depth, *limit)

	if *jsonOut {
		printJSON(result, *pretty)
	} else {
		fmt.Print(FormatFlowsText(result))
	}
}

func cmdTrace(args []string) {
	fs := flag.NewFlagSet("trace", flag.ExitOnError)
	fs.Usage = func() {
		fmt.Fprintln(os.Stderr, "syms trace - Trace execution flow from a specific symbol")
		fmt.Fprintln(os.Stderr, "")
		fmt.Fprintln(os.Stderr, "Usage: syms trace [--root DIR] [--depth N] [--json] [--pretty] <symbol>")
		fmt.Fprintln(os.Stderr, "")
		fmt.Fprintln(os.Stderr, "Flags:")
		fs.PrintDefaults()
	}
	root := fs.String("root", "", "Project root (auto-detected if omitted)")
	depth := fs.Int("depth", 10, "Maximum trace depth")
	tree := fs.Bool("tree", false, "Output as merged tree instead of flat flows")
	jsonOut := fs.Bool("json", false, "JSON output")
	pretty := fs.Bool("pretty", false, "Pretty-print JSON output (with --json)")
	positional := parseFlags(args, fs)

	if len(positional) == 0 {
		fs.Usage()
		os.Exit(1)
	}
	query := positional[0]

	traceRoot := *root
	if traceRoot == "" {
		traceRoot = findProjectRoot(".")
	}
	files := collectFiles([]string{traceRoot}, true)
	cg := BuildCallGraph(traceRoot, files)
	flows := TraceSymbol(cg, query, *depth)

	if *tree {
		treeResult := BuildFlowTree(flows)
		if *jsonOut {
			printJSON(map[string]interface{}{
				"query": query,
				"tree":  treeResult,
			}, *pretty)
		} else {
			fmt.Print(FormatFlowTree(query, treeResult))
		}
	} else if *jsonOut {
		printJSON(map[string]interface{}{
			"query": query,
			"flows": flows,
		}, *pretty)
	} else {
		fmt.Print(FormatTraceText(query, flows))
	}
}

func cmdCommunities(args []string) {
	fs := flag.NewFlagSet("communities", flag.ExitOnError)
	fs.Usage = func() {
		fmt.Fprintln(os.Stderr, "syms communities - Detect functional communities via Louvain clustering")
		fmt.Fprintln(os.Stderr, "")
		fmt.Fprintln(os.Stderr, "Usage: syms communities [--root DIR] [--resolution N] [--json] [--pretty] [dir]")
		fmt.Fprintln(os.Stderr, "")
		fmt.Fprintln(os.Stderr, "Flags:")
		fs.PrintDefaults()
	}
	root := fs.String("root", "", "Project root (auto-detected if omitted)")
	resolution := fs.Float64("resolution", 0, "Louvain resolution (0 = auto: 1.0 small, 2.0 large)")
	jsonOut := fs.Bool("json", false, "JSON output")
	pretty := fs.Bool("pretty", false, "Pretty-print JSON output (with --json)")
	positional := parseFlags(args, fs)

	dir := "."
	if len(positional) > 0 {
		dir = positional[0]
	}
	commRoot := *root
	if commRoot == "" {
		commRoot = findProjectRoot(dir)
	}
	files := collectFiles([]string{commRoot}, true)
	cg := BuildCallGraph(commRoot, files)
	result := DetectCommunities(cg, *resolution)

	if *jsonOut {
		printJSON(result, *pretty)
	} else {
		fmt.Print(FormatCommunitiesText(*result))
	}
}

func cmdCommunity(args []string) {
	fs := flag.NewFlagSet("community", flag.ExitOnError)
	fs.Usage = func() {
		fmt.Fprintln(os.Stderr, "syms community - Show details of a specific community")
		fmt.Fprintln(os.Stderr, "")
		fmt.Fprintln(os.Stderr, "Usage: syms community [--root DIR] [--json] [--pretty] <name>")
		fmt.Fprintln(os.Stderr, "")
		fmt.Fprintln(os.Stderr, "Flags:")
		fs.PrintDefaults()
	}
	root := fs.String("root", "", "Project root (auto-detected if omitted)")
	jsonOut := fs.Bool("json", false, "JSON output")
	pretty := fs.Bool("pretty", false, "Pretty-print JSON output (with --json)")
	positional := parseFlags(args, fs)

	if len(positional) == 0 {
		fs.Usage()
		os.Exit(1)
	}
	name := positional[0]

	commRoot := *root
	if commRoot == "" {
		commRoot = findProjectRoot(".")
	}
	files := collectFiles([]string{commRoot}, true)
	cg := BuildCallGraph(commRoot, files)
	result := DetectCommunities(cg, 0)
	c := FindCommunity(result, name)

	if c == nil {
		fmt.Fprintf(os.Stderr, "Community %q not found\n", name)
		os.Exit(1)
	}

	if *jsonOut {
		printJSON(c, *pretty)
	} else {
		fmt.Print(FormatCommunityText(*c))
	}
}

func cmdRename(args []string) {
	fs := flag.NewFlagSet("rename", flag.ExitOnError)
	fs.Usage = func() {
		fmt.Fprintln(os.Stderr, "syms rename - Rename a symbol across the codebase")
		fmt.Fprintln(os.Stderr, "")
		fmt.Fprintln(os.Stderr, "Usage: syms rename [--root DIR] [--apply] [--json] [--pretty] <old_name> <new_name>")
		fmt.Fprintln(os.Stderr, "")
		fmt.Fprintln(os.Stderr, "By default, previews changes without writing (dry run).")
		fmt.Fprintln(os.Stderr, "Use --apply to actually rename.")
		fmt.Fprintln(os.Stderr, "")
		fmt.Fprintln(os.Stderr, "Flags:")
		fs.PrintDefaults()
	}
	root := fs.String("root", "", "Project root (auto-detected if omitted)")
	apply := fs.Bool("apply", false, "Apply the rename (default is dry-run preview)")
	jsonOut := fs.Bool("json", false, "JSON output")
	pretty := fs.Bool("pretty", false, "Pretty-print JSON output (with --json)")
	positional := parseFlags(args, fs)

	if len(positional) < 2 {
		fs.Usage()
		os.Exit(1)
	}
	oldName := positional[0]
	newName := positional[1]

	renameRoot := *root
	if renameRoot == "" {
		renameRoot = findProjectRoot(".")
	}
	files := collectFiles([]string{renameRoot}, true)
	result, err := Rename(renameRoot, files, oldName, newName, !*apply)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}

	if *jsonOut {
		printJSON(result, *pretty)
	} else {
		fmt.Print(FormatRenameText(result))
	}
}

// ── Main ────────────────────────────────────────────────────────────────────

var version = "1.0.5"

var subcommands = map[string]bool{
	"list": true, "imports": true, "deps": true,
	"dependents": true, "impact": true, "graph": true,
	"search": true, "refs": true, "exports": true,
	"changed": true, "mcp": true, "flows": true, "trace": true,
	"install": true, "rename": true, "communities": true, "community": true,
}

func main() {
	args := os.Args[1:]

	for _, arg := range args {
		if arg == "--version" || arg == "-v" {
			fmt.Printf("syms version %s\n", version)
			os.Exit(0)
		}
	}

	if len(args) == 0 {
		fmt.Println("Usage: syms <command> [options] [args]")
		fmt.Println()
		fmt.Println("Options:")
		fmt.Println("  -v, --version  Print version information and exit")
		fmt.Println()
		fmt.Println("Commands:")
		fmt.Println("  list         Extract top-level symbols from files")
		fmt.Println("  imports      Show imports for files")
		fmt.Println("  deps         What does this file depend on?")
		fmt.Println("  dependents   What depends on this file?")
		fmt.Println("  impact       Impact analysis for a file")
		fmt.Println("  graph        Project-wide dependency graph summary")
		fmt.Println("  search       Search for symbols by name across a project")
		fmt.Println("  refs         Definition and reference edges for a symbol")
		fmt.Println("  exports      Show public API surface (exported symbols only)")
		fmt.Println("  changed      Impact analysis for uncommitted changes")
		fmt.Println("  flows        Detect execution flows through the codebase")
		fmt.Println("  trace        Trace execution flow from a specific symbol")
		fmt.Println("  rename       Rename a symbol across the codebase (dry-run by default)")
		fmt.Println("  communities  Detect functional communities via Louvain clustering")
		fmt.Println("  community    Show details of a specific community")
		fmt.Println("  install      Install syms and its exploration skill for codex or claude")
		fmt.Println("  mcp          Run as MCP server (stdio)")

		os.Exit(1)
	}

	// Backward compat: if first non-flag arg isn't a subcommand, inject "list"
	firstPositional := ""
	for _, a := range args {
		if !strings.HasPrefix(a, "-") {
			firstPositional = a
			break
		}
	}
	if firstPositional != "" && !subcommands[firstPositional] {
		args = append([]string{"list"}, args...)
	}

	cmd := args[0]
	rest := args[1:]

	switch cmd {
	case "list":
		cmdList(rest)
	case "imports":
		cmdImports(rest)
	case "deps":
		cmdDeps(rest)
	case "dependents":
		cmdDependents(rest)
	case "impact":
		cmdImpact(rest)
	case "graph":
		cmdGraph(rest)
	case "search":
		cmdSearch(rest)
	case "refs":
		cmdRefs(rest)
	case "exports":
		cmdExports(rest)
	case "changed":
		cmdChanged(rest)
	case "flows":
		cmdFlows(rest)
	case "trace":
		cmdTrace(rest)
	case "rename":
		cmdRename(rest)
	case "communities":
		cmdCommunities(rest)
	case "community":
		cmdCommunity(rest)
	case "install":
		if len(rest) != 1 {
			fmt.Fprintln(os.Stderr, "usage: syms install codex|claude")
			os.Exit(1)
		}
		home, err := os.UserHomeDir()
		if err == nil {
			var exe string
			exe, err = os.Executable()
			if err == nil {
				err = installAgent(rest[0], home, exe)
			}
		}
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
	case "mcp":
		runMCP()
	default:
		fmt.Fprintf(os.Stderr, "Unknown command: %s\n", cmd)
		os.Exit(1)
	}
}
