package report

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestSearchScopesToTheRepoAndDecodesMatches(t *testing.T) {
	var gotQuery, gotAuth, gotPath string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath, gotQuery, gotAuth = r.URL.Path, r.URL.Query().Get("q"), r.Header.Get("Authorization")
		w.Write([]byte(`{"total_count":2,"items":[
			{"title":"Doctor lies","state":"open","html_url":"https://github.com/jayulabs/mugicrew/issues/3"},
			{"title":"Old crash","state":"closed","html_url":"https://github.com/jayulabs/mugicrew/issues/1"}]}`))
	}))
	defer srv.Close()

	got, err := Search(srv.URL, "doctor crash")
	if err != nil {
		t.Fatal(err)
	}
	if gotPath != "/search/issues" {
		t.Errorf("path = %q", gotPath)
	}
	if want := "doctor crash repo:jayulabs/mugicrew is:issue"; gotQuery != want {
		t.Errorf("q = %q, want %q", gotQuery, want)
	}
	if gotAuth != "" {
		t.Errorf("sent Authorization %q; search is unauthenticated", gotAuth)
	}
	want := []Issue{
		{"Doctor lies", "open", "https://github.com/jayulabs/mugicrew/issues/3"},
		{"Old crash", "closed", "https://github.com/jayulabs/mugicrew/issues/1"},
	}
	if len(got) != 2 || got[0] != want[0] || got[1] != want[1] {
		t.Errorf("got %+v, want %+v", got, want)
	}
}

func TestSearchCapsTheResultCount(t *testing.T) {
	var gotPer string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPer = r.URL.Query().Get("per_page")
		w.Write([]byte(`{"items":[` + strings.Repeat(`{"title":"t","state":"open","html_url":"u"},`, 9) + `{"title":"t","state":"open","html_url":"u"}]}`))
	}))
	defer srv.Close()
	got, err := Search(srv.URL, "x")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) > MaxMatches || gotPer == "" {
		t.Errorf("got %d matches, per_page %q; want at most %d", len(got), gotPer, MaxMatches)
	}
}

func TestSearchZeroMatchesIsNotAnError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"total_count":0,"items":[]}`))
	}))
	defer srv.Close()
	got, err := Search(srv.URL, "nothing")
	if err != nil || len(got) != 0 {
		t.Errorf("got %v, %v", got, err)
	}
}

func TestSearchRefusalsAreErrorsNeverNoMatches(t *testing.T) {
	for _, code := range []int{403, 429, 500} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			http.Error(w, `{"message":"API rate limit exceeded"}`, code)
		}))
		_, err := Search(srv.URL, "x")
		srv.Close()
		if err == nil || !strings.Contains(err.Error(), "search did not run") {
			t.Errorf("status %d: err = %v, want a 'search did not run' error", code, err)
		}
	}
	srv := httptest.NewServer(http.NotFoundHandler())
	url := srv.URL
	srv.Close() // connection refused
	if _, err := Search(url, "x"); err == nil || !strings.Contains(err.Error(), "search did not run") {
		t.Errorf("network failure: err = %v", err)
	}
}

func TestSearchStripsQualifierShapedTerms(t *testing.T) {
	var gotQuery string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotQuery = r.URL.Query().Get("q")
		w.Write([]byte(`{"items":[]}`))
	}))
	defer srv.Close()
	if _, err := Search(srv.URL, "doctor repo:other/x is:pr -repo:a/b ORG:evil user:me crash"); err != nil {
		t.Fatal(err)
	}
	if want := "doctor crash repo:jayulabs/mugicrew is:issue"; gotQuery != want {
		t.Errorf("q = %q, want %q", gotQuery, want)
	}
}
