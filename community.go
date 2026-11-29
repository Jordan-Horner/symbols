package main

import (
	"fmt"
	"maps"
	"math"
	"path"
	"slices"
	"sort"
	"strings"
)

// ── Data structures ────────────────────────────────────────────────────────

// Community is a detected cluster of symbols.
type Community struct {
	ID          string          `json:"id"`
	Label       string          `json:"label"`
	Members     []string        `json:"members"`
	MemberCount int             `json:"member_count"`
	Files       []string        `json:"files"`
	Entrypoints []string        `json:"entrypoints"`
	Cohesion    float64         `json:"cohesion"`
	Connections []CommunityEdge `json:"connections"`
}

// CommunityEdge represents a connection between two communities.
type CommunityEdge struct {
	Community string `json:"community"`
	EdgeCount int    `json:"edge_count"`
}

// CommunitiesResult is the top-level output of community detection.
type CommunitiesResult struct {
	TotalCommunities int         `json:"total_communities"`
	TotalSymbols     int         `json:"total_symbols"`
	Modularity       float64     `json:"modularity"`
	Communities      []Community `json:"communities"`
}

// ── Louvain algorithm ──────────────────────────────────────────────────────

// louvainGraph is the internal representation for the Louvain algorithm.
type louvainGraph struct {
	nodes     []string                  // node keys
	neighbors map[string]map[string]int // undirected adjacency with edge weights
	degree    map[string]int            // sum of edge weights per node
	totalEdge int                       // sum of all edge weights (each edge counted once)
}

func newLouvainGraph(cg *CallGraph) *louvainGraph {
	g := &louvainGraph{
		neighbors: make(map[string]map[string]int),
		degree:    make(map[string]int),
	}

	// Build undirected adjacency from directed call graph.
	// Only include function-like nodes, skip test files.
	validNode := make(map[string]bool)
	for key, node := range cg.Nodes {
		if !isFlowFunctionKind(node.Kind) || isTestFile(node.File) {
			continue
		}
		validNode[key] = true
	}

	addEdge := func(a, b string) {
		if a == b || !validNode[a] || !validNode[b] {
			return
		}
		// Skip hub-to-hub edges (noise)
		if cg.Hubs[a] && cg.Hubs[b] {
			return
		}
		if g.neighbors[a] == nil {
			g.neighbors[a] = make(map[string]int)
		}
		if g.neighbors[b] == nil {
			g.neighbors[b] = make(map[string]int)
		}
		if g.neighbors[a][b] == 0 {
			g.totalEdge++
		}
		g.neighbors[a][b] = 1
		g.neighbors[b][a] = 1
	}

	for src, targets := range cg.Callees {
		for _, dst := range targets {
			addEdge(src, dst)
		}
	}

	for key := range validNode {
		if g.neighbors[key] != nil {
			g.nodes = append(g.nodes, key)
			g.degree[key] = len(g.neighbors[key])
		}
	}
	sort.Strings(g.nodes)
	return g
}

// louvain runs the Louvain modularity optimization algorithm.
// Returns a map of original node key → community ID (int).
func louvain(g *louvainGraph, resolution float64) (map[string]int, float64) {
	if len(g.nodes) == 0 {
		return nil, 0
	}

	m := float64(g.totalEdge)
	if m == 0 {
		return nil, 0
	}

	// Working graph: starts as the original, gets contracted each outer loop
	type wNode struct {
		id        int
		members   []string // original node keys in this super-node
		degree    float64
		neighbors map[int]float64 // neighbor super-node ID → edge weight
	}

	// Initialize: each original node is its own super-node
	superNodes := make(map[int]*wNode, len(g.nodes))
	nodeToSuper := make(map[string]int, len(g.nodes))
	for i, key := range g.nodes {
		superNodes[i] = &wNode{
			id:        i,
			members:   []string{key},
			degree:    float64(g.degree[key]),
			neighbors: make(map[int]float64),
		}
		nodeToSuper[key] = i
	}
	// Build super-node edges
	for _, key := range g.nodes {
		src := nodeToSuper[key]
		for neighbor, w := range g.neighbors[key] {
			dst := nodeToSuper[neighbor]
			if src != dst {
				superNodes[src].neighbors[dst] += float64(w)
			}
		}
	}

	maxOuter := 10
	if len(g.nodes) >= 1000 {
		maxOuter = 5
	}

	for outer := 0; outer < maxOuter; outer++ {
		// Phase 1: local moves
		comm := make(map[int]int) // super-node ID → community ID
		for id := range superNodes {
			comm[id] = id
		}
		sigmaTot := make(map[int]float64)
		for id, sn := range superNodes {
			sigmaTot[comm[id]] += sn.degree
		}

		moved := true
		for pass := 0; moved && pass < 50; pass++ {
			moved = false
			for id := 0; id < len(superNodes); id++ {
				sn := superNodes[id]
				oldComm := comm[id]
				ki := sn.degree

				// Edges to neighboring communities
				commEdges := make(map[int]float64)
				for neighborID, w := range sn.neighbors {
					commEdges[comm[neighborID]] += w
				}

				sigmaTot[oldComm] -= ki
				bestComm := oldComm
				bestGain := 0.0

				for c, kiIn := range commEdges {
					gain := kiIn/m - resolution*sigmaTot[c]*ki/(2*m*m)
					if gain > bestGain || (gain > 0 && gain == bestGain && c < bestComm) {
						bestGain = gain
						bestComm = c
					}
				}

				comm[id] = bestComm
				sigmaTot[bestComm] += ki
				if bestComm != oldComm {
					moved = true
				}
			}
		}

		// Check if any merging happened
		commGroups := make(map[int][]int) // community → list of super-node IDs
		for id, c := range comm {
			commGroups[c] = append(commGroups[c], id)
		}
		if len(commGroups) == len(superNodes) {
			break // No improvement
		}

		// Phase 2: contract — merge super-nodes in the same community
		newSuperNodes := make(map[int]*wNode)
		oldToNew := make(map[int]int) // old super-node ID → new super-node ID
		newID := 0
		for _, c := range slices.Sorted(maps.Keys(commGroups)) {
			group := commGroups[c]
			sn := &wNode{
				id:        newID,
				neighbors: make(map[int]float64),
			}
			for _, oldID := range group {
				oldToNew[oldID] = newID
				old := superNodes[oldID]
				sn.members = append(sn.members, old.members...)
				sn.degree += old.degree
			}
			newSuperNodes[newID] = sn
			newID++
		}
		// Rebuild edges between new super-nodes
		for _, group := range commGroups {
			src := oldToNew[group[0]]
			for _, oldID := range group {
				for neighborOldID, w := range superNodes[oldID].neighbors {
					dst := oldToNew[neighborOldID]
					if src != dst {
						newSuperNodes[src].neighbors[dst] += w
					}
				}
			}
		}

		superNodes = newSuperNodes
	}

	// Map original nodes to final communities
	finalComm := make(map[string]int, len(g.nodes))
	for id, sn := range superNodes {
		for _, key := range sn.members {
			finalComm[key] = id
		}
	}

	modularity := computeModularity(g, finalComm, m)
	return finalComm, modularity
}

func computeModularity(g *louvainGraph, comm map[string]int, m float64) float64 {
	if m == 0 {
		return 0
	}
	q := 0.0
	for _, node := range g.nodes {
		ki := float64(g.degree[node])
		for neighbor, w := range g.neighbors[node] {
			if comm[node] == comm[neighbor] {
				kj := float64(g.degree[neighbor])
				q += float64(w) - ki*kj/(2*m)
			}
		}
	}
	return q / (2 * m)
}

// ── Community detection pipeline ───────────────────────────────────────────

// DetectCommunities runs Louvain on the CallGraph and returns labeled communities.
func DetectCommunities(cg *CallGraph, resolution float64) *CommunitiesResult {
	if resolution <= 0 {
		if len(cg.Nodes) >= 1000 {
			resolution = 2.0
		} else {
			resolution = 1.0
		}
	}

	g := newLouvainGraph(cg)
	if len(g.nodes) == 0 {
		return &CommunitiesResult{}
	}

	comm, modularity := louvain(g, resolution)

	// Group nodes by community
	groups := make(map[int][]string)
	for _, key := range g.nodes {
		c := comm[key]
		groups[c] = append(groups[c], key)
	}

	// Build community objects, drop communities with < 3 members
	var communities []Community
	for _, members := range groups {
		if len(members) < 3 {
			continue
		}
		sort.Strings(members)
		c := buildCommunity(members, cg, comm)
		communities = append(communities, c)
	}

	// Sort by member count descending
	sort.Slice(communities, func(i, j int) bool {
		if communities[i].MemberCount == communities[j].MemberCount {
			return communities[i].Members[0] < communities[j].Members[0]
		}
		return communities[i].MemberCount > communities[j].MemberCount
	})

	return &CommunitiesResult{
		TotalCommunities: len(communities),
		TotalSymbols:     len(g.nodes),
		Modularity:       math.Round(modularity*1000) / 1000,
		Communities:      communities,
	}
}

func buildCommunity(members []string, cg *CallGraph, comm map[string]int) Community {
	id, label := labelCommunity(members, cg.Nodes)

	// Collect unique files
	fileSet := make(map[string]bool)
	for _, key := range members {
		if node := cg.Nodes[key]; node != nil {
			fileSet[node.File] = true
		}
	}
	var files []string
	for f := range fileSet {
		files = append(files, f)
	}
	sort.Strings(files)

	// Find entrypoints
	entrypoints := communityEntrypoints(members, cg)

	// Compute cohesion
	cohesion := communityCohesion(members, cg)

	// Compute connections to other communities
	connections := communityConnections(members, cg, comm)

	return Community{
		ID:          id,
		Label:       label,
		Members:     members,
		MemberCount: len(members),
		Files:       files,
		Entrypoints: entrypoints,
		Cohesion:    math.Round(cohesion*100) / 100,
		Connections: connections,
	}
}

// ── Labeling ───────────────────────────────────────────────────────────────

var genericDirs = map[string]bool{
	"src": true, "lib": true, "utils": true, "common": true,
	"shared": true, "helpers": true, "core": true, "internal": true,
	".": true,
}

func labelCommunity(members []string, nodes map[string]*SymbolNode) (string, string) {
	// Count directory frequency
	dirCount := make(map[string]int)
	for _, key := range members {
		node := nodes[key]
		if node == nil {
			continue
		}
		dir := path.Dir(node.File)
		// Use deepest non-generic directory component
		parts := strings.Split(dir, "/")
		for i := len(parts) - 1; i >= 0; i-- {
			if !genericDirs[parts[i]] && parts[i] != "" {
				dirCount[strings.Join(parts[:i+1], "/")]++
				break
			}
		}
	}

	// Find dominant directory
	bestDir := ""
	bestCount := 0
	for dir, count := range dirCount {
		if count > bestCount || (count == bestCount && dir < bestDir) {
			bestCount = count
			bestDir = dir
		}
	}

	if bestDir != "" {
		// Use the last path component as the label
		parts := strings.Split(bestDir, "/")
		labelParts := []string{}
		for _, p := range parts {
			if !genericDirs[p] && p != "" {
				labelParts = append(labelParts, p)
			}
		}
		if len(labelParts) > 0 {
			// Take last 2 meaningful parts
			if len(labelParts) > 2 {
				labelParts = labelParts[len(labelParts)-2:]
			}
			id := strings.Join(labelParts, "_")
			label := strings.Join(labelParts, " ")
			// Title case each word
			words := strings.Fields(label)
			for i, w := range words {
				if len(w) > 0 {
					words[i] = strings.ToUpper(w[:1]) + w[1:]
				}
			}
			return strings.ReplaceAll(id, "/", "_"), strings.Join(words, " ")
		}
	}

	// Fallback: common function name prefix
	if prefix := commonPrefix(members, nodes); prefix != "" {
		return prefix, strings.ToUpper(prefix[:1]) + prefix[1:]
	}

	return fmt.Sprintf("community_%d", len(members)), fmt.Sprintf("Community %d", len(members))
}

func commonPrefix(members []string, nodes map[string]*SymbolNode) string {
	if len(members) < 3 {
		return ""
	}
	// Collect function names
	var names []string
	for _, key := range members {
		if node := nodes[key]; node != nil {
			name := strings.TrimPrefix(node.Name, "_")
			if idx := strings.Index(name, "_"); idx > 2 {
				names = append(names, name[:idx])
			}
		}
	}
	if len(names) < 3 {
		return ""
	}
	// Count prefixes
	counts := make(map[string]int)
	for _, n := range names {
		counts[n]++
	}
	best := ""
	bestCount := 0
	for prefix, count := range counts {
		if (count > bestCount || count == bestCount && prefix < best) && count >= len(members)/2 {
			bestCount = count
			best = prefix
		}
	}
	return best
}

// ── Cohesion ───────────────────────────────────────────────────────────────

func communityCohesion(members []string, cg *CallGraph) float64 {
	memberSet := make(map[string]bool, len(members))
	for _, m := range members {
		memberSet[m] = true
	}

	// Sample for large communities
	sample := members
	if len(sample) > 50 {
		sample = sample[:50]
	}

	internal := 0
	total := 0
	for _, key := range sample {
		for _, callee := range cg.Callees[key] {
			total++
			if memberSet[callee] {
				internal++
			}
		}
		for _, caller := range cg.Callers[key] {
			total++
			if memberSet[caller] {
				internal++
			}
		}
	}
	if total == 0 {
		return 0
	}
	return float64(internal) / float64(total)
}

// ── Entrypoints ────────────────────────────────────────────────────────────

func communityEntrypoints(members []string, cg *CallGraph) []string {
	memberSet := make(map[string]bool, len(members))
	for _, m := range members {
		memberSet[m] = true
	}

	type scored struct {
		key   string
		score float64
	}
	var candidates []scored

	for _, key := range members {
		if cg.Hubs[key] {
			continue
		}
		calleeCount := float64(len(cg.Callees[key]))
		if calleeCount == 0 {
			continue
		}
		internalCallers := 0
		for _, caller := range cg.Callers[key] {
			if memberSet[caller] {
				internalCallers++
			}
		}
		score := calleeCount / (float64(internalCallers) + 1)
		candidates = append(candidates, scored{key, score})
	}

	sort.Slice(candidates, func(i, j int) bool {
		if candidates[i].score == candidates[j].score {
			return candidates[i].key < candidates[j].key
		}
		return candidates[i].score > candidates[j].score
	})

	limit := 3
	if limit > len(candidates) {
		limit = len(candidates)
	}
	result := make([]string, limit)
	for i := 0; i < limit; i++ {
		// Return just the symbol name, not the full key
		parts := strings.SplitN(candidates[i].key, ":", 2)
		if len(parts) == 2 {
			result[i] = parts[1]
		} else {
			result[i] = candidates[i].key
		}
	}
	return result
}

// ── Inter-community connections ────────────────────────────────────────────

func communityConnections(members []string, cg *CallGraph, comm map[string]int) []CommunityEdge {
	if len(members) == 0 {
		return nil
	}
	myComm := comm[members[0]]

	// Count edges to other communities
	edgeCounts := make(map[int]int)
	for _, key := range members {
		for _, callee := range cg.Callees[key] {
			otherComm, ok := comm[callee]
			if ok && otherComm != myComm {
				edgeCounts[otherComm]++
			}
		}
	}

	// Build community ID → label lookup (approximate from node keys)
	commLabel := make(map[int]string)
	for _, key := range slices.Sorted(maps.Keys(comm)) {
		c := comm[key]
		if _, ok := commLabel[c]; !ok {
			node := cg.Nodes[key]
			if node != nil {
				dir := path.Dir(node.File)
				parts := strings.Split(dir, "/")
				for i := len(parts) - 1; i >= 0; i-- {
					if !genericDirs[parts[i]] && parts[i] != "" {
						commLabel[c] = parts[i]
						break
					}
				}
			}
		}
	}

	var edges []CommunityEdge
	for c, count := range edgeCounts {
		label := commLabel[c]
		if label == "" {
			label = fmt.Sprintf("community_%d", c)
		}
		edges = append(edges, CommunityEdge{Community: label, EdgeCount: count})
	}
	sort.Slice(edges, func(i, j int) bool {
		if edges[i].EdgeCount == edges[j].EdgeCount {
			return edges[i].Community < edges[j].Community
		}
		return edges[i].EdgeCount > edges[j].EdgeCount
	})

	if len(edges) > 10 {
		edges = edges[:10]
	}
	return edges
}

// ── Formatting ─────────────────────────────────────────────────────────────

// FormatCommunitiesText formats communities as human-readable text.
func FormatCommunitiesText(result CommunitiesResult) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Communities: %d (%d symbols, modularity %.3f)\n\n",
		result.TotalCommunities, result.TotalSymbols, result.Modularity)

	if len(result.Communities) == 0 {
		b.WriteString("  (no communities detected)\n")
		return b.String()
	}

	for i, c := range result.Communities {
		fmt.Fprintf(&b, " %2d. %s (%d members, cohesion %.2f)\n", i+1, c.Label, c.MemberCount, c.Cohesion)
		fmt.Fprintf(&b, "     Files: %s\n", strings.Join(c.Files[:min(5, len(c.Files))], ", "))
		if len(c.Files) > 5 {
			fmt.Fprintf(&b, "     ... +%d more files\n", len(c.Files)-5)
		}
		if len(c.Entrypoints) > 0 {
			fmt.Fprintf(&b, "     Entrypoints: %s\n", strings.Join(c.Entrypoints, ", "))
		}
		if len(c.Connections) > 0 {
			conns := make([]string, 0, len(c.Connections))
			for _, e := range c.Connections[:min(5, len(c.Connections))] {
				conns = append(conns, fmt.Sprintf("%s (%d)", e.Community, e.EdgeCount))
			}
			fmt.Fprintf(&b, "     Connects to: %s\n", strings.Join(conns, ", "))
		}
		b.WriteString("\n")
	}
	return b.String()
}

// FormatCommunityText formats a single community in detail.
func FormatCommunityText(c Community) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s (%d members, cohesion %.2f)\n\n", c.Label, c.MemberCount, c.Cohesion)

	if len(c.Entrypoints) > 0 {
		fmt.Fprintf(&b, "Entrypoints:\n")
		for _, e := range c.Entrypoints {
			fmt.Fprintf(&b, "  %s\n", e)
		}
		b.WriteString("\n")
	}

	fmt.Fprintf(&b, "Files:\n")
	for _, f := range c.Files {
		fmt.Fprintf(&b, "  %s\n", f)
	}
	b.WriteString("\n")

	if len(c.Connections) > 0 {
		fmt.Fprintf(&b, "Connections:\n")
		for _, e := range c.Connections {
			fmt.Fprintf(&b, "  → %s (%d edges)\n", e.Community, e.EdgeCount)
		}
		b.WriteString("\n")
	}

	fmt.Fprintf(&b, "Members:\n")
	for _, m := range c.Members {
		fmt.Fprintf(&b, "  %s\n", m)
	}
	return b.String()
}

// FindCommunity finds a community by name (case-insensitive partial match).
func FindCommunity(result *CommunitiesResult, name string) *Community {
	if result == nil {
		return nil
	}
	lower := strings.ToLower(name)
	// Exact ID match first
	for i := range result.Communities {
		if strings.ToLower(result.Communities[i].ID) == lower {
			return &result.Communities[i]
		}
	}
	// Exact label match
	for i := range result.Communities {
		if strings.ToLower(result.Communities[i].Label) == lower {
			return &result.Communities[i]
		}
	}
	// Partial match on ID or label
	for i := range result.Communities {
		if strings.Contains(strings.ToLower(result.Communities[i].ID), lower) ||
			strings.Contains(strings.ToLower(result.Communities[i].Label), lower) {
			return &result.Communities[i]
		}
	}
	// Partial match on file paths
	for i := range result.Communities {
		for _, f := range result.Communities[i].Files {
			if strings.Contains(strings.ToLower(f), lower) {
				return &result.Communities[i]
			}
		}
	}
	return nil
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}
