package cli

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/thinkjones/intelligent-package-manager/cli/internal/catalog"
	"github.com/thinkjones/intelligent-package-manager/cli/internal/search"
)

// importBatch is how many documents go in one import request.
const importBatch = 500

// loadedFile, in <cache>/typesense, holds the digest of the documents the
// last load imported in full.
const loadedFile = "loaded"

// docsDigest is a hex SHA-256 over docs: JSON writes map keys sorted, so the
// same catalog gives the same digest.
func docsDigest(docs []map[string]any) string {
	h := sha256.New()
	enc := json.NewEncoder(h)
	for _, d := range docs {
		_ = enc.Encode(d)
	}
	return hex.EncodeToString(h.Sum(nil))
}

// indexCurrent reports whether an index of n documents was loaded from docs:
// the count matches and the last full load had docs' digest.
func indexCurrent(sys System, docs []map[string]any, n int) bool {
	p, err := ipmPaths(sys)
	if err != nil || n != len(docs) {
		return false
	}
	stamp, err := os.ReadFile(filepath.Join(p.Typesense(), loadedFile))
	return err == nil && strings.TrimSpace(string(stamp)) == docsDigest(docs)
}

// runLoad rebuilds the search index from catalog/: drop, create, import.
func runLoad(sys System) error {
	p, err := ipmPaths(sys)
	if err != nil {
		return err
	}
	docs, err := search.Documents(p.Catalog())
	if err != nil {
		return err
	}
	return loadDocs(sys, docs)
}

// loadDocs replaces the search index with docs, then records their digest
// when every one imported.
func loadDocs(sys System, docs []map[string]any) error {
	p, err := ipmPaths(sys)
	if err != nil {
		return err
	}
	c, err := tsClient(sys)
	if err != nil {
		return err
	}
	start := sys.Now()
	// The index stops matching any digest the moment it is dropped.
	if err := os.Remove(filepath.Join(p.Typesense(), loadedFile)); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if err := c.DeleteCollection(search.Collection); err != nil {
		return tsError(err)
	}
	if err := c.CreateCollection(search.Schema()); err != nil {
		return tsError(err)
	}
	fmt.Fprintf(sys.Stdout, "importing %d document(s) — the first load embeds each one, so it takes a minute or two\n", len(docs))
	counts := map[string]int{}
	failed := 0
	for i := 0; i < len(docs); i += importBatch {
		batch := docs[i:min(i+importBatch, len(docs))]
		results, err := c.Import(search.Collection, batch)
		if err != nil {
			return tsError(err)
		}
		for j, d := range batch {
			if j < len(results) && !results[j].Success {
				failed++
				fmt.Fprintf(sys.Stdout, "%s %s: %s\n", bad, d["id"], results[j].Error)
				continue
			}
			counts[d["type"].(string)]++
		}
		sys.progress(i+len(batch), len(docs), "documents")
	}
	tw := tabwriter.NewWriter(sys.Stdout, 0, 0, 2, ' ', 0)
	for _, typ := range catalog.Types {
		fmt.Fprintf(tw, "%s\t%d\n", typ, counts[typ])
	}
	tw.Flush()
	fmt.Fprintf(sys.Stdout, "\n%d imported, %d failed in %s — collection %q\n",
		len(docs)-failed, failed, sys.Now().Sub(start).Round(time.Second), search.Collection)
	if failed > 0 {
		return &ExitError{Code: 1}
	}
	return os.WriteFile(filepath.Join(p.Typesense(), loadedFile), []byte(docsDigest(docs)+"\n"), 0o644)
}
