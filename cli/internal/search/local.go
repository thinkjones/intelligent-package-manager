package search

import (
	"slices"
	"sort"
	"strings"

	"github.com/thinkjones/intelligent-package-manager/cli/internal/typesense"
)

// Local is keyword search without the server, over docs as Documents gives
// them, ranked the way a keyword search on the server ranks: per word of
// q.Text, ignoring case, 4 for a match in the name, 3 in the repo, 3 in an
// owning plugin's name, 2 in the description and 2 in the tags; ties go to
// the repo more other repos use, then to more stars, then to the ID. A
// blank or "*" text matches every document the filters keep. Types, Repos
// and Tags keep a document matching any of their values, ignoring case for
// repos and tags. It returns the page q asks for (Limit and Page as Params
// reads them), with Found and the type facets over every match, and the best
// match's score, which Score takes as the top on any page.
func Local(docs []map[string]any, q Query) (typesense.Result, int64) {
	terms := strings.Fields(strings.ToLower(q.Text))
	if len(terms) == 1 && terms[0] == "*" {
		terms = nil
	}
	types := set(q.Types, false)
	repos := set(q.Repos, true)
	tags := set(q.Tags, true)
	type scored struct {
		doc   map[string]any
		score int64
	}
	var all []scored
	for _, d := range docs {
		if types != nil && !types[str(d, "type")] {
			continue
		}
		repo := strings.ToLower(str(d, "repo"))
		if repos != nil && !repos[repo] {
			continue
		}
		docTags := strs(d["tags"])
		if tags != nil && !slices.ContainsFunc(docTags, func(t string) bool { return tags[strings.ToLower(t)] }) {
			continue
		}
		fields := []struct {
			text   string
			weight int64
		}{
			{strings.ToLower(str(d, "name")), 4},
			{repo, 3},
			{strings.ToLower(strings.Join(strs(d["plugin_names"]), " ")), 3},
			{strings.ToLower(str(d, "description")), 2},
			{strings.ToLower(strings.Join(docTags, " ")), 2},
		}
		var score int64
		for _, t := range terms {
			for _, f := range fields {
				if strings.Contains(f.text, t) {
					score += f.weight
				}
			}
		}
		if score == 0 && len(terms) > 0 {
			continue
		}
		all = append(all, scored{d, score})
	}
	sort.Slice(all, func(i, j int) bool {
		a, b := all[i], all[j]
		if a.score != b.score {
			return a.score > b.score
		}
		if ua, ub := Num(a.doc["used_by"]), Num(b.doc["used_by"]); ua != ub {
			return ua > ub
		}
		if sa, sb := Num(a.doc["stars"]), Num(b.doc["stars"]); sa != sb {
			return sa > sb
		}
		return str(a.doc, "id") < str(b.doc, "id")
	})

	res := typesense.Result{Found: len(all), Facets: map[string][]typesense.FacetCount{}}
	byType := map[string]int{}
	for _, s := range all {
		byType[str(s.doc, "type")]++
	}
	for typ, n := range byType {
		res.Facets["type"] = append(res.Facets["type"], typesense.FacetCount{Value: typ, Count: n})
	}
	sort.Slice(res.Facets["type"], func(i, j int) bool {
		a, b := res.Facets["type"][i], res.Facets["type"][j]
		if a.Count != b.Count {
			return a.Count > b.Count
		}
		return a.Value < b.Value
	})
	limit := pageSize(q.Limit)
	start := (max(q.Page, 1) - 1) * limit
	for _, s := range all[min(start, len(all)):min(start+limit, len(all))] {
		res.Hits = append(res.Hits, typesense.Hit{Document: s.doc, TextMatch: s.score})
	}
	var top int64
	if len(all) > 0 {
		top = all[0].score
	}
	return res, top
}

// Num is a document's number as an int: a float64 from the server's JSON, or
// an int from Documents.
func Num(v any) int {
	switch n := v.(type) {
	case float64:
		return int(n)
	case int:
		return n
	}
	return 0
}

// set is values as a lookup, lowercased when fold; nil when there are none.
func set(values []string, fold bool) map[string]bool {
	if len(values) == 0 {
		return nil
	}
	out := map[string]bool{}
	for _, v := range values {
		if fold {
			v = strings.ToLower(v)
		}
		out[v] = true
	}
	return out
}
