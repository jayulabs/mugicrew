// Package reportform is the one table of mugicrew's public issue forms: which
// kind of report uses which template file under .github/ISSUE_TEMPLATE, and
// which field ids it has. The report file URL builder and the test that parses
// the YAML both read it, so forms and builder can't drift (ADR 0476).
//
// GitHub facts this rests on, confirmed 2026-12-09 against the github/docs source:
//   - "Creating an issue" (issues/tracking-your-work-with-issues/using-issues/creating-an-issue):
//     query parameters can fill the custom fields of an issue form, and `template=<file>`
//     selects a template under .github/ISSUE_TEMPLATE. A URL over the server limit returns
//     414 URI Too Long; GitHub documents no number.
//   - "Syntax for GitHub's form schema" (communities/using-templates-to-encourage-useful-issues-and-pull-requests/
//     syntax-for-githubs-form-schema): a body element's `id` "is the canonical identifier for the
//     field in URL query parameter prefills". So `?<field id>=<value>` prefills it.
//   - "Syntax for issue forms" (same directory, syntax-for-issue-forms): the top-level `labels`
//     are "automatically added to issues created with this template" (only labels that already
//     exist in the repo). They come from the template, not from the submitter's permissions, so
//     a `labels=` query parameter (which needs triage rights) is never used.
package reportform

// Kind is the sort of report a draft asks for.
type Kind string

const (
	Bug     Kind = "bug"
	Feature Kind = "feature"
)

// MaxURLLength caps the whole issue-form URL, in characters. GitHub documents no
// limit; browsers and GitHub's front end are commonly cited as failing near 8 KB,
// so this is conservative. The one place to tune it.
const MaxURLLength = 8000

// Field is one input of an issue form.
type Field struct {
	ID       string
	Required bool
}

// Form is one issue form: its template file and its fields, in form order.
type Form struct {
	File   string
	Fields []Field
}

// Forms maps each report kind to its form. Keep it equal to .github/ISSUE_TEMPLATE.
var Forms = map[Kind]Form{
	Bug: {File: "bug.yml", Fields: []Field{
		{"what-happened", true},
		{"expected", true},
		{"steps", true},
		{"versions", true},
	}},
	Feature: {File: "feature.yml", Fields: []Field{
		{"problem", true},
		{"proposal", true},
	}},
}
