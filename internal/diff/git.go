package diff

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strconv"
	"strings"

	"github.com/sciuridae799/multi-review/internal/schema"
)

// Options controls where the unified diff is loaded from.
type Options struct {
	Staged   bool
	BaseRef  string
	DiffFile string
	WorkDir  string
	Stdin    io.Reader
}

// Collect retrieves a unified diff from file, stdin, or git.
func Collect(ctx context.Context, opts Options) (string, error) {
	if opts.DiffFile != "" {
		if opts.DiffFile == "-" {
			r := opts.Stdin
			if r == nil {
				r = os.Stdin
			}
			b, err := io.ReadAll(r)
			if err != nil {
				return "", fmt.Errorf("read diff from stdin: %w", err)
			}
			return validateNonEmpty(string(b))
		}
		b, err := os.ReadFile(opts.DiffFile)
		if err != nil {
			return "", fmt.Errorf("read diff file %q: %w", opts.DiffFile, err)
		}
		return validateNonEmpty(string(b))
	}

	args := []string{"diff", "--unified=5", "--no-color"}
	switch {
	case opts.Staged:
		args = append(args, "--cached")
	case opts.BaseRef != "":
		args = append(args, opts.BaseRef+"...HEAD")
	}

	cmd := exec.CommandContext(ctx, "git", args...)
	if opts.WorkDir != "" {
		cmd.Dir = opts.WorkDir
	}
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = err.Error()
		}
		return "", fmt.Errorf("git %s failed: %s", strings.Join(args, " "), msg)
	}
	return validateNonEmpty(stdout.String())
}

func validateNonEmpty(diffText string) (string, error) {
	if strings.TrimSpace(diffText) == "" {
		return "", errors.New("diff is empty: nothing to review")
	}
	return diffText, nil
}

// ExtractDiffFiles returns the set of normalized file paths present in a unified diff.
func ExtractDiffFiles(diffText string) map[string]bool {
	files := make(map[string]bool)
	for _, line := range strings.Split(diffText, "\n") {
		switch {
		case strings.HasPrefix(line, "diff --git "):
			parts := strings.Fields(line)
			if len(parts) >= 4 {
				p := schema.NormalizeFilePath(parts[3])
				if p != "" && p != "/dev/null" {
					files[p] = true
				}
			}
		case strings.HasPrefix(line, "+++ "):
			p := strings.TrimSpace(strings.TrimPrefix(line, "+++ "))
			if idx := strings.IndexByte(p, '\t'); idx != -1 {
				p = p[:idx]
			}
			if p == "/dev/null" {
				continue
			}
			p = schema.NormalizeFilePath(p)
			if p != "" {
				files[p] = true
			}
		}
	}
	return files
}

// AnnotateLineNumbers prefixes each new-file context/added line inside unified diff hunks
// with its exact target file line number ([L<num>]) so models emit accurate line ranges.
func AnnotateLineNumbers(diffText string) string {
	lines := strings.Split(diffText, "\n")
	var out strings.Builder
	out.Grow(len(diffText) + len(lines)*8)

	inHunk := false
	newLine := 0
	for i, line := range lines {
		if i > 0 {
			out.WriteByte('\n')
		}
		if strings.HasPrefix(line, "diff --git ") || strings.HasPrefix(line, "--- ") || strings.HasPrefix(line, "+++ ") {
			inHunk = false
			out.WriteString(line)
			continue
		}
		if strings.HasPrefix(line, "@@ ") {
			if n, ok := parseHunkNewStart(line); ok {
				inHunk = true
				newLine = n
			} else {
				inHunk = false
			}
			out.WriteString(line)
			continue
		}
		if !inHunk {
			out.WriteString(line)
			continue
		}
		switch {
		case strings.HasPrefix(line, "+"):
			fmt.Fprintf(&out, "[L%d] %s", newLine, line)
			newLine++
		case strings.HasPrefix(line, " "):
			fmt.Fprintf(&out, "[L%d] %s", newLine, line)
			newLine++
		case strings.HasPrefix(line, "-"):
			out.WriteString("[DEL] ")
			out.WriteString(line)
		default:
			out.WriteString(line)
		}
	}
	return out.String()
}

// parseHunkNewStart extracts the starting line number of the new file from a unified diff hunk header
// such as "@@ -12,7 +14,19 @@ func foo()".
func parseHunkNewStart(hunkHeader string) (int, bool) {
	plusIdx := strings.Index(hunkHeader, "+")
	if plusIdx == -1 {
		return 0, false
	}
	rest := hunkHeader[plusIdx+1:]
	end := strings.IndexAny(rest, ", ")
	if end == -1 {
		end = len(rest)
	}
	n, err := strconv.Atoi(rest[:end])
	if err != nil || n < 0 {
		return 0, false
	}
	return n, true
}
