package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRenamePreviewApply(t *testing.T) {
	root := t.TempDir()
	file := filepath.Join(root, "source.js")
	prefix := strings.Repeat(" ", 1024*1024+1)
	before := prefix + "oldName oldName\r\n"
	if err := os.WriteFile(file, []byte(before), 0644); err != nil {
		t.Fatal(err)
	}
	for _, preview := range []bool{true, false} {
		r, err := Rename(root, []string{file}, "oldName", "new$1", preview)
		if err != nil || r.TotalEdits != 1 || r.GraphEdits != 0 {
			t.Fatalf("preview=%t edits=%d error=%v", preview, r.TotalEdits, err)
		}
		got, err := os.ReadFile(file)
		want := before
		if !preview {
			want = prefix + "new$1 new$1\r\n"
		}
		if err != nil || string(got) != want {
			t.Fatal("rename changed unexpected bytes", err)
		}
	}
	if _, err := Rename(root, []string{filepath.Join(root, "missing.js")}, "a", "b", false); err == nil {
		t.Fatal("missing file reported success")
	}
}
