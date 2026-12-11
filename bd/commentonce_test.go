package bd_test

import (
	"errors"
	"testing"

	"jayulabs.org/mugicrew/bd"
	"jayulabs.org/mugicrew/bd/bdtest"
)

// CommentOnce writes a comment unless one already starts with the prefix, so a re-run converges.
func TestCommentOnce(t *testing.T) {
	for name, tc := range map[string]struct {
		existing []string
		want     []string
	}{
		"none yet":            {nil, []string{"AMENDMENT (p): new"}},
		"other comment":       {[]string{"hello"}, []string{"hello", "AMENDMENT (p): new"}},
		"prefix present":      {[]string{"AMENDMENT (p): old"}, []string{"AMENDMENT (p): old"}},
		"prefix not at start": {[]string{"see AMENDMENT (p): x"}, []string{"see AMENDMENT (p): x", "AMENDMENT (p): new"}},
	} {
		t.Run(name, func(t *testing.T) {
			f := bdtest.New(t, bd.Bead{ID: "t-a", Status: "open"})
			for _, c := range tc.existing {
				if err := bd.AddComment("t-a", c); err != nil {
					t.Fatal(err)
				}
			}
			if err := bd.CommentOnce("t-a", "AMENDMENT (p)", "AMENDMENT (p): new"); err != nil {
				t.Fatal(err)
			}
			cs, _ := bd.Comments("t-a")
			var got []string
			for _, c := range cs {
				got = append(got, c.Text)
			}
			if len(got) != len(tc.want) {
				t.Fatalf("comments = %q, want %q", got, tc.want)
			}
			for i := range got {
				if got[i] != tc.want[i] {
					t.Fatalf("comments = %q, want %q", got, tc.want)
				}
			}
			_ = f
		})
	}
}

func TestCommentOnceSurfacesAFailedReadAndWritesNothing(t *testing.T) {
	f := bdtest.New(t, bd.Bead{ID: "t-a", Status: "open"})
	boom := errors.New("bd comments: boom")
	f.FailOn("Comments", "t-a", boom)
	if err := bd.CommentOnce("t-a", "P", "P: x"); !errors.Is(err, boom) {
		t.Fatalf("err = %v, want %v", err, boom)
	}
	f.Heal("Comments", "t-a")
	if cs, _ := bd.Comments("t-a"); len(cs) != 0 {
		t.Fatalf("wrote %+v despite the failed read", cs)
	}
}
