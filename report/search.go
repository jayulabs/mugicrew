// Package report is mugicrew's upstream-reporting path (ADR 0476): it searches
// the public jayulabs/mugicrew issues and never posts, holds no credential.
package report

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
)

// APIBase is GitHub's REST API root; tests point Search at a local server.
const APIBase = "https://api.github.com"

// qualifier is a search term carrying its own GitHub qualifier (repo:, org:, user:,
// is:, optionally negated); GitHub ORs repeated repo: qualifiers, so one would widen
// the search past the public repo.
var qualifier = regexp.MustCompile(`(?i)^-?(repo|org|user|is):`)

// stripQualifiers drops qualifier-shaped terms; plain words pass through.
func stripQualifiers(terms string) string {
	var keep []string
	for _, w := range strings.Fields(terms) {
		if !qualifier.MatchString(w) {
			keep = append(keep, w)
		}
	}
	return strings.Join(keep, " ")
}

// MaxMatches caps how many matches a search shows: enough to spot a duplicate.
const MaxMatches = 10

// Issue is one search match.
type Issue struct{ Title, State, URL string }

// Search is one unauthenticated GET to the issue search API scoped to
// repo:jayulabs/mugicrew is:issue, open and closed, in GitHub's relevance
// (best-match) order. Any failure, a 403/429 rate limit included, is an error:
// never an empty list that reads as "no matches".
func Search(apiBase, terms string) ([]Issue, error) {
	q := url.Values{}
	q.Set("q", stripQualifiers(terms)+" repo:jayulabs/mugicrew is:issue")
	q.Set("per_page", fmt.Sprint(MaxMatches))
	req, err := http.NewRequest(http.MethodGet, apiBase+"/search/issues?"+q.Encode(), nil)
	if err != nil {
		return nil, fmt.Errorf("search did not run: %w", err)
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "mugicrew")
	resp, err := (&http.Client{Timeout: 15 * time.Second}).Do(req)
	if err != nil {
		return nil, fmt.Errorf("search did not run: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		why := resp.Status
		if resp.StatusCode == http.StatusForbidden || resp.StatusCode == http.StatusTooManyRequests {
			why += " (rate limited; try again shortly)"
		}
		return nil, fmt.Errorf("search did not run: GitHub answered %s", why)
	}
	var body struct {
		Items []struct {
			Title   string `json:"title"`
			State   string `json:"state"`
			HTMLURL string `json:"html_url"`
		} `json:"items"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		return nil, fmt.Errorf("search did not run: unreadable response: %w", err)
	}
	var out []Issue
	for _, it := range body.Items {
		if len(out) == MaxMatches {
			break
		}
		out = append(out, Issue{it.Title, it.State, it.HTMLURL})
	}
	return out, nil
}
