package diff

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestExtractDiffFilesAndAnnotateLineNumbers(t *testing.T) {
	sample := `diff --git a/pkg/pay/charge.go b/pkg/pay/charge.go
--- a/pkg/pay/charge.go
+++ b/pkg/pay/charge.go
@@ -10,4 +10,6 @@ func Charge() {
 	keepLine1()
-	oldLine()
+	newLineA()
+	newLineB()
 	keepLine2()
`

	files := ExtractDiffFiles(sample)
	if !files["pkg/pay/charge.go"] || len(files) != 1 {
		t.Fatalf("unexpected extracted files: %+v", files)
	}

	annotated := AnnotateLineNumbers(sample)
	wants := []string{
		"[L10]  \tkeepLine1()",
		"[DEL] -\toldLine()",
		"[L11] +\tnewLineA()",
		"[L12] +\tnewLineB()",
		"[L13]  \tkeepLine2()",
	}
	for _, w := range wants {
		if !strings.Contains(annotated, w) {
			t.Fatalf("annotated diff missing %q:\n%s", w, annotated)
		}
	}
}

func TestCollectFromFileAndStdin(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "sample.diff")
	content := "diff --git a/foo.go b/foo.go\n+++ b/foo.go\n@@ -1 +1 @@\n+package foo\n"
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("write diff file: %v", err)
	}

	got, err := Collect(context.Background(), Options{DiffFile: path})
	if err != nil {
		t.Fatalf("Collect from file failed: %v", err)
	}
	if got != content {
		t.Fatalf("mismatch: got %q", got)
	}

	gotStdin, err := Collect(context.Background(), Options{
		DiffFile: "-",
		Stdin:    strings.NewReader(content),
	})
	if err != nil {
		t.Fatalf("Collect from stdin failed: %v", err)
	}
	if gotStdin != content {
		t.Fatalf("stdin mismatch: got %q", gotStdin)
	}
}
