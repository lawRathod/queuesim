package cli

import (
	"flag"
	"os"
	"path/filepath"
	"regexp"
	"testing"
)

// TestReferenceDocumentsEveryFlag keeps the CLI reference honest. Each
// command's FlagSet is the source of truth, so a new flag fails this test
// until site/content/docs/reference/cli.md documents it.
func TestReferenceDocumentsEveryFlag(t *testing.T) {
	const docPath = "../site/content/docs/reference/cli.md"
	doc, err := os.ReadFile(filepath.Clean(docPath))
	if err != nil {
		t.Fatalf("read %s: %v", docPath, err)
	}
	commands := []struct {
		name  string
		flags *flag.FlagSet
	}{
		{"serve", serveFlags(&serveOptions{})},
		{"list", listFlags()},
		{"run", runFlags(&runOptions{})},
		{"export", exportFlags(&exportOptions{})},
		{"analyze", analyzeFlags(&analyzeOptions{})},
	}
	for _, c := range commands {
		c.flags.VisitAll(func(f *flag.Flag) {
			// Match -name as a whole token, so -o is not satisfied by -open.
			re := regexp.MustCompile(`(^|[^A-Za-z0-9_-])-` + regexp.QuoteMeta(f.Name) + `($|[^A-Za-z0-9_-])`)
			if !re.Match(doc) {
				t.Errorf("%s is missing flag -%s for %s", docPath, f.Name, c.name)
			}
		})
	}
}
