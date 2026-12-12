package report

import (
	"bytes"
	"errors"
	"strings"
	"testing"

	"jayulabs.org/mugicrew/scan"
)

const bugDraft = `kind: bug
title: Doctor lies & hides

## what-happened
It said "ok" (it wasn't)
second line
## expected
Fail loudly
## steps
1. run doctor
## versions
mugicrew dev
`

const featureDraft = "kind: feature\ntitle: Dark mode\n\n## problem\nToo bright\n\n## proposal\nA theme key\n"

var (
	noFacts   = func() Facts { return Facts{} }
	noPrivate = func() scan.Derived { return scan.Derived{} }
)

func private(d scan.Derived) func() scan.Derived { return func() scan.Derived { return d } }

func TestFile(t *testing.T) {
	tests := []struct {
		name, draft string
		allow       []string
		openErr     error
		wantURL     string // opened (or printed) exactly this
		wantOpened  bool
		wantErr     string
		wantOut     string
	}{
		{name: "bug opens the escaped URL", draft: bugDraft, wantOpened: true,
			wantURL: "https://github.com/jayulabs/mugicrew/issues/new?template=bug.yml&title=Doctor+lies+%26+hides" +
				"&what-happened=It+said+%22ok%22+%28it+wasn%27t%29%0Asecond+line&expected=Fail+loudly&steps=1.+run+doctor&versions=mugicrew+dev"},
		{name: "feature opens", draft: featureDraft, wantOpened: true,
			wantURL: "https://github.com/jayulabs/mugicrew/issues/new?template=feature.yml&title=Dark+mode&problem=Too+bright&proposal=A+theme+key"},
		{name: "no browser prints the URL", draft: featureDraft, openErr: errors.New("no browser candidate"),
			wantOut: "https://github.com/jayulabs/mugicrew/issues/new?template=feature.yml&title=Dark+mode&problem=Too+bright&proposal=A+theme+key\n"},
		{name: "missing required field", draft: "kind: feature\ntitle: t\n\n## problem\np\n", wantErr: `missing required field "proposal"`},
		{name: "empty required field", draft: "kind: feature\ntitle: t\n\n## problem\np\n## proposal\n\n", wantErr: `missing required field "proposal"`},
		{name: "unknown kind", draft: "kind: question\ntitle: t\n", wantErr: `unknown kind "question"`},
		{name: "missing kind", draft: "title: t\n", wantErr: "missing kind"},
		{name: "missing title", draft: "kind: bug\n\n## expected\nx\n", wantErr: "missing title"},
		{name: "unknown section", draft: featureDraft + "## bogus\nx\n", wantErr: `unknown section "bogus"`},
		{name: "unknown header", draft: "kind: feature\ntitle: t\nlabels: x\n", wantErr: `unknown header "labels"`},
		{name: "over the cap", draft: "kind: feature\ntitle: t\n\n## problem\n" + strings.Repeat("a", 8000) + "\n## proposal\np\n",
			wantErr: "cut 96 URL characters"},
		{name: "scan hit blocks", draft: "kind: feature\ntitle: t\n\n## problem\nmy password=hunter22 ok\n## proposal\np\n",
			wantErr: "secret scan hit", wantOut: "rule secret-assignment"},
		{name: "allow passes only the named rule", draft: "kind: feature\ntitle: t\n\n## problem\npassword=hunter22\n## proposal\nghp_" + strings.Repeat("a1", 18) + "\n",
			allow: []string{"secret-assignment"}, wantErr: "secret scan hit", wantOut: "rule github-token"},
		{name: "allow passes", draft: "kind: feature\ntitle: t\n\n## problem\npassword=hunter22\n## proposal\np\n",
			allow: []string{"secret-assignment"}, wantOpened: true,
			wantURL: "https://github.com/jayulabs/mugicrew/issues/new?template=feature.yml&title=t&problem=password%3Dhunter22&proposal=p"},
		{name: "unknown allow rule", draft: featureDraft, allow: []string{"nope"}, wantErr: `unknown rule "nope"`},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var opened []string
			var out bytes.Buffer
			err := File(tc.draft, tc.allow, noFacts, noPrivate, func(u string) error { opened = append(opened, u); return tc.openErr }, &out)
			if tc.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("err = %v, want containing %q", err, tc.wantErr)
				}
				if len(opened) != 0 {
					t.Errorf("opener called on a refusal: %v", opened)
				}
				if !strings.Contains(out.String(), tc.wantOut) || strings.Contains(out.String(), "hunter22") {
					t.Errorf("out %q, want containing %q and no secret", out.String(), tc.wantOut)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if tc.wantOpened && (len(opened) != 1 || opened[0] != tc.wantURL) {
				t.Errorf("opened %v, want %q", opened, tc.wantURL)
			}
			if tc.wantOut != "" && out.String() != tc.wantOut {
				t.Errorf("out %q, want %q", out.String(), tc.wantOut)
			}
		})
	}
}

func TestCapRefusalNamesLengthCapAndCut(t *testing.T) {
	err := File("kind: feature\ntitle: t\n\n## problem\n"+strings.Repeat("a", 8000)+"\n## proposal\np\n", nil, noFacts, noPrivate, func(string) error { return nil }, &bytes.Buffer{})
	if err == nil || !strings.Contains(err.Error(), "8096") || !strings.Contains(err.Error(), "8000") {
		t.Errorf("err = %v", err)
	}
}

func TestScanHitReportsRuleLineAndMask(t *testing.T) {
	var out bytes.Buffer
	err := File("kind: feature\ntitle: t\n\n## problem\nok\nline2 password=hunter22\n## proposal\np\n", nil, noFacts, noPrivate, func(string) error { return nil }, &out)
	if err == nil {
		t.Fatal("want a block")
	}
	for _, w := range []string{"secret-assignment", "problem", "line 2", "pass****"} {
		if !strings.Contains(out.String(), w) {
			t.Errorf("hits output %q lacks %q", out.String(), w)
		}
	}
	if strings.Contains(out.String(), "hunter22") {
		t.Errorf("output leaks the secret: %q", out.String())
	}
}

func TestOpenedPrintsTheURLToo(t *testing.T) {
	var out bytes.Buffer
	var opened string
	if err := File(featureDraft, nil, noFacts, noPrivate, func(u string) error { opened = u; return nil }, &out); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(out.String(), "opened the prefilled") || !strings.HasSuffix(out.String(), opened+"\n") {
		t.Errorf("out %q does not end with the URL %q", out.String(), opened)
	}
}

func TestFactsAppendBeforeTheScanAndCountTowardTheCap(t *testing.T) {
	facts := Facts{Line: "mugicrew 1.2.3, linux/amd64, install npm-global, bd 1.0, claude 2.0",
		Doctor: []string{"FAIL bd-store: gone", "warn push: unset"}}
	var opened string
	if err := File(bugDraft, nil, func() Facts { return facts }, noPrivate, func(u string) error { opened = u; return nil }, &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	want := "&versions=mugicrew+dev%0Amugicrew+1.2.3%2C+linux%2Famd64%2C+install+npm-global%2C+bd+1.0%2C+claude+2.0%0AFAIL+bd-store%3A+gone%0Awarn+push%3A+unset"
	if !strings.HasSuffix(opened, want) {
		t.Errorf("bug URL %q does not end in %q", opened, want)
	}

	opened = ""
	if err := File(featureDraft, nil, func() Facts { return facts }, noPrivate, func(u string) error { opened = u; return nil }, &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(opened, "A+theme+key%0Amugicrew+1.2.3") || strings.Contains(opened, "FAIL") {
		t.Errorf("feature URL %q: want the version line only", opened)
	}

	// a home path in a doctor detail is scanned like the draft; a fact counts toward the cap
	var out bytes.Buffer
	err := File(bugDraft, nil, func() Facts { return Facts{Line: "x", Doctor: []string{"warn: password=hunter22"}} }, noPrivate, func(string) error { t.Error("opened"); return nil }, &out)
	if err == nil || !strings.Contains(out.String(), "in versions") {
		t.Errorf("fact not scanned: err %v out %q", err, out.String())
	}
	err = File(featureDraft, nil, func() Facts { return Facts{Line: strings.Repeat("a", 8000)} }, noPrivate, func(string) error { return nil }, &bytes.Buffer{})
	if err == nil || !strings.Contains(err.Error(), "over the cap") {
		t.Errorf("fact not counted toward cap: %v", err)
	}
}

func TestDerivedHitsBlockAndAllowPassesOnlyThatRule(t *testing.T) {
	priv := scan.Derived{Home: "/home/bob", Email: "bob@corp.example", BeadPrefix: "mc"}
	open := func(string) error { return nil }
	draft := func(p string) string {
		return "kind: feature\ntitle: t\n\n## problem\n" + p + "\n## proposal\nok\n"
	}
	// a bead ID in a draft section blocks the URL
	var out bytes.Buffer
	err := File(draft("see mc-ng8wf.5"), nil, noFacts, private(priv), func(string) error { t.Error("opened"); return nil }, &out)
	if err == nil || !strings.Contains(out.String(), "rule bead-id in problem") {
		t.Errorf("bead id: err %v out %q", err, out.String())
	}
	// a home path inside an appended doctor row detail blocks the URL
	out.Reset()
	err = File(bugDraft, nil, func() Facts { return Facts{Line: "x", Doctor: []string{"warn push: /home/bob/.cache/x"}} }, private(priv), func(string) error { t.Error("opened"); return nil }, &out)
	if err == nil || !strings.Contains(out.String(), "rule home-path in versions") {
		t.Errorf("home path: err %v out %q", err, out.String())
	}
	// --allow passes only the named derived rule
	both := draft("mc-ng8wf.5 and bob@corp.example")
	out.Reset()
	err = File(both, []string{"bead-id"}, noFacts, private(priv), open, &out)
	if err == nil || !strings.Contains(out.String(), "rule git-email") || strings.Contains(out.String(), "rule bead-id") {
		t.Errorf("allow bead-id: err %v out %q", err, out.String())
	}
	if err := File(both, []string{"bead-id", "git-email"}, noFacts, private(priv), open, &bytes.Buffer{}); err != nil {
		t.Errorf("both allowed: %v", err)
	}
}
