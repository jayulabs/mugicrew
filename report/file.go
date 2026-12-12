package report

import (
	"fmt"
	"io"
	"net/url"
	"slices"
	"strings"

	"jayulabs.org/mugicrew/reportform"
	"jayulabs.org/mugicrew/scan"
)

// IssueNewURL is GitHub's new-issue page on the public repo; the issue form is
// chosen and prefilled by query parameters (ADR 0476).
const IssueNewURL = "https://github.com/jayulabs/mugicrew/issues/new"

// Draft is a parsed report draft: a header (kind, title) and one value per form field.
type Draft struct {
	Kind   reportform.Kind
	Title  string
	Values map[string]string
}

// ParseDraft reads the draft format: header lines `kind: bug|feature` and `title: …`,
// then one `## <field id>` section per form field. An unknown kind, a missing kind or
// title, an unknown or repeated section, or a missing/empty required field is an error naming it.
func ParseDraft(src string) (Draft, error) {
	d := Draft{Values: map[string]string{}}
	var kind, section string
	var body []string
	inSection := false
	flush := func() error {
		if !inSection {
			return nil
		}
		if _, dup := d.Values[section]; dup {
			return fmt.Errorf("repeated section %q", section)
		}
		d.Values[section] = strings.TrimSpace(strings.Join(body, "\n"))
		return nil
	}
	for _, line := range strings.Split(strings.ReplaceAll(src, "\r\n", "\n"), "\n") {
		if id, ok := strings.CutPrefix(line, "## "); ok {
			if err := flush(); err != nil {
				return d, err
			}
			section, body, inSection = strings.TrimSpace(id), nil, true
			continue
		}
		if inSection {
			body = append(body, line)
			continue
		}
		if strings.TrimSpace(line) == "" {
			continue
		}
		k, v, ok := strings.Cut(line, ":")
		if !ok {
			return d, fmt.Errorf("header line %q is not `key: value`", line)
		}
		switch k = strings.TrimSpace(k); k {
		case "kind":
			kind = strings.TrimSpace(v)
		case "title":
			d.Title = strings.TrimSpace(v)
		default:
			return d, fmt.Errorf("unknown header %q (the header has kind and title)", k)
		}
	}
	if err := flush(); err != nil {
		return d, err
	}
	if kind == "" {
		return d, fmt.Errorf("missing kind (kind: bug or kind: feature)")
	}
	d.Kind = reportform.Kind(kind)
	form, ok := reportform.Forms[d.Kind]
	if !ok {
		return d, fmt.Errorf("unknown kind %q (bug or feature)", kind)
	}
	if d.Title == "" {
		return d, fmt.Errorf("missing title")
	}
	for id := range d.Values {
		if !slices.ContainsFunc(form.Fields, func(f reportform.Field) bool { return f.ID == id }) {
			return d, fmt.Errorf("unknown section %q for a %s report", id, kind)
		}
	}
	for _, f := range form.Fields {
		if f.Required && d.Values[f.ID] == "" {
			return d, fmt.Errorf("missing required field %q", f.ID)
		}
	}
	return d, nil
}

// Facts are what the verb knows about the user's install. Line is the version line
// (mugicrew, platform, install method, bd, claude); Doctor is the details of doctor's
// warn/FAIL rows, one per line, empty when none. Any fact that couldn't be read is
// already the word "unknown", never an error (ADR 0476).
type Facts struct {
	Line   string
	Doctor []string
}

// AppendFacts adds the facts to the draft before the scan runs, so the scan covers
// them and they count toward the URL cap. A bug draft's versions field gets the
// version line and the doctor rows; a feature form has no versions field, so its
// proposal gets the version line only.
func (d *Draft) AppendFacts(f Facts) {
	add := func(id, text string) {
		if text == "" {
			return
		}
		if d.Values[id] == "" {
			d.Values[id] = text
		} else {
			d.Values[id] += "\n" + text
		}
	}
	if d.Kind == reportform.Bug {
		add("versions", strings.Join(append([]string{f.Line}, f.Doctor...), "\n"))
		return
	}
	add("proposal", f.Line)
}

// URL is the prefilled issue-form URL: template, title, then each field in form order,
// every value query-escaped. No labels= parameter: labels come from the form.
func (d Draft) URL() string {
	form := reportform.Forms[d.Kind]
	var b strings.Builder
	b.WriteString(IssueNewURL + "?template=" + url.QueryEscape(form.File) + "&title=" + url.QueryEscape(d.Title))
	for _, f := range form.Fields {
		if v := d.Values[f.ID]; v != "" {
			b.WriteString("&" + url.QueryEscape(f.ID) + "=" + url.QueryEscape(v))
		}
	}
	return b.String()
}

// File is `report file`: parse → scan → build URL → check cap → open or print. The scan
// runs on the final prefilled values; any hit whose rule is not in allow blocks, printed
// to out, and no URL is built. facts and private are called only once the draft parses, so a
// refused draft runs no doctor and reads no Workspace. open's failure (no browser included) prints the URL to out.
func File(src string, allow []string, facts func() Facts, private func() scan.Derived, open func(url string) error, out io.Writer) error {
	for _, r := range allow {
		if !slices.Contains(scan.Rules(), r) {
			return fmt.Errorf("unknown rule %q (rules: %s)", r, strings.Join(scan.Rules(), ", "))
		}
	}
	d, err := ParseDraft(src)
	if err != nil {
		return err
	}
	d.AppendFacts(facts())
	priv := private()
	blocked := 0
	check := func(field, value string) {
		for _, h := range scan.ScanWith(value, priv) {
			if slices.Contains(allow, h.Rule) {
				continue
			}
			blocked++
			fmt.Fprintf(out, "secret scan: rule %s in %s, line %d: %s\n", h.Rule, field, h.Line, h.Masked)
		}
	}
	check("title", d.Title)
	for _, f := range reportform.Forms[d.Kind].Fields {
		check(f.ID, d.Values[f.ID])
	}
	if blocked > 0 {
		return fmt.Errorf("%d secret scan hit(s) block the report: edit the draft, or pass --allow <rule> for a hit you have checked", blocked)
	}
	u := d.URL()
	if n := len(u); n > reportform.MaxURLLength {
		return fmt.Errorf("the prefilled URL is %d characters, over the cap of %d: cut %d URL characters (percent-encoding makes a draft character cost up to 3, so cut fewer draft characters than that)", n, reportform.MaxURLLength, n-reportform.MaxURLLength)
	}
	if err := open(u); err != nil {
		fmt.Fprintln(out, u)
		return nil
	}
	fmt.Fprintln(out, "opened the prefilled issue form in your browser: read it, then press Submit on GitHub")
	fmt.Fprintln(out, u) // a headless user (SSH to a Mac) may have opened it where they can't see it
	return nil
}
