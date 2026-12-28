package tutorials

import (
	"io/fs"
	"regexp"
	"strings"
	"testing"
)

// Every content file is listed, and every listed tutorial has content.
func TestEveryFileIsListed(t *testing.T) {
	listed := map[string]bool{}
	for _, tu := range All() {
		if listed[tu.ID] {
			t.Errorf("tutorial %q is listed twice", tu.ID)
		}
		listed[tu.ID] = true
		if strings.TrimSpace(tu.Body) == "" || tu.Title == "" || tu.Summary == "" {
			t.Errorf("tutorial %q is missing a title, summary or body", tu.ID)
		}
	}
	names, err := fs.Glob(files, "content/*.md")
	if err != nil {
		t.Fatal(err)
	}
	for _, n := range names {
		id := strings.TrimSuffix(strings.TrimPrefix(n, "content/"), ".md")
		if !listed[id] {
			t.Errorf("content/%s.md is not in the tutorial list", id)
		}
	}
}

// Every link to another tutorial points at one that exists.
func TestLinksPointAtTutorials(t *testing.T) {
	known := map[string]bool{}
	for _, tu := range All() {
		known[tu.ID] = true
	}
	link := regexp.MustCompile(`\]\(/tutorials/([^)\s]*)\)`)
	for _, tu := range All() {
		for _, m := range link.FindAllStringSubmatch(tu.Body, -1) {
			if !known[m[1]] {
				t.Errorf("tutorial %q links to unknown tutorial %q", tu.ID, m[1])
			}
		}
	}
}
