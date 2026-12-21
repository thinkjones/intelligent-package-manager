package search

import (
	"fmt"
	"strings"
	"testing"
)

// doc is a search document as Documents makes it.
func doc(id, name, repo, desc string, tags ...string) map[string]any {
	typ, _, _ := strings.Cut(id, ":")
	return map[string]any{"id": id, "type": typ, "name": name, "repo": repo, "description": desc,
		"tags": append([]string{}, tags...), "plugin_names": []string{}, "stars": 0, "used_by": 0}
}

func ids(res []map[string]any) string {
	var out []string
	for _, d := range res {
		out = append(out, d["id"].(string))
	}
	return strings.Join(out, ",")
}

func hitIDs(docs []map[string]any, q Query) (string, int) {
	res, _ := Local(docs, q)
	var got []map[string]any
	for _, h := range res.Hits {
		got = append(got, h.Document)
	}
	return ids(got), res.Found
}

func TestLocalRanking(t *testing.T) {
	docs := []map[string]any{
		doc("skill:o/r:pdf", "pdf", "o/r", "tdd notes"),
		doc("skill:o/r:tdd-guard", "tdd-guard", "o/r", "test-driven"),
		doc("skill:o/r:tdd", "tdd", "o/r", "Test first"),
		doc("skill:o/r:other", "other", "o/r", "nothing", "misc"),
	}
	docs[2]["plugin_names"] = []string{"tdd-kit"}
	if got, found := hitIDs(docs, Query{Text: "TDD"}); got != "skill:o/r:tdd,skill:o/r:tdd-guard,skill:o/r:pdf" || found != 3 {
		t.Errorf("name 4 + plugin 3 beats name 4 beats description 2, ignoring case: %s (%d)", got, found)
	}
	res, top := Local(docs, Query{Text: "tdd"})
	if top != 7 || res.Hits[0].TextMatch != 7 || Score(res.Hits[2], top) != "29" {
		t.Errorf("scores: top %d, first %d, third %s", top, res.Hits[0].TextMatch, Score(res.Hits[2], top))
	}
	if got, _ := hitIDs(docs, Query{Text: "misc"}); got != "skill:o/r:other" {
		t.Errorf("tags match: %s", got)
	}
}

func TestLocalTiesGoToUsedByThenStars(t *testing.T) {
	a, b, c := doc("skill:p/q:a", "tdd", "p/q", ""), doc("skill:r/s:b", "tdd", "r/s", ""), doc("skill:t/u:c", "tdd", "t/u", "")
	b["used_by"], c["stars"] = 5, 900
	if got, _ := hitIDs([]map[string]any{a, b, c}, Query{Text: "tdd"}); got != "skill:r/s:b,skill:t/u:c,skill:p/q:a" {
		t.Errorf("used_by, then stars, then ID: %s", got)
	}
	// Numbers from the server's JSON are float64.
	a["used_by"] = 9.0
	if got, _ := hitIDs([]map[string]any{a, b, c}, Query{Text: "tdd"}); !strings.HasPrefix(got, "skill:p/q:a") {
		t.Errorf("float used_by: %s", got)
	}
}

func TestLocalFilters(t *testing.T) {
	docs := []map[string]any{
		doc("skill:o/r:tdd", "tdd", "o/r", "Test first", "Testing"),
		doc("skill:o/r:pdf", "pdf", "o/r", ""),
		doc("agent:x/y:tdd", "tdd", "x/y", ""),
	}
	for _, c := range []struct {
		q    Query
		want string
	}{
		{Query{Text: "tdd", Types: []string{"agent"}}, "agent:x/y:tdd"},
		{Query{Text: "tdd", Types: []string{"agent", "skill"}}, "agent:x/y:tdd,skill:o/r:tdd"},
		{Query{Text: "*", Repos: []string{"O/R"}}, "skill:o/r:pdf,skill:o/r:tdd"},
		{Query{Text: "", Repos: []string{"x/y"}}, "agent:x/y:tdd"},
		{Query{Text: "tdd", Tags: []string{"testing"}}, "skill:o/r:tdd"},
		{Query{Text: "*"}, "agent:x/y:tdd,skill:o/r:pdf,skill:o/r:tdd"},
		{Query{Text: "nomatch"}, ""},
	} {
		if got, _ := hitIDs(docs, c.q); got != c.want {
			t.Errorf("%+v: got %q want %q", c.q, got, c.want)
		}
	}
}

func TestLocalPagesAndFacets(t *testing.T) {
	var docs []map[string]any
	for i := range 45 {
		typ := "skill"
		if i%3 == 0 {
			typ = "agent"
		}
		docs = append(docs, doc(fmt.Sprintf("%s:o/r:s%02d", typ, i), "tdd", "o/r", ""))
	}
	res, _ := Local(docs, Query{Text: "tdd"})
	if len(res.Hits) != 20 || res.Found != 45 {
		t.Errorf("default page: %d hits, found %d", len(res.Hits), res.Found)
	}
	if f := res.Facets["type"]; len(f) != 2 || f[0].Value != "skill" || f[0].Count != 30 || f[1].Count != 15 {
		t.Errorf("facets over every match: %+v", f)
	}
	res, _ = Local(docs, Query{Text: "tdd", Limit: 20, Page: 3})
	// 15 agents sort first, then the skills: the 41st match is skill s38.
	if len(res.Hits) != 5 || res.Hits[0].Document["id"] != "skill:o/r:s38" {
		t.Errorf("page 3: %d hits, first %v", len(res.Hits), res.Hits[0].Document["id"])
	}
	if res, _ := Local(docs, Query{Text: "tdd", Page: 9}); len(res.Hits) != 0 || res.Found != 45 {
		t.Errorf("past the end: %d hits, found %d", len(res.Hits), res.Found)
	}
	if res, _ := Local(docs, Query{Text: "tdd", Limit: 1000}); len(res.Hits) != 45 {
		t.Errorf("limit caps at 250, not below the matches: %d", len(res.Hits))
	}
}

func TestLocalOverDocuments(t *testing.T) {
	docs, err := Documents(fixture(t))
	if err != nil {
		t.Fatal(err)
	}
	res, _ := Local(docs, Query{Text: "tools"})
	if len(res.Hits) != 2 || res.Hits[0].Document["id"] != "plugin:o/r:p" || res.Hits[1].Document["id"] != "skill:o/r:p/skills/s" {
		t.Errorf("a plugin's name finds the plugin, then its skills: %+v", res.Hits)
	}
	var b strings.Builder
	Table(&b, res, TableOptions{})
	if !strings.Contains(b.String(), "10") || !strings.Contains(b.String(), "2 match(es)") {
		t.Errorf("Table reads Documents' int stars:\n%s", b.String())
	}
}
