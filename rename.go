package main

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

// RenameEdit is a single line-level replacement.
type RenameEdit struct {
	Line       int    `json:"line"`
	OldText    string `json:"old_text"`
	NewText    string `json:"new_text"`
	Confidence string `json:"confidence"` // "graph" or "text_search"
}

// RenameFileChange groups edits for one file.
type RenameFileChange struct {
	FilePath string       `json:"file_path"`
	Edits    []RenameEdit `json:"edits"`
}

// RenameResult is the output of a rename operation.
type RenameResult struct {
	OldName       string             `json:"old_name"`
	NewName       string             `json:"new_name"`
	FilesAffected int                `json:"files_affected"`
	TotalEdits    int                `json:"total_edits"`
	GraphEdits    int                `json:"graph_edits"`
	TextEdits     int                `json:"text_edits"`
	DryRun        bool               `json:"dry_run"`
	Changes       []RenameFileChange `json:"changes"`
}

// Rename previews whole-word text replacements, including comments and strings.
func Rename(root string, files []string, oldName, newName string, dryRun bool) (RenameResult, error) {
	result := RenameResult{OldName: oldName, NewName: newName, DryRun: dryRun}
	if oldName == "" || newName == "" || strings.ContainsAny(oldName+newName, "\r\n") {
		return result, fmt.Errorf("names must be nonempty and single-line")
	}
	abs, err := filepath.Abs(root)
	if err != nil {
		return result, err
	}
	dir, err := os.OpenRoot(abs)
	if err != nil {
		return result, err
	}
	defer dir.Close()
	if oldName == newName {
		return result, nil
	}
	pattern := regexp.MustCompile(`\b` + regexp.QuoteMeta(oldName) + `\b`)
	originals := make(map[string][32]byte)
	for _, file := range slices.Sorted(slices.Values(files)) {
		rel, err := filepath.Rel(abs, file)
		if err != nil || !filepath.IsLocal(rel) {
			return result, fmt.Errorf("file outside rename root: %s", file)
		}
		info, err := dir.Lstat(rel)
		if err != nil {
			return result, err
		}
		if !info.Mode().IsRegular() {
			continue
		}
		data, err := dir.ReadFile(rel)
		if err != nil {
			return result, err
		}
		change := RenameFileChange{FilePath: filepath.ToSlash(rel)}
		n := 0
		for line := range bytes.SplitSeq(data, []byte("\n")) {
			n++
			if !pattern.Match(line) {
				continue
			}
			change.Edits = append(change.Edits, RenameEdit{Line: n, OldText: strings.TrimSpace(string(line)), NewText: strings.TrimSpace(string(pattern.ReplaceAllLiteral(line, []byte(newName)))), Confidence: "text_search"})
		}
		if len(change.Edits) > 0 {
			originals[rel] = sha256.Sum256(data)
			result.Changes = append(result.Changes, change)
			result.TextEdits += len(change.Edits)
		}
	}
	result.FilesAffected = len(result.Changes)
	result.TotalEdits = result.TextEdits
	if !dryRun {
		for i, change := range result.Changes {
			rel := filepath.FromSlash(change.FilePath)
			info, err := dir.Lstat(rel)
			if err == nil && !info.Mode().IsRegular() {
				err = fmt.Errorf("file type changed")
			}
			var data []byte
			if err == nil {
				data, err = dir.ReadFile(rel)
			}
			if err == nil && sha256.Sum256(data) != originals[rel] {
				err = fmt.Errorf("file changed during rename")
			}
			if err == nil {
				err = replaceFile(filepath.Join(abs, rel), pattern.ReplaceAllLiteral(data, []byte(newName)), info.Mode().Perm())
			}
			if err != nil {
				return result, fmt.Errorf("rename stopped at %s after updating %d files: %w", rel, i, err)
			}
		}
	}
	return result, nil
}

// FormatRenameText formats a rename result as human-readable text.
func FormatRenameText(r RenameResult) string {
	var b strings.Builder

	action := "Preview"
	if !r.DryRun {
		action = "Applied"
	}
	fmt.Fprintf(&b, "%s rename: %s → %s\n", action, r.OldName, r.NewName)
	fmt.Fprintf(&b, "%d files, %d edits (%d graph, %d text_search)\n\n",
		r.FilesAffected, r.TotalEdits, r.GraphEdits, r.TextEdits)

	for _, change := range r.Changes {
		fmt.Fprintf(&b, "  %s\n", change.FilePath)
		for _, edit := range change.Edits {
			fmt.Fprintf(&b, "    L%d [%s]\n", edit.Line, edit.Confidence)
			fmt.Fprintf(&b, "      - %s\n", edit.OldText)
			fmt.Fprintf(&b, "      + %s\n", edit.NewText)
		}
		b.WriteString("\n")
	}

	return b.String()
}
