package reportform

import (
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"sort"
	"strings"
	"testing"
)

// templateDir is the mugicrew subtree's issue-form directory, relative to this package.
const templateDir = "../.github/ISSUE_TEMPLATE"

func readTemplate(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(templateDir, name))
	if os.IsNotExist(err) {
		// The nix build's source excludes .github so the store path doesn't move on a form edit.
		t.Skip("no " + templateDir + "/" + name + " in this tree")
	}
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

var (
	labelsRe = regexp.MustCompile(`(?m)^labels:\s*\[(.*)\]\s*$`)
	idRe     = regexp.MustCompile(`^\s+id:\s*(\S+)\s*$`)
	reqRe    = regexp.MustCompile(`^\s+required:\s*true\s*$`)
	itemRe   = regexp.MustCompile(`^  - type:`)
)

func formLabels(t *testing.T, doc string) []string {
	t.Helper()
	m := labelsRe.FindStringSubmatch(doc)
	if m == nil {
		t.Fatalf("no top-level `labels: [...]` line:\n%s", doc)
	}
	var out []string
	for _, l := range strings.Split(m[1], ",") {
		out = append(out, strings.TrimSpace(l))
	}
	return out
}

// formFields returns each body element's id and whether its validations require it.
func formFields(doc string) (all, required []string) {
	id, req := "", false
	flush := func() {
		if id != "" {
			all = append(all, id)
			if req {
				required = append(required, id)
			}
		}
		id, req = "", false
	}
	for _, l := range strings.Split(doc, "\n") {
		switch {
		case itemRe.MatchString(l):
			flush()
		case idRe.MatchString(l):
			id = idRe.FindStringSubmatch(l)[1]
		case reqRe.MatchString(l):
			req = true
		}
	}
	flush()
	return all, required
}

func TestConfigTurnsBlankIssuesOff(t *testing.T) {
	if !regexp.MustCompile(`(?m)^blank_issues_enabled:\s*false\s*$`).MatchString(readTemplate(t, "config.yml")) {
		t.Error("config.yml does not set blank_issues_enabled: false")
	}
}

func TestIssueFormsMatchTheSharedTable(t *testing.T) {
	wantLabels := map[Kind][]string{
		Bug:     {"bug", "filed-from-mugicrew"},
		Feature: {"enhancement", "filed-from-mugicrew"},
	}
	for kind, wl := range wantLabels {
		form, ok := Forms[kind]
		if !ok {
			t.Fatalf("no form for kind %q", kind)
		}
		doc := readTemplate(t, form.File)
		if got := formLabels(t, doc); !reflect.DeepEqual(got, wl) {
			t.Errorf("%s labels = %v, want %v", form.File, got, wl)
		}
		all, req := formFields(doc)
		var tableAll, tableReq []string
		for _, f := range form.Fields {
			tableAll = append(tableAll, f.ID)
			if f.Required {
				tableReq = append(tableReq, f.ID)
			}
		}
		sort.Strings(all)
		sort.Strings(tableAll)
		if !reflect.DeepEqual(all, tableAll) {
			t.Errorf("%s field ids = %v, table has %v", form.File, all, tableAll)
		}
		sort.Strings(req)
		sort.Strings(tableReq)
		if !reflect.DeepEqual(req, tableReq) {
			t.Errorf("%s required ids = %v, table requires %v", form.File, req, tableReq)
		}
	}
}

func TestTableNamesTheSpecsRequiredFields(t *testing.T) {
	want := map[Kind][]string{
		Bug:     {"what-happened", "expected", "steps", "versions"},
		Feature: {"problem", "proposal"},
	}
	for kind, ids := range want {
		var got []string
		for _, f := range Forms[kind].Fields {
			if f.Required {
				got = append(got, f.ID)
			}
		}
		if !reflect.DeepEqual(got, ids) {
			t.Errorf("%s required = %v, want %v", kind, got, ids)
		}
	}
	if MaxURLLength != 8000 {
		t.Errorf("MaxURLLength = %d, want 8000", MaxURLLength)
	}
}

// A reflow of the YAML that the line regexes stop matching must fail loudly, not
// silently pass with no fields to compare.
func TestFormFieldsFindsFieldsInEachForm(t *testing.T) {
	for kind, form := range Forms {
		all, required := formFields(readTemplate(t, form.File))
		if len(all) == 0 || len(required) == 0 {
			t.Errorf("%s: formFields found %d fields, %d required; the regexes no longer match the YAML", kind, len(all), len(required))
		}
		if len(formLabels(t, readTemplate(t, form.File))) == 0 {
			t.Errorf("%s: no labels", kind)
		}
	}
}
