package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/thinkjones/intelligent-package-manager/cli/internal/catgraph"
	"github.com/thinkjones/intelligent-package-manager/cli/internal/tui"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/thinkjones/intelligent-package-manager/cli/internal/catalog"
	"github.com/thinkjones/intelligent-package-manager/cli/internal/project"
	"github.com/thinkjones/intelligent-package-manager/cli/internal/search"
	"github.com/thinkjones/intelligent-package-manager/cli/internal/sources"
)

// fake is a System with no real environment, git or claude. Output answers
// from canned results keyed by the program name and its first arguments.
type fake struct {
	width   int // the terminal width TermWidth reports; 0 is not a terminal
	env     map[string]string
	out     bytes.Buffer
	errOut  bytes.Buffer
	onPath  map[string]bool
	results map[string]result
	// full answers by the whole command line, before results; dirs records
	// each call's working directory, in the same order as calls.
	full map[string]result
	// queue answers a whole command line once per entry, in order, before
	// full.
	queue map[string][]result
	dirs  []string
	mu    sync.Mutex
	calls []string
	http  *http.Client
	cwd   string
	// stdin is what Stdin reads; interactive is what Interactive reports;
	// exe is the running binary; checklist stands in for the Bubble Tea
	// program (nil: quit without confirming).
	stdin       string
	interactive bool
	exe         string
	checklist   func(*tui.Checklist) error
}

type result struct {
	out string
	err error
}

// cacheOf is the IPM_CACHE_DIR newFake gives a checkout root.
func cacheOf(root string) string { return filepath.Join(root, ".ipm-cache") }

func newFake(root string) *fake {
	return &fake{
		env:    map[string]string{"IPM_HOME": filepath.Join(root, ".ipm-home"), "IPM_CACHE_DIR": cacheOf(root)},
		onPath: map[string]bool{},
		results: map[string]result{
			"git conf":    {"Ada Lovelace\n", nil},
			"git remo":    {"git@github.com:ada/skills.git\n", nil},
			"claude plug": {"ok", nil},
		},
	}
}

func (f *fake) system() System {
	return System{
		Stdout:    &f.out,
		Stderr:    &f.errOut,
		Getenv:    func(k string) string { return f.env[k] },
		TermWidth: func() int { return f.width },
		LookPath: func(p string) (string, error) {
			if f.onPath[p] {
				return "/bin/" + p, nil
			}
			return "", errors.New("not found")
		},
		Output: func(dir, name string, args ...string) (string, error) {
			key := name
			// skip git's "-C <dir>"
			for _, a := range args {
				if a == "-C" || a == dir {
					continue
				}
				key += " " + a[:min(4, len(a))]
				break
			}
			f.mu.Lock()
			defer f.mu.Unlock()
			line := name + " " + strings.Join(args, " ")
			f.calls = append(f.calls, line)
			f.dirs = append(f.dirs, dir)
			if q := f.queue[line]; len(q) > 0 {
				f.queue[line] = q[1:]
				return q[0].out, q[0].err
			}
			if r, ok := f.full[line]; ok {
				return r.out, r.err
			}
			r := f.results[key]
			return r.out, r.err
		},
		HTTP: f.http,
		Getwd: func() (string, error) {
			if f.cwd != "" {
				return f.cwd, nil
			}
			return filepath.Dir(f.env["IPM_HOME"]), nil
		},
		Now:         func() time.Time { return time.Date(2026, 10, 9, 0, 0, 0, 0, time.UTC) },
		Version:     "test",
		Stdin:       strings.NewReader(f.stdin),
		Interactive: func() bool { return f.interactive },
		Executable:  func() (string, error) { return f.exe, nil },
		RunChecklist: func(c *tui.Checklist) error {
			if f.checklist == nil {
				return nil
			}
			return f.checklist(c)
		},
	}
}

func (f *fake) run(args ...string) error { return Run(args, f.system()) }

func write(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

// checkout is an empty working directory; newFake puts IPM_HOME and
// IPM_CACHE_DIR inside it.
func checkout(t *testing.T) string {
	t.Helper()
	root := filepath.Join(t.TempDir(), "work")
	if err := os.MkdirAll(root, 0o755); err != nil {
		t.Fatal(err)
	}
	return root
}

func TestHelpAndVersion(t *testing.T) {
	f := newFake("")
	if err := f.run(); err != nil || !strings.Contains(f.out.String(), "marketplace") {
		t.Fatalf("help: %v\n%s", err, f.out.String())
	}
	f.out.Reset()
	if err := f.run("help", "catalog", "sync"); err != nil || !strings.Contains(f.out.String(), "-upgrade") {
		t.Fatalf("help sync: %v\n%s", err, f.out.String())
	}
	f.out.Reset()
	if err := f.run("search", "--help"); err != nil || !strings.Contains(f.out.String(), "--type stringArray") {
		t.Fatalf("search --help: %v\n%s", err, f.out.String())
	}
	f.out.Reset()
	if err := f.run("help", "pack", "build"); err != nil || strings.Contains(f.out.String(), "-no-validate claude") {
		t.Fatalf("a backquoted usage turns into a flag argument name:\n%s", f.out.String())
	}
	f.out.Reset()
	if err := f.run("--version"); err != nil || f.out.String() != "ipm test\n" {
		t.Fatalf("version: %v %q", err, f.out.String())
	}
}

func TestUsageErrors(t *testing.T) {
	for _, args := range [][]string{
		{"nope"},
		{"--nope"},
		{"catalog", "sync", "--bogus"},
		{"catalog", "sync", "stray"},
		{"help", "nope"},
		{"help", "a", "b"},
		{"catalog", "sync", "-upgrade"}, // POSIX flags: long flags take two dashes
		{"marketplace", "stats", "x"},
		{"marketplace", "bogus"},
		{"marketplace", "add"},
		{"pack", "add", "kit"},
		{"pack", "new"},
		{"show"},
		{"show", "a", "b"},
	} {
		var usage *UsageError
		if err := newFake("").run(args...); !errors.As(err, &usage) {
			t.Errorf("%v: want a UsageError, got %v", args, err)
		}
	}
}

func TestDoctorRows(t *testing.T) {
	f := newFake(checkout(t))
	f.onPath["pnpm"] = true
	f.results["pnpm --ve"] = result{"12.16.1\n", nil}
	withSources(t, f, map[string]map[string]string{"o/r": {"skills/one/SKILL.md": "x"}})
	f.run("catalog", "sync")
	f.out.Reset()
	if err := f.run("doctor"); err != nil {
		t.Fatalf("%v\n%s", err, f.out.String())
	}
	out := f.out.String()
	for _, want := range []string{"✓ home", "✓ cache", "✓ pnpm", "12.16.1", "✓ sources", "1 synced", "✓ pinned", "none yet", "✓ catalog", "! docker", "! typesense", "! claude", "0 problem(s)"} {
		if !strings.Contains(out, want) {
			t.Errorf("doctor missing %q:\n%s", want, out)
		}
	}
	sources.AddPins(filepath.Join(f.env["IPM_HOME"], "pinned"), map[string]string{"o--r--bbbbbbbbbbbb": "github:o/r#" + strings.Repeat("b", 40)})
	f.out.Reset()
	f.run("doctor")
	if want := "1 commit(s), in " + filepath.Join(f.env["IPM_HOME"], "pinned"); !strings.Contains(f.out.String(), want) {
		t.Errorf("doctor missing %q:\n%s", want, f.out.String())
	}
	f = newFake(checkout(t))
	var exit *ExitError
	if err := f.run("doctor"); !errors.As(err, &exit) || !strings.Contains(f.out.String(), "✗ pnpm") || !strings.Contains(f.out.String(), "! sources") || !strings.Contains(f.out.String(), "! catalog") {
		t.Errorf("bare machine: %v\n%s", err, f.out.String())
	}
}

func regexpMatch(pattern, s string) bool { return regexp.MustCompile(pattern).MatchString(s) }

// withRepos writes catalog/repos.jsonl holding the given repo IDs' records.
func withRepos(t *testing.T, root string, repos ...string) {
	t.Helper()
	var b strings.Builder
	for _, r := range repos {
		fmt.Fprintf(&b, "{\"id\":\"repo:%s\",\"type\":\"repo\",\"repo\":%q}\n", r, r)
	}
	write(t, filepath.Join(cacheOf(root), "catalog", "repos.jsonl"), b.String())
}

const ghRepoJSON = `{"stargazers_count":7,"forks_count":1,"description":"d","topics":[],"license":{"spdx_id":"MIT"},"pushed_at":"2026-10-01T00:00:00Z","archived":false,"default_branch":"main"}`

func TestStatsCommand(t *testing.T) {
	root := checkout(t)
	withRepos(t, root, "o/r", "https://gitlab.com/g/p")
	f := newFake(root)
	f.onPath["gh"] = true
	f.results["gh auth"] = result{"Logged in", nil}
	f.results["gh api"] = result{ghRepoJSON, nil}
	if err := f.run("marketplace", "stats"); err != nil {
		t.Fatalf("%v\n%s", err, f.out.String())
	}
	data, _ := os.ReadFile(filepath.Join(cacheOf(root), "catalog", "github.jsonl"))
	if strings.Count(string(data), "\n") != 1 || !strings.Contains(string(data), `"repo":"o/r","stars":7`) ||
		!strings.Contains(string(data), `"fetched_at":"2026-10-09T00:00:00Z"`) {
		t.Errorf("github.jsonl:\n%s", data)
	}
	if !strings.Contains(f.out.String(), "gitlab.com/g/p") || !strings.Contains(f.out.String(), "1 fetched, 1 skipped, 0 failed") {
		t.Errorf("output:\n%s", f.out.String())
	}
}

func TestStatsSkipsReposGitHubDoesNotHave(t *testing.T) {
	root := checkout(t)
	withRepos(t, root, "o/r", "o/gone")
	f := newFake(root)
	f.onPath["gh"] = true
	f.results["gh auth"] = result{"Logged in", nil}
	f.results["gh api"] = result{ghRepoJSON, nil}
	f.full = map[string]result{"gh api repos/o/gone": {`{"message":"Not Found","status":"404"}gh: Not Found (HTTP 404)`, errors.New("exit status 1")}}
	if err := f.run("marketplace", "stats"); err != nil {
		t.Fatalf("a repo GitHub doesn't have should not fail stats: %v\n%s", err, f.out.String())
	}
	out := f.out.String()
	if !strings.Contains(out, "- o/gone  not found on GitHub (deleted, renamed or private), skipped") ||
		!strings.Contains(out, "1 fetched, 1 skipped, 0 failed") || strings.Contains(out, "✗") {
		t.Errorf("output:\n%s", out)
	}
	if data, _ := os.ReadFile(filepath.Join(cacheOf(root), "catalog", "github.jsonl")); !strings.Contains(string(data), `"repo":"o/r"`) || strings.Contains(string(data), "o/gone") {
		t.Errorf("github.jsonl:\n%s", data)
	}
}

func TestStatsKeepsPreviousRecordOnFailure(t *testing.T) {
	root := checkout(t)
	withRepos(t, root, "o/r")
	prev := `{"archived":false,"default_branch":"main","description":"old","fetched_at":"2026-01-01T00:00:00Z","forks":0,"license":"","pushed_at":"","repo":"o/r","stars":1,"topics":[]}` + "\n"
	write(t, filepath.Join(cacheOf(root), "catalog", "github.jsonl"), prev)
	f := newFake(root)
	f.onPath["gh"] = true
	f.results["gh api"] = result{"HTTP 502", errors.New("exit 1")}
	var exit *ExitError
	if err := f.run("marketplace", "stats"); !errors.As(err, &exit) || exit.Code != 1 {
		t.Errorf("want exit 1, got %v", err)
	}
	if data, _ := os.ReadFile(filepath.Join(cacheOf(root), "catalog", "github.jsonl")); string(data) != prev {
		t.Errorf("previous record changed:\n%s", data)
	}
}

func TestStatsNeedsGh(t *testing.T) {
	root := checkout(t)
	withRepos(t, root, "o/r")
	err := newFake(root).run("marketplace", "stats")
	if err == nil || !strings.Contains(err.Error(), "gh") {
		t.Errorf("got %v", err)
	}
	if _, err := os.Stat(filepath.Join(cacheOf(root), "catalog", "github.jsonl")); !os.IsNotExist(err) {
		t.Errorf("github.jsonl should not exist")
	}
}

func typesenseAt(f *fake, srv *httptest.Server) {
	target, _ := url.Parse(srv.URL)
	f.http = &http.Client{Transport: rewrite{target, srv.Client().Transport}}
}

type rewrite struct {
	target *url.URL
	next   http.RoundTripper
}

func (r rewrite) RoundTrip(req *http.Request) (*http.Response, error) {
	req = req.Clone(req.Context())
	req.URL.Scheme, req.URL.Host = r.target.Scheme, r.target.Host
	return r.next.RoundTrip(req)
}

// healthy is a Typesense stand-in that is up and holds n documents.
func healthy(t *testing.T, n int) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/health" {
			fmt.Fprint(w, `{"ok":true}`)
			return
		}
		fmt.Fprintf(w, `{"num_documents":%d}`, n)
	}))
	t.Cleanup(srv.Close)
	return srv
}

func dockerFake(t *testing.T, inspect result) (*fake, string) {
	t.Helper()
	root := checkout(t)
	f := newFake(root)
	f.onPath["docker"] = true
	f.results["docker info"] = result{"ok", nil}
	f.results["docker insp"] = inspect
	typesenseAt(f, healthy(t, 0))
	return f, root
}

func callWith(f *fake, prefix string) string {
	for _, c := range f.calls {
		if strings.HasPrefix(c, prefix) {
			return c
		}
	}
	return ""
}

func TestServeCreatesContainer(t *testing.T) {
	f, root := dockerFake(t, result{"Error: No such object", errors.New("exit 1")})
	if err := f.run("catalog", "serve"); err != nil {
		t.Fatalf("%v\n%s", err, f.out.String())
	}
	keyFile := filepath.Join(cacheOf(root), "typesense", "api-key")
	key, err := os.ReadFile(keyFile)
	info, _ := os.Stat(keyFile)
	if err != nil || !regexpMatch(`^[0-9a-f]{32}$`, string(key)) || info.Mode().Perm() != 0o600 {
		t.Fatalf("key %q %v %v", key, err, info.Mode())
	}
	want := "docker run -d --name ipm-typesense -p 127.0.0.1:8108:8108 -v " + filepath.Join(cacheOf(root), "typesense", "data") +
		":/data typesense/typesense:30.2 --data-dir /data --api-key " + string(key)
	if got := callWith(f, "docker run"); got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
	f2, _ := dockerFake(t, result{"Error", errors.New("exit 1")})
	f2.env = f.env
	f2.run("catalog", "serve")
	if again, _ := os.ReadFile(keyFile); string(again) != string(key) {
		t.Error("the key must be reused")
	}
}

func TestServeLeavesRunningContainer(t *testing.T) {
	f, _ := dockerFake(t, result{"true\n", nil})
	if err := f.run("catalog", "serve"); err != nil {
		t.Fatal(err)
	}
	if callWith(f, "docker run") != "" || callWith(f, "docker start") != "" {
		t.Errorf("calls %v", f.calls)
	}
}

func TestServeStartsStoppedContainer(t *testing.T) {
	f, _ := dockerFake(t, result{"false\n", nil})
	if err := f.run("catalog", "serve"); err != nil {
		t.Fatal(err)
	}
	if callWith(f, "docker start ipm-typesense") == "" {
		t.Errorf("calls %v", f.calls)
	}
}

func TestServeStop(t *testing.T) {
	f, _ := dockerFake(t, result{"true", nil})
	if err := f.run("catalog", "serve", "--stop"); err != nil {
		t.Fatal(err)
	}
	if callWith(f, "docker stop ipm-typesense") == "" {
		t.Errorf("calls %v", f.calls)
	}
}

func TestServeWithoutDocker(t *testing.T) {
	f := newFake(checkout(t))
	if err := f.run("catalog", "serve"); err == nil || !strings.Contains(err.Error(), "Docker") {
		t.Errorf("no docker: %v", err)
	}
	f.onPath["docker"] = true
	f.results["docker info"] = result{"Cannot connect", errors.New("exit 1")}
	if err := f.run("catalog", "serve"); err == nil || !strings.Contains(err.Error(), "not running") {
		t.Errorf("docker down: %v", err)
	}
}

func TestServeHealthTimeout(t *testing.T) {
	defer func(e, f time.Duration) { healthEvery, healthFor = e, f }(healthEvery, healthFor)
	healthEvery, healthFor = 10*time.Millisecond, 50*time.Millisecond
	f, _ := dockerFake(t, result{"true", nil})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(503) }))
	defer srv.Close()
	typesenseAt(f, srv)
	if err := f.run("catalog", "serve"); err == nil || !strings.Contains(err.Error(), "docker logs ipm-typesense") {
		t.Errorf("got %v", err)
	}
}

func TestDoctorReportsTypesense(t *testing.T) {
	f, root := dockerFake(t, result{"true", nil})
	os.MkdirAll(filepath.Join(cacheOf(root), "typesense"), 0o755)
	os.WriteFile(filepath.Join(cacheOf(root), "typesense", "api-key"), []byte("k"), 0o600)
	typesenseAt(f, healthy(t, 42))
	f.run("doctor")
	if !strings.Contains(f.out.String(), "✓ docker") || !strings.Contains(f.out.String(), "42 document(s)") {
		t.Errorf("doctor:\n%s", f.out.String())
	}
}

// withCatalog writes a catalog with n skills (and empty files for the other
// types) under root, and a search key.
func withCatalog(t *testing.T, root string, n int) {
	t.Helper()
	var skills strings.Builder
	for i := range n {
		fmt.Fprintf(&skills, "{\"id\":\"skill:o/r:s%04d\",\"type\":\"skill\",\"name\":\"s%d\",\"repo\":\"o/r\"}\n", i, i)
	}
	for _, typ := range catalog.Types {
		body := ""
		if typ == catalog.TypeSkill {
			body = skills.String()
		}
		write(t, filepath.Join(cacheOf(root), "catalog", catalog.Files[typ]), body)
	}
	write(t, filepath.Join(cacheOf(root), "typesense", "api-key"), "k")
}

// tsRecorder is a fake Typesense that records requests, is healthy, holds
// docs documents and answers imports with one result line per document;
// fail names IDs to reject.
type tsRecorder struct {
	mu       sync.Mutex
	requests []string
	batches  []int
	status   int
	docs     int
	fail     map[string]bool
}

func (r *tsRecorder) ServeHTTP(w http.ResponseWriter, req *http.Request) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.requests = append(r.requests, req.Method+" "+req.URL.Path)
	if r.status != 0 {
		w.WriteHeader(r.status)
		return
	}
	if strings.HasSuffix(req.URL.Path, "/import") {
		body, _ := io.ReadAll(req.Body)
		lines := strings.Split(strings.TrimSpace(string(body)), "\n")
		r.batches = append(r.batches, len(lines))
		for _, l := range lines {
			var d map[string]any
			json.Unmarshal([]byte(l), &d)
			if r.fail[d["id"].(string)] {
				fmt.Fprintln(w, `{"code":400,"error":"bad","success":false}`)
			} else {
				fmt.Fprintln(w, `{"success":true}`)
			}
		}
		return
	}
	switch {
	case req.URL.Path == "/health":
		fmt.Fprint(w, `{"ok":true}`)
	case req.Method == "GET" && req.URL.Path == "/collections/artifacts":
		fmt.Fprintf(w, `{"num_documents":%d}`, r.docs)
	default:
		fmt.Fprint(w, `{}`)
	}
}

// imports is how many import requests r has seen.
func (r *tsRecorder) imports() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	n := 0
	for _, q := range r.requests {
		if strings.HasSuffix(q, "/import") {
			n++
		}
	}
	return n
}

func TestServeLoadsTheCatalogWhenTheIndexDiffers(t *testing.T) {
	f, root := dockerFake(t, result{"true\n", nil})
	withCatalog(t, root, 3)
	rec := &tsRecorder{}
	srv := httptest.NewServer(rec)
	t.Cleanup(srv.Close)
	typesenseAt(f, srv)
	serve := func(want int, why string) {
		t.Helper()
		before := rec.imports()
		f.out.Reset()
		if err := f.run("catalog", "serve"); err != nil {
			t.Fatalf("%s: %v\n%s", why, err, f.out.String())
		}
		if got := rec.imports() - before; got != want {
			t.Errorf("%s: %d import(s), want %d\n%s", why, got, want, f.out.String())
		}
	}
	serve(1, "an empty index is loaded")
	if !strings.Contains(f.out.String(), "3 imported") {
		t.Errorf("load output:\n%s", f.out.String())
	}
	rec.docs = 3
	serve(0, "an index loaded from this catalog is kept")
	if !strings.Contains(f.out.String(), "✓ search index current (3 document(s))") {
		t.Errorf("current:\n%s", f.out.String())
	}
	write(t, filepath.Join(cacheOf(root), "catalog", "github.jsonl"), `{"repo":"o/r","stars":5}`+"\n")
	serve(1, "the same count with new stars is loaded again")
	rec.docs = 2
	serve(1, "a count that differs is loaded again")
	rec.docs = 3
	write(t, filepath.Join(cacheOf(root), "catalog", "github.jsonl"), `{"repo":"o/r","stars":6}`+"\n")
	rec.fail = map[string]bool{"skill:o/r:s0001": true}
	if err := f.run("catalog", "serve"); err == nil {
		t.Error("a failed load exits 1")
	}
	rec.fail = nil
	serve(1, "after a failed load nothing counts as current")
}

func loadFake(t *testing.T, n int) (*fake, *tsRecorder) {
	t.Helper()
	root := checkout(t)
	withCatalog(t, root, n)
	rec := &tsRecorder{}
	srv := httptest.NewServer(rec)
	t.Cleanup(srv.Close)
	f := newFake(root)
	typesenseAt(f, srv)
	return f, rec
}

func TestLoadRebuildsCollection(t *testing.T) {
	f, rec := loadFake(t, 1200)
	if err := runLoad(f.system()); err != nil {
		t.Fatalf("%v\n%s", err, f.out.String())
	}
	if len(rec.requests) < 3 || rec.requests[0] != "DELETE /collections/artifacts" || rec.requests[1] != "POST /collections" {
		t.Errorf("requests %v", rec.requests)
	}
	if !reflect.DeepEqual(rec.batches, []int{500, 500, 200}) {
		t.Errorf("batches %v", rec.batches)
	}
	if !regexpMatch(`(?m)^skill\s+1200$`, f.out.String()) || !strings.Contains(f.out.String(), "1200 imported") {
		t.Errorf("output:\n%s", f.out.String())
	}
}

func TestLoadReportsFailures(t *testing.T) {
	f, rec := loadFake(t, 3)
	rec.fail = map[string]bool{"skill:o/r:s0001": true}
	var exit *ExitError
	if err := runLoad(f.system()); !errors.As(err, &exit) || exit.Code != 1 {
		t.Errorf("want exit 1, got %v", err)
	}
	if !strings.Contains(f.out.String(), "skill:o/r:s0001") || !strings.Contains(f.out.String(), "bad") {
		t.Errorf("output:\n%s", f.out.String())
	}
}

func TestLoadNeedsServer(t *testing.T) {
	root := checkout(t)
	withCatalog(t, root, 1)
	os.Remove(filepath.Join(cacheOf(root), "typesense", "api-key"))
	if err := runLoad(newFake(root).system()); err == nil || !strings.Contains(err.Error(), "ipm catalog serve") {
		t.Errorf("no key: %v", err)
	}
	f, _ := loadFake(t, 1)
	srv := httptest.NewServer(http.NotFoundHandler())
	typesenseAt(f, srv)
	srv.Close()
	if err := runLoad(f.system()); err == nil || !strings.Contains(err.Error(), "ipm catalog serve") {
		t.Errorf("server down: %v", err)
	}
}

func TestLoadWrongKey(t *testing.T) {
	f, rec := loadFake(t, 1)
	rec.status = 401
	if err := runLoad(f.system()); err == nil || !strings.Contains(err.Error(), "port 8108") {
		t.Errorf("got %v", err)
	}
}

func TestLoadWithoutCatalog(t *testing.T) {
	f, rec := loadFake(t, 1)
	os.RemoveAll(filepath.Join(f.env["IPM_CACHE_DIR"], "catalog"))
	if err := runLoad(f.system()); err == nil || !strings.Contains(err.Error(), "ipm catalog rebuild") {
		t.Errorf("got %v", err)
	}
	if len(rec.requests) != 0 {
		t.Errorf("no request should be sent: %v", rec.requests)
	}
}

// searchFake answers searches with two hits and records the last query.
func searchFake(t *testing.T, status int) (*fake, *url.Values) {
	t.Helper()
	root := checkout(t)
	write(t, filepath.Join(cacheOf(root), "typesense", "api-key"), "k")
	var last url.Values
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		last = r.URL.Query()
		if status != 0 {
			w.WriteHeader(status)
			return
		}
		fmt.Fprint(w, `{"found":2,"search_time_ms":3,"facet_counts":[{"field_name":"type","counts":[{"value":"skill","count":2}]}],"hits":[
			{"document":{"id":"skill:o/r:a","type":"skill","name":"tdd","repo":"o/r","stars":12,"plugin_names":["tools"],"description":"Test first"}},
			{"document":{"id":"skill:o/r:b","type":"skill","name":"pdf","repo":"o/r","stars":0,"plugin_names":[],"description":"PDFs"}}]}`)
	}))
	t.Cleanup(srv.Close)
	f := newFake(root)
	typesenseAt(f, srv)
	return f, &last
}

func TestSearchPrintsTable(t *testing.T) {
	f, last := searchFake(t, 0)
	if err := f.run("search", "--type", "skill", "c#", "testing"); err != nil {
		t.Fatal(err)
	}
	if last.Get("q") != "c# testing" || !strings.Contains(last.Get("filter_by"), "type:=[`skill`]") || !strings.HasSuffix(last.Get("query_by"), "embedding") {
		t.Errorf("query %v", *last)
	}
	if out := f.out.String(); !strings.HasPrefix(out, "SCORE  TYPE") || !strings.Contains(out, "2 match(es) · skill 2 · 3 ms") {
		t.Errorf("output:\n%s", out)
	}
}

func TestSearchKeyword(t *testing.T) {
	f, last := searchFake(t, 0)
	f.run("search", "--keyword", "tdd")
	if strings.Contains(last.Get("query_by"), "embedding") {
		t.Errorf("query_by %q", last.Get("query_by"))
	}
}

func TestSearchJSON(t *testing.T) {
	f, _ := searchFake(t, 0)
	if err := f.run("search", "--json", "tdd"); err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(f.out.String()), "\n")
	var hit map[string]any
	if len(lines) != 2 || json.Unmarshal([]byte(lines[0]), &hit) != nil || hit["document"] == nil {
		t.Errorf("output:\n%s", f.out.String())
	}
}

func TestSearchNeedsQuery(t *testing.T) {
	f, _ := searchFake(t, 0)
	var usage *UsageError
	if err := f.run("search"); !errors.As(err, &usage) {
		t.Errorf("got %v", err)
	}
	if err := f.run("search", "--type", "skill"); !errors.As(err, &usage) {
		t.Errorf("flags only: got %v", err)
	}
}

func TestSearchFallsBackToKeywordsOverTheCatalog(t *testing.T) {
	check := func(name string, f *fake, reason string) {
		t.Helper()
		withGraphCatalog(t, filepath.Dir(f.env["IPM_HOME"]))
		f.out.Reset()
		f.errOut.Reset()
		if err := f.run("search", "--type", "skill", "test"); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if notice := f.errOut.String(); !strings.HasPrefix(notice, "! keyword search over the catalog: ") || !strings.Contains(notice, reason) || strings.Count(notice, "\n") != 1 {
			t.Errorf("%s: one notice naming %q, got %q", name, reason, notice)
		}
		if out := f.out.String(); !strings.Contains(out, "skill:o/r:p/skills/s1") || !strings.Contains(out, "1 match(es) · skill 1") {
			t.Errorf("%s: results from the catalog:\n%s", name, out)
		}
	}
	check("no server set up", newFake(checkout(t)), "run `ipm catalog serve`")
	f, _ := searchFake(t, 404)
	check("no index", f, "the search index is empty — run `ipm catalog serve`")
	srv := httptest.NewServer(http.NotFoundHandler())
	typesenseAt(f, srv)
	srv.Close()
	check("server down", f, "the search server is not running")

	root := checkout(t)
	write(t, filepath.Join(cacheOf(root), "typesense", "api-key"), "k")
	old := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
		fmt.Fprint(w, "{\"message\":\"Could not find a field named `used_by` in the schema for sorting.\"}")
	}))
	t.Cleanup(old.Close)
	f = newFake(root)
	typesenseAt(f, old)
	check("old index", f, "the search index is from an older ipm")
}

func TestSearchFallbackPagesAndIDs(t *testing.T) {
	f := newFake(checkout(t))
	withGraphCatalog(t, filepath.Dir(f.env["IPM_HOME"]))
	if err := f.run("search", "--ids", "--limit", "1", "--page", "2", "*"); err != nil {
		t.Fatal(err)
	}
	if lines := strings.Split(strings.TrimSpace(f.out.String()), "\n"); len(lines) != 1 || lines[0] == "" {
		t.Errorf("one ID from page 2:\n%s", f.out.String())
	}
	f.out.Reset()
	if err := f.run("search", "--all", "--json", "*"); err != nil {
		t.Fatal(err)
	}
	if n := strings.Count(f.out.String(), "\n"); n != 7 || !strings.Contains(f.out.String(), `"document":{`) {
		t.Errorf("every document, as the server's hits:\n%s", f.out.String())
	}
}

func TestSearchFallbackWithoutCatalog(t *testing.T) {
	f := newFake(checkout(t))
	if err := f.run("search", "x"); err == nil || !strings.Contains(err.Error(), "does not exist") {
		t.Errorf("no server and no catalog: %v", err)
	}
}

func TestSearchFlagsAnywhere(t *testing.T) {
	f, last := searchFake(t, 0)
	if err := f.run("search", "c#", "--type", "skill", "testing"); err != nil {
		t.Fatal(err)
	}
	if last.Get("q") != "c# testing" || !strings.Contains(last.Get("filter_by"), "`skill`") {
		t.Errorf("query %v", *last)
	}
}

// withGraphCatalog writes a small linked catalog: repo o/r (10★) → marketplace
// m → plugin p → skill s1, an external plugin e from x/c, and a chain
// deep enough to test tree depth.
func withGraphCatalog(t *testing.T, root string) {
	t.Helper()
	files := map[string]string{
		"repos.jsonl": `{"id":"repo:o/r","type":"repo","name":"o/r","repo":"o/r","commit":"c1c1c1c1c1c1c1c1c1c1c1c1c1c1c1c1c1c1c1c1","followed":true}` + "\n" +
			`{"id":"repo:x/c","type":"repo","name":"x/c","repo":"x/c","followed":false}` + "\n",
		"marketplaces.jsonl": `{"id":"marketplace:o/r:.","type":"marketplace","name":"m","repo":"o/r","plugins":["plugin:o/r:p","plugin:o/r#e"]}` + "\n",
		"plugins.jsonl": `{"id":"plugin:o/r#e","type":"plugin","name":"e","repo":"o/r","source_repo":"x/c","entry":{"name":"e","source":{"source":"github","repo":"x/c"}}}` + "\n" +
			`{"id":"plugin:o/r:p","type":"plugin","name":"p","repo":"o/r","commit":"c1c1c1c1c1c1c1c1c1c1c1c1c1c1c1c1c1c1c1c1","path":"p","skills":["skill:o/r:p/skills/s1"],"hooks":["hook:o/r:p/hooks/hooks.json"]}` + "\n",
		"skills.jsonl": `{"id":"skill:o/r:p/skills/s1","type":"skill","name":"s1","description":"Test first","tags":["testing"],"repo":"o/r","commit":"c1c1c1c1c1c1c1c1c1c1c1c1c1c1c1c1c1c1c1c1","path":"p/skills/s1","plugins":["plugin:o/r:p"]}` + "\n",
		"hooks.jsonl":  `{"id":"hook:o/r:p/hooks/hooks.json","type":"hook","name":"p","repo":"o/r","plugins":["plugin:o/r:p"]}` + "\n",
		"github.jsonl": `{"repo":"o/r","stars":10,"forks":2,"license":"MIT","pushed_at":"2026-10-01T00:00:00Z","topics":["t"]}` + "\n",
	}
	for _, typ := range catalog.Types {
		if _, ok := files[catalog.Files[typ]]; !ok {
			files[catalog.Files[typ]] = ""
		}
	}
	for name, body := range files {
		write(t, filepath.Join(cacheOf(root), "catalog", name), body)
	}
}

func graphFake(t *testing.T) *fake {
	t.Helper()
	root := checkout(t)
	withGraphCatalog(t, root)
	return newFake(root)
}

func TestShow(t *testing.T) {
	f := graphFake(t)
	if err := f.run("show", "skill:o/r:p/skills/s1"); err != nil {
		t.Fatal(err)
	}
	out := f.out.String()
	for _, want := range []string{"name", "s1", "type", "skill", "commit", "c1", "stars", "10", "MIT", "up:", "plugin      p", "down:"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q:\n%s", want, out)
		}
	}
}

func TestShowExternalPlugin(t *testing.T) {
	f := graphFake(t)
	f.run("show", "plugin:o/r#e")
	lines := strings.Split(strings.TrimSpace(f.out.String()), "\n")
	if lines[len(lines)-1] != "add its source: ipm marketplace add plugin:o/r#e" {
		t.Errorf("output:\n%s", f.out.String())
	}
}

func TestShowJSON(t *testing.T) {
	f := graphFake(t)
	f.run("show", "--json", "skill:o/r:p/skills/s1")
	var m map[string]any
	if err := json.Unmarshal(f.out.Bytes(), &m); err != nil || m["id"] != "skill:o/r:p/skills/s1" || m["description"] != "Test first" {
		t.Errorf("got %v %v\n%s", m, err, f.out.String())
	}
}

func TestTreeAndGraphCommands(t *testing.T) {
	f := graphFake(t)
	if err := f.run("show", "tree", "--up", "skill:o/r:p/skills/s1"); err != nil || !strings.HasPrefix(f.out.String(), "skill       s1\n└─ plugin      p") {
		t.Errorf("tree --up: %v\n%s", err, f.out.String())
	}
	f.out.Reset()
	if err := f.run("show", "graph", "--format", "dot", "plugin:o/r:p"); err != nil || !strings.HasPrefix(f.out.String(), "digraph") {
		t.Errorf("graph dot: %v\n%s", err, f.out.String())
	}
	f.out.Reset()
	if err := f.run("show", "graph", "plugin:o/r:p"); err != nil || !strings.HasPrefix(f.out.String(), "flowchart LR") {
		t.Errorf("graph default: %v\n%s", err, f.out.String())
	}
	var usage *UsageError
	if err := f.run("show", "graph", "--format", "svg", "plugin:o/r:p"); !errors.As(err, &usage) {
		t.Errorf("svg: %v", err)
	}
	if err := f.run("show", "tree"); !errors.As(err, &usage) {
		t.Errorf("no id: %v", err)
	}
}

func TestShowTreeNeedsID(t *testing.T) {
	f := graphFake(t)
	err := f.run("show", "tree")
	var usage *UsageError
	if !errors.As(err, &usage) || !strings.Contains(err.Error(), "give one artifact ID") {
		t.Errorf("show tree: %v", err)
	}
	if err := f.run("show", "tree", "--up"); !errors.As(err, &usage) || !strings.Contains(err.Error(), "give one artifact ID") {
		t.Errorf("show tree --up: %v", err)
	}
}

func TestShowStillShows(t *testing.T) {
	f := graphFake(t)
	if err := f.run("show", "skill:o/r:p/skills/s1"); err != nil || !strings.Contains(f.out.String(), "description") {
		t.Errorf("%v\n%s", err, f.out.String())
	}
}

func TestShowWithoutCatalog(t *testing.T) {
	f := newFake(checkout(t))
	for _, cmd := range [][]string{{"show"}, {"show", "tree"}, {"show", "graph"}} {
		if err := f.run(append(cmd, "skill:o/r:x")...); err == nil || !strings.Contains(err.Error(), "ipm catalog rebuild") {
			t.Errorf("%s: %v", cmd, err)
		}
	}
}

func TestTreeDefaultDepth(t *testing.T) {
	f := graphFake(t)
	f.run("show", "tree", "repo:o/r")
	// repo (0) → marketplace (1) → plugin p (2) → skill/hook (3): depth 3 shows s1
	if !strings.Contains(f.out.String(), "skill       s1") {
		t.Errorf("repo tree:\n%s", f.out.String())
	}
	f.out.Reset()
	f.run("show", "tree", "--depth", "1", "repo:o/r")
	if strings.Contains(f.out.String(), "plugin      p") {
		t.Errorf("--depth 1 shows grandchildren:\n%s", f.out.String())
	}
}

func TestServeRecreatesContainerWithStaleKey(t *testing.T) {
	f, _ := dockerFake(t, result{"true", nil})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/health" {
			fmt.Fprint(w, `{"ok":true}`)
			return
		}
		f.mu.Lock()
		recreated := callWithLocked(f, "docker rm -f ipm-typesense") != ""
		f.mu.Unlock()
		if !recreated {
			w.WriteHeader(401)
			return
		}
		fmt.Fprint(w, `{"num_documents":3}`)
	}))
	defer srv.Close()
	typesenseAt(f, srv)
	if err := f.run("catalog", "serve"); err != nil {
		t.Fatalf("%v\n%s", err, f.out.String())
	}
	if callWith(f, "docker rm -f ipm-typesense") == "" || callWith(f, "docker run") == "" {
		t.Errorf("calls %v", f.calls)
	}
	if strings.Contains(f.out.String(), "ipm catalog rebuild") {
		t.Errorf("a populated index needs no load hint:\n%s", f.out.String())
	}
}

func callWithLocked(f *fake, prefix string) string {
	for _, c := range f.calls {
		if strings.HasPrefix(c, prefix) {
			return c
		}
	}
	return ""
}

func TestSearchDoubleDashStopsFlags(t *testing.T) {
	f, last := searchFake(t, 0)
	if err := f.run("search", "--", "-x"); err != nil || last.Get("q") != "-x" {
		t.Errorf("-- -x: %v q=%q", err, last.Get("q"))
	}
	if err := f.run("search", "--type", "skill", "foo", "--", "--type"); err != nil || last.Get("q") != "foo --type" || !strings.Contains(last.Get("filter_by"), "`skill`") {
		t.Errorf("foo -- --type: %v q=%q filter=%q", err, last.Get("q"), last.Get("filter_by"))
	}
}

func TestSearchRejectsBlankQueryAndBacktickFilters(t *testing.T) {
	f, _ := searchFake(t, 0)
	var usage *UsageError
	if err := f.run("search", "   "); !errors.As(err, &usage) {
		t.Errorf("blank: %v", err)
	}
	if err := f.run("search", "--type", "sk`ill", "x"); !errors.As(err, &usage) {
		t.Errorf("backtick: %v", err)
	}
}

func TestDoctorWarnsOnEmptyIndex(t *testing.T) {
	f, root := dockerFake(t, result{"true", nil})
	write(t, filepath.Join(cacheOf(root), "typesense", "api-key"), "k")
	typesenseAt(f, healthy(t, 0))
	f.run("doctor")
	if !strings.Contains(f.out.String(), "! typesense") || !strings.Contains(f.out.String(), "the index is empty — run `ipm catalog serve`") {
		t.Errorf("doctor:\n%s", f.out.String())
	}
}

// pagedFake has found results, served page by page.
func pagedFake(t *testing.T, found int) (*fake, *[]url.Values) {
	t.Helper()
	root := checkout(t)
	write(t, filepath.Join(cacheOf(root), "typesense", "api-key"), "k")
	var seen []url.Values
	var mu sync.Mutex
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		mu.Lock()
		seen = append(seen, q)
		mu.Unlock()
		per, _ := strconv.Atoi(q.Get("per_page"))
		page, _ := strconv.Atoi(q.Get("page"))
		page = max(page, 1)
		hybrid := ""
		if strings.Contains(q.Get("query_by"), "embedding") {
			hybrid = `,"hybrid_search_info":{"rank_fusion_score":0.5}`
		}
		var hits []string
		for i := (page - 1) * per; i < min(page*per, found); i++ {
			hits = append(hits, fmt.Sprintf(`{"document":{"id":"skill:o/r:%d","type":"skill","name":"s%d","repo":"o/r","stars":0},"text_match":%d%s}`, i, i, 1000-i, hybrid))
		}
		fmt.Fprintf(w, `{"found":%d,"search_time_ms":1,"hits":[%s]}`, found, strings.Join(hits, ","))
	}))
	t.Cleanup(srv.Close)
	f := newFake(root)
	typesenseAt(f, srv)
	return f, &seen
}

func TestSearchPage(t *testing.T) {
	f, seen := pagedFake(t, 45)
	if err := f.run("search", "--page", "2", "x"); err != nil {
		t.Fatal(err)
	}
	if (*seen)[0].Get("page") != "2" || !strings.Contains(f.out.String(), "page 2 of 3") || !strings.Contains(f.out.String(), "s20") {
		t.Errorf("params %v\n%s", *seen, f.out.String())
	}
}

func TestSearchAll(t *testing.T) {
	f, seen := pagedFake(t, 300)
	if err := f.run("search", "--all", "--json", "x"); err != nil {
		t.Fatal(err)
	}
	if n := strings.Count(f.out.String(), "\n"); n != 300 || len(*seen) != 2 || (*seen)[0].Get("per_page") != "250" {
		t.Errorf("lines %d, requests %d (%v)", n, len(*seen), *seen)
	}
	var usage *UsageError
	if err := f.run("search", "--all", "--page", "2", "x"); !errors.As(err, &usage) {
		t.Errorf("--all with --page: %v", err)
	}
}

func TestSearchKeywordLaterPageScoresAgainstFirst(t *testing.T) {
	f, seen := pagedFake(t, 45)
	if err := f.run("search", "--keyword", "--page", "2", "x"); err != nil {
		t.Fatal(err)
	}
	// page 1's best text_match is 1000; page 2's first hit (i=20) has 980 → 98
	lines := strings.Split(f.out.String(), "\n")
	if len(*seen) != 2 || (*seen)[1].Get("per_page") != "1" || !strings.HasPrefix(lines[1], "98 ") {
		t.Errorf("requests %v\n%s", *seen, f.out.String())
	}
}

// withSources makes f's IPM_HOME hold synced sources: package.json, a pnpm
// lock pinning each repo to a fake commit, and node_modules/<alias> with the
// given files (rel path → body).
func withSources(t *testing.T, f *fake, repos map[string]map[string]string) {
	t.Helper()
	dir := filepath.Join(f.env["IPM_HOME"], "sources")
	var names []string
	for r := range repos {
		names = append(names, r)
	}
	sort.Strings(names)
	if _, err := sources.Add(dir, names); err != nil {
		t.Fatal(err)
	}
	var lock strings.Builder
	lock.WriteString("lockfileVersion: '9.0'\n\nimporters:\n\n  .:\n    dependencies:\n")
	for i, r := range names {
		a := sources.Alias(r)
		fmt.Fprintf(&lock, "      %s:\n        specifier: github:%s\n        version: https://codeload.github.com/%s/tar.gz/%s\n", a, r, r, strings.Repeat(string(rune('a'+i)), 40))
		for rel, body := range repos[r] {
			write(t, filepath.Join(dir, "node_modules", a, rel), body)
		}
		os.MkdirAll(filepath.Join(dir, "node_modules", a), 0o755)
	}
	write(t, filepath.Join(dir, "pnpm-lock.yaml"), lock.String())
}

func TestSourceAddListRemove(t *testing.T) {
	f := newFake(checkout(t))
	if err := f.run("marketplace", "add", "obra/superpowers", "anthropics/skills@v1"); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(f.out.String(), "ipm catalog sync") {
		t.Errorf("add output:\n%s", f.out.String())
	}
	f.out.Reset()
	f.run("marketplace", "--followed")
	if !regexpMatch(`anthropics--skills\s+anthropics/skills\s+★ —\s+v1\s+not synced`, f.out.String()) || !strings.Contains(f.out.String(), "obra/superpowers") {
		t.Errorf("list:\n%s", f.out.String())
	}
	if err := f.run("marketplace", "remove", "obra/superpowers"); err != nil {
		t.Fatal(err)
	}
	f.out.Reset()
	f.run("marketplace", "--followed")
	if strings.Contains(f.out.String(), "obra") {
		t.Errorf("after remove:\n%s", f.out.String())
	}
	var usage *UsageError
	if err := f.run("marketplace", "frob"); !errors.As(err, &usage) {
		t.Errorf("unknown verb: %v", err)
	}
}

func TestSourceListShowsCommits(t *testing.T) {
	f := newFake(checkout(t))
	withSources(t, f, map[string]map[string]string{"o/r": {"skills/a/SKILL.md": "---\nname: a\n---\n"}})
	f.run("marketplace", "--followed")
	if !strings.Contains(f.out.String(), strings.Repeat("a", 7)) {
		t.Errorf("list:\n%s", f.out.String())
	}
}

func TestSourceAddPluginID(t *testing.T) {
	f := newFake(checkout(t))
	write(t, filepath.Join(f.env["IPM_CACHE_DIR"], "catalog", "plugins.jsonl"),
		`{"id":"plugin:o/r#c","type":"plugin","name":"c","repo":"o/r","source_repo":"x/c"}`+"\n")
	if err := f.run("marketplace", "add", "plugin:o/r#c"); err != nil {
		t.Fatal(err)
	}
	got, _ := sources.Load(filepath.Join(f.env["IPM_HOME"], "sources"))
	if len(got) != 1 || got[0].Repo != "x/c" {
		t.Errorf("got %+v", got)
	}
	if err := f.run("marketplace", "add", "plugin:o/r#nope"); err == nil || !strings.Contains(err.Error(), "plugin:o/r#nope") {
		t.Errorf("unknown plugin: %v", err)
	}
}

func TestSourceImport(t *testing.T) {
	root := checkout(t)
	write(t, filepath.Join(root, "old", "manifest.toml"), "[[repo]]\nrepo = \"o/r\"\n\n[[repo]]\nrepo = \"x/y\"\nversion = \"v2\"\n")
	write(t, filepath.Join(root, "old", "catalog", "github.jsonl"), `{"repo":"o/r","stars":5}`+"\n")
	f := newFake(root)
	if err := f.run("marketplace", "import", filepath.Join(root, "old", "manifest.toml")); err != nil {
		t.Fatal(err)
	}
	got, _ := sources.Load(filepath.Join(f.env["IPM_HOME"], "sources"))
	if len(got) != 2 || got[0].Repo != "o/r" || got[1].Ref != "v2" {
		t.Errorf("got %+v", got)
	}
	if data, _ := os.ReadFile(filepath.Join(f.env["IPM_CACHE_DIR"], "catalog", "github.jsonl")); !strings.Contains(string(data), `"stars":5`) {
		t.Errorf("github.jsonl not copied: %q", data)
	}
}

func TestSyncRunsPnpmThenIndexes(t *testing.T) {
	f := newFake(checkout(t))
	f.onPath["pnpm"] = true
	f.results["pnpm --ve"] = result{"12.16.1\n", nil}
	withSources(t, f, map[string]map[string]string{"o/r": {".claude-plugin/plugin.json": `{"name":"p"}`, "skills/one/SKILL.md": "---\nname: one\n---\n"}})
	if err := f.run("catalog", "sync"); err != nil {
		t.Fatalf("%v\n%s", err, f.out.String())
	}
	home := f.env["IPM_HOME"]
	src := filepath.Join(home, "sources")
	want := "pnpm install --no-frozen-lockfile --ignore-scripts --config.ignore-pnpmfile=false --config.pnpmfile=" + filepath.Join(src, ".pnpmfile.cjs") + " --store-dir " + filepath.Join(home, "store") + " --dir " + src
	if got := callWith(f, "pnpm install"); got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
	data, err := os.ReadFile(filepath.Join(f.env["IPM_CACHE_DIR"], "catalog", "skills.jsonl"))
	if err != nil || !strings.Contains(string(data), `"skill:o/r:skills/one"`) || !strings.Contains(string(data), strings.Repeat("a", 40)) {
		t.Errorf("skills.jsonl %q %v", data, err)
	}
}

func TestSyncUpgrade(t *testing.T) {
	f := newFake(checkout(t))
	f.onPath["pnpm"] = true
	f.results["pnpm --ve"] = result{"12.16.1\n", nil}
	withSources(t, f, map[string]map[string]string{"o/r": {"skills/one/SKILL.md": "x"}})
	f.run("catalog", "sync", "--upgrade")
	if !strings.HasPrefix(callWith(f, "pnpm update"), "pnpm update --latest --ignore-scripts") {
		t.Errorf("calls %v", f.calls)
	}
}

func TestSyncPnpmFailureKeepsCatalog(t *testing.T) {
	f := newFake(checkout(t))
	f.onPath["pnpm"] = true
	f.results["pnpm --ve"] = result{"12.16.1\n", nil}
	withSources(t, f, map[string]map[string]string{"o/r": {"skills/one/SKILL.md": "x"}})
	cat := filepath.Join(f.env["IPM_CACHE_DIR"], "catalog", "skills.jsonl")
	write(t, cat, "old\n")
	f.results["pnpm inst"] = result{"ERR_PNPM_FETCH_404 nope", errors.New("exit 1")}
	var exit *ExitError
	if err := f.run("catalog", "sync"); !errors.As(err, &exit) || exit.Code != 1 {
		t.Errorf("got %v", err)
	}
	if data, _ := os.ReadFile(cat); string(data) != "old\n" || !strings.Contains(f.out.String(), "ERR_PNPM_FETCH_404") {
		t.Errorf("catalog %q, output:\n%s", data, f.out.String())
	}
}

func TestSyncNeedsPnpmAndSources(t *testing.T) {
	f := newFake(checkout(t))
	if err := f.run("catalog", "sync"); err == nil || !strings.Contains(err.Error(), "pnpm") {
		t.Errorf("no pnpm: %v", err)
	}
	f.onPath["pnpm"] = true
	f.results["pnpm --ve"] = result{"12.16.1\n", nil}
	if err := f.run("catalog", "sync"); err == nil || !strings.Contains(err.Error(), "ipm marketplace add") {
		t.Errorf("no sources: %v", err)
	}
}

func TestIndexNeedsSync(t *testing.T) {
	f := newFake(checkout(t))
	sources.Add(filepath.Join(f.env["IPM_HOME"], "sources"), []string{"o/r"})
	if err := f.run("catalog", "rebuild"); err == nil || !strings.Contains(err.Error(), "ipm catalog sync") {
		t.Errorf("got %v", err)
	}
	if _, err := os.Stat(filepath.Join(f.env["IPM_CACHE_DIR"], "catalog")); !os.IsNotExist(err) {
		t.Error("nothing should be written")
	}
}

func TestScanSources(t *testing.T) {
	f := newFake(checkout(t))
	withSources(t, f, map[string]map[string]string{"o/r": {".claude-plugin/plugin.json": "{}", "skills/one/SKILL.md": "x", "skills/two/SKILL.md": "x"}})
	if err := f.run("catalog", "scan", "--paths"); err != nil {
		t.Fatalf("%v\n%s", err, f.out.String())
	}
	if !strings.Contains(f.out.String(), "o/r") || !strings.Contains(f.out.String(), "1 (2)") || len(f.calls) != 0 {
		t.Errorf("output:\n%s\ncalls %v", f.out.String(), f.calls)
	}
	if err := f.run("catalog", "scan", "x/y"); err == nil || !strings.Contains(err.Error(), "ipm marketplace add") {
		t.Errorf("unknown: %v", err)
	}
}

func TestSyncWritesPnpmfile(t *testing.T) {
	f := newFake(checkout(t))
	f.onPath["pnpm"] = true
	f.results["pnpm --ve"] = result{"12.16.1\n", nil}
	withSources(t, f, map[string]map[string]string{"o/r": {"skills/one/SKILL.md": "x"}})
	if err := f.run("catalog", "sync"); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(f.env["IPM_HOME"], "sources", ".pnpmfile.cjs"))
	root, _ := sources.RootName(filepath.Join(f.env["IPM_HOME"], "sources"))
	for _, want := range []string{"readPackage", `"` + root + `"`, "codeload", "delegate", "/archive/"} {
		if err != nil || !strings.Contains(string(data), want) {
			t.Errorf("pnpmfile missing %q (%v):\n%s", want, err, data)
		}
	}
}

func TestSyncFallsBackToNpxForOldPnpm(t *testing.T) {
	f := newFake(checkout(t))
	f.onPath["pnpm"], f.onPath["npx"] = true, true
	f.results["pnpm --ve"] = result{"10.33.2\n", nil}
	withSources(t, f, map[string]map[string]string{"o/r": {"skills/one/SKILL.md": "x"}})
	if err := f.run("catalog", "sync"); err != nil {
		t.Fatalf("%v\n%s", err, f.out.String())
	}
	if !strings.HasPrefix(callWith(f, "npx "), "npx -y pnpm@12.16.1 install --no-frozen-lockfile --ignore-scripts") {
		t.Errorf("calls %v", f.calls)
	}
	f = newFake(checkout(t))
	f.onPath["pnpm"] = true
	f.results["pnpm --ve"] = result{"10.33.2\n", nil}
	withSources(t, f, map[string]map[string]string{"o/r": {"skills/one/SKILL.md": "x"}})
	if err := f.run("catalog", "sync"); err == nil || !strings.Contains(err.Error(), "12") {
		t.Errorf("old pnpm and no npx: %v", err)
	}
}

func TestServeRemovesLegacyContainer(t *testing.T) {
	f, _ := dockerFake(t, result{"Error: No such object", errors.New("exit 1")})
	f.results["docker ps"] = result{"aihs-typesense\n", nil}
	if err := f.run("catalog", "serve"); err != nil {
		t.Fatalf("%v\n%s", err, f.out.String())
	}
	if callWith(f, "docker rm -f aihs-typesense") == "" || callWith(f, "docker run -d --name ipm-typesense") == "" {
		t.Errorf("calls %v", f.calls)
	}
	if !strings.Contains(f.out.String(), "removing the old aihs-typesense container") || !strings.Contains(f.out.String(), "`ipm catalog sync` builds it and loads search") {
		t.Errorf("output:\n%s", f.out.String())
	}
}

func TestFindPnpmNeedsGitFetcherFix(t *testing.T) {
	f := newFake(checkout(t))
	f.onPath["pnpm"], f.onPath["npx"] = true, true
	f.results["pnpm --ve"] = result{"12.10.1\n", nil}
	pn, err := findPnpm(f.system())
	if err != nil || pn.name != "npx" || pn.String() != "npx -y pnpm@12.16.1" {
		t.Errorf("pnpm 12.10 should fall back to npx: %+v %v", pn, err)
	}
	f.onPath["npx"] = false
	if _, err := findPnpm(f.system()); err == nil || !strings.Contains(err.Error(), "12.16 or later (found 12.10.1)") {
		t.Errorf("got %v", err)
	}
	f.results["pnpm --ve"] = result{"13.0.0\n", nil}
	if pn, err := findPnpm(f.system()); err != nil || pn.name != "pnpm" {
		t.Errorf("pnpm 13 should be used: %+v %v", pn, err)
	}
}

func TestFindPnpmIgnoresWarnings(t *testing.T) {
	f := newFake(checkout(t))
	f.onPath["pnpm"], f.onPath["npx"] = true, true
	f.results["pnpm --ve"] = result{"WARN corepack is enabled\n12.16.0\n", nil}
	pn, err := findPnpm(f.system())
	if err != nil || pn.name != "pnpm" || pn.version != "12.16.0" {
		t.Errorf("got %+v %v", pn, err)
	}
	f.results["pnpm --ve"] = result{"boom", errors.New("exit 1")}
	f.onPath["npx"] = false
	if _, err := findPnpm(f.system()); err == nil || !strings.Contains(err.Error(), "boom") {
		t.Errorf("a failing pnpm --version should be reported: %v", err)
	}
}

func TestSourceImportIsRepeatable(t *testing.T) {
	root := checkout(t)
	write(t, filepath.Join(root, "old", "manifest.toml"), "[[repo]]\nrepo = \"o/r\"\n")
	f := newFake(root)
	if err := f.run("marketplace", "import", filepath.Join(root, "old", "manifest.toml")); err != nil {
		t.Fatal(err)
	}
	if err := f.run("marketplace", "import", filepath.Join(root, "old", "manifest.toml")); err != nil || !strings.Contains(f.out.String(), "already") {
		t.Errorf("second import: %v\n%s", err, f.out.String())
	}
}

// packFake is a fake whose working directory is a project root with the
// linked catalog from withGraphCatalog.
func packFake(t *testing.T) (*fake, string) {
	t.Helper()
	root := checkout(t)
	withGraphCatalog(t, root)
	f := newFake(root)
	return f, root
}

func TestPackNewAddShow(t *testing.T) {
	f, root := packFake(t)
	if err := f.run("pack", "new", "csharp-sdlc", "--description", "C# kit"); err != nil {
		t.Fatal(err)
	}
	if err := f.run("pack", "add", "csharp-sdlc", "skill:o/r:p/skills/s1", "plugin:o/r#e", "skill:o/r:p/skills/s1"); err != nil {
		t.Fatalf("%v\n%s", err, f.out.String())
	}
	packs, _ := project.LoadPacks(root)
	if len(packs) != 1 || packs[0].Description != "C# kit" || !reflect.DeepEqual(packs[0].Items, []string{"skill:o/r:p/skills/s1", "plugin:o/r#e"}) {
		t.Errorf("packs %+v", packs)
	}
	f.out.Reset()
	f.run("pack", "show", "csharp-sdlc")
	if !strings.Contains(f.out.String(), "s1") || !strings.Contains(f.out.String(), "plugin:o/r#e") {
		t.Errorf("show:\n%s", f.out.String())
	}
	f.out.Reset()
	f.run("pack", "list")
	if !regexpMatch(`csharp-sdlc\s+2\s+C# kit`, f.out.String()) {
		t.Errorf("list:\n%s", f.out.String())
	}
	if err := f.run("pack", "new", "csharp-sdlc"); err == nil {
		t.Error("an existing pack must be refused")
	}
}

func TestPackNewRefusesReservedNames(t *testing.T) {
	f, _ := packFake(t)
	for _, n := range []string{"claude-tools", "official-claude", "bad name"} {
		var usage *UsageError
		if err := f.run("pack", "new", n); !errors.As(err, &usage) {
			t.Errorf("%q: %v", n, err)
		}
	}
}

// claude plugin validate --strict wants kebab-case plugin names.
func TestPackNewRefusesNonKebabNames(t *testing.T) {
	f, root := packFake(t)
	for n, hint := range map[string]string{"my.pack": `like "my-pack"`, "My_Pack": `like "my-pack"`, "kit-": `like "kit"`} {
		var usage *UsageError
		err := f.run("pack", "new", n)
		if !errors.As(err, &usage) || !strings.Contains(err.Error(), "lowercase letters, digits and single hyphens") || !strings.Contains(err.Error(), hint) {
			t.Errorf("%q: %v", n, err)
		}
	}
	if _, err := os.Stat(filepath.Join(root, project.File)); !os.IsNotExist(err) {
		t.Error("a refused name writes nothing")
	}
}

func TestPackAddRefusesUnpickable(t *testing.T) {
	f, _ := packFake(t)
	f.run("pack", "new", "kit")
	err := f.run("pack", "add", "kit", "hook:o/r:p/hooks/hooks.json")
	if err == nil || !strings.Contains(err.Error(), "plugin:o/r:p") || !strings.Contains(err.Error(), "ipm pack add kit") {
		t.Errorf("hook: %v", err)
	}
	if err := f.run("pack", "add", "kit", "repo:o/r"); err == nil || !strings.Contains(err.Error(), "ipm show tree") {
		t.Errorf("repo: %v", err)
	}
}

func TestPackAddUnknownIDAndPack(t *testing.T) {
	f, _ := packFake(t)
	f.run("pack", "new", "kit")
	if err := f.run("pack", "add", "kit", "skill:nope"); err == nil || !strings.Contains(err.Error(), "skill:nope") {
		t.Errorf("unknown id: %v", err)
	}
	if err := f.run("pack", "add", "nokit", "skill:o/r:p/skills/s1"); err == nil || !strings.Contains(err.Error(), "ipm pack new") {
		t.Errorf("unknown pack: %v", err)
	}
}

func TestPackRemove(t *testing.T) {
	f, root := packFake(t)
	f.run("pack", "new", "kit")
	f.run("pack", "add", "kit", "skill:o/r:p/skills/s1", "plugin:o/r#e")
	if err := f.run("pack", "remove", "kit", "plugin:o/r#e"); err != nil {
		t.Fatal(err)
	}
	packs, _ := project.LoadPacks(root)
	if !reflect.DeepEqual(packs[0].Items, []string{"skill:o/r:p/skills/s1"}) {
		t.Errorf("items %v", packs[0].Items)
	}
}

func TestPackGlobalScope(t *testing.T) {
	f, root := packFake(t)
	if err := f.run("pack", "-g", "new", "mine"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(f.env["IPM_HOME"], "global", "ipm.toml")); err != nil {
		t.Errorf("global ipm.toml: %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, "ipm.toml")); !os.IsNotExist(err) {
		t.Error("-g must not write the project's ipm.toml")
	}
}

func TestPackWalksUpToProject(t *testing.T) {
	f, root := packFake(t)
	f.run("pack", "new", "kit")
	sub := filepath.Join(root, "src", "deep")
	os.MkdirAll(sub, 0o755)
	f.cwd = sub
	if err := f.run("pack", "add", "kit", "skill:o/r:p/skills/s1"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(sub, "ipm.toml")); !os.IsNotExist(err) {
		t.Error("must use the project's ipm.toml, not create one in a subfolder")
	}
}

// installSHA is the commit installFake's catalog pins o/r at.
const installSHA = "c1c1c1c1c1c1c1c1c1c1c1c1c1c1c1c1c1c1c1c1"

// pinnedRepo is where the pin store holds repo alias at commit sha.
func pinnedRepo(f *fake, alias, sha string) string {
	return filepath.Join(f.env["IPM_HOME"], "pinned", "node_modules", alias+"--"+sha[:12])
}

// installFake is a project with a pack holding a skill, an agent and an
// external plugin, pnpm 12 on PATH (doing nothing) and the picked repo
// already fetched into the pin store.
func installFake(t *testing.T) (*fake, string) {
	t.Helper()
	f, root := packFake(t)
	f.onPath["pnpm"] = true
	f.results["pnpm --ve"] = result{"12.16.1\n", nil}
	f.results["git conf"] = result{"Ada\n", nil}
	write(t, filepath.Join(cacheOf(root), "catalog", "agents.jsonl"), `{"id":"agent:o/r:p/agents/rev.md","type":"agent","name":"reviewer","repo":"o/r","commit":"c1c1c1c1c1c1c1c1c1c1c1c1c1c1c1c1c1c1c1c1","path":"p/agents/rev.md","plugins":["plugin:o/r:p"]}`+"\n")
	write(t, filepath.Join(pinnedRepo(f, "o--r", installSHA), "p", "skills", "s1", "SKILL.md"), "---\nname: s1\n---\n")
	write(t, filepath.Join(pinnedRepo(f, "o--r", installSHA), "p", "agents", "rev.md"), "---\nname: reviewer\n---\n")
	if err := f.run("pack", "new", "kit", "--description", "My kit"); err != nil {
		t.Fatal(err)
	}
	if err := f.run("pack", "add", "kit", "skill:o/r:p/skills/s1", "agent:o/r:p/agents/rev.md", "plugin:o/r#e"); err != nil {
		t.Fatal(err)
	}
	return f, root
}

func TestPackBuildBuildsPlugin(t *testing.T) {
	f, root := installFake(t)
	if err := f.run("pack", "build"); err != nil {
		t.Fatalf("%v\n%s", err, f.out.String())
	}
	ipm := filepath.Join(root, ".ipm")
	for _, rel := range []string{"plugins/kit/skills/s1/SKILL.md", "plugins/kit/agents/reviewer.md", "ipm.lock"} {
		if _, err := os.Stat(filepath.Join(ipm, rel)); err != nil {
			t.Errorf("missing %s", rel)
		}
	}
	var pj map[string]any
	data, _ := os.ReadFile(filepath.Join(ipm, "plugins", "kit", ".claude-plugin", "plugin.json"))
	json.Unmarshal(data, &pj)
	items := pj["metadata"].(map[string]any)["ipm"].(map[string]any)["items"].([]any)
	if pj["name"] != "kit" || pj["description"] != "My kit" || pj["author"].(map[string]any)["name"] != "Ada" ||
		!reflect.DeepEqual(pj["dependencies"], []any{"kit-e"}) || len(items) != 2 {
		t.Errorf("plugin.json:\n%s", data)
	}
	// The marketplace points at the files where they are, never into .ipm:
	// the pack loads nothing itself and depends on o/r's picks, pinned, and
	// on its whole plugin.
	mp, _ := os.ReadFile(filepath.Join(root, ".claude-plugin", "marketplace.json"))
	var m struct {
		Name    string           `json:"name"`
		Plugins []map[string]any `json:"plugins"`
	}
	json.Unmarshal(mp, &m)
	if m.Name != "work-ipm" || len(m.Plugins) != 3 || strings.Contains(string(mp), ".ipm") {
		t.Fatalf("marketplace.json:\n%s", mp)
	}
	kit, dep := m.Plugins[0], m.Plugins[1]
	if kit["name"] != "kit" || kit["source"] != "./.claude-plugin" || kit["strict"] != false || !reflect.DeepEqual(kit["dependencies"], []any{"kit-r", "kit-e"}) {
		t.Errorf("pack entry %v", kit)
	}
	wantSrc := map[string]any{"source": "git-subdir", "url": "o/r", "path": "p", "sha": installSHA}
	if dep["name"] != "kit-r" || !reflect.DeepEqual(dep["source"], wantSrc) || !reflect.DeepEqual(dep["skills"], []any{"./skills/s1"}) || !reflect.DeepEqual(dep["agents"], []any{"./agents/rev.md"}) {
		t.Errorf("o/r entry %v", dep)
	}
	if m.Plugins[2]["name"] != "kit-e" {
		t.Errorf("whole plugin %v", m.Plugins[2])
	}
	gi, _ := os.ReadFile(filepath.Join(ipm, ".gitignore"))
	if string(gi) != "build.stamp\nplugins/\nplugins.tmp/\n.gascity/\nmuse/\n" {
		t.Errorf(".gitignore %q", gi)
	}
	if _, err := os.Stat(filepath.Join(ipm, ".claude-plugin")); !os.IsNotExist(err) {
		t.Errorf("the marketplace is written in .ipm too: %v", err)
	}
	if !strings.Contains(f.out.String(), "plugin:o/r#e is not pinned upstream") {
		t.Errorf("want the unpinned warning:\n%s", f.out.String())
	}
	if !strings.Contains(f.out.String(), "claude plugin marketplace add "+root+"\n") || !strings.Contains(f.out.String(), "ipm install claude") {
		t.Errorf("hints:\n%s", f.out.String())
	}
}

func TestPackBuildMovesTheMarketplaceToTheRoot(t *testing.T) {
	f, root := installFake(t)
	old := filepath.Join(root, ".ipm", ".claude-plugin", "marketplace.json")
	write(t, old, "{}\n")
	if err := f.run("pack", "build"); err != nil {
		t.Fatalf("%v\n%s", err, f.out.String())
	}
	if _, err := os.Stat(filepath.Dir(old)); !os.IsNotExist(err) {
		t.Errorf("an older build's marketplace stays: %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, ".claude-plugin", "marketplace.json")); err != nil {
		t.Error(err)
	}
}

func TestPackBuildRefusesAMarketplaceNotOurs(t *testing.T) {
	f, root := installFake(t)
	mine := filepath.Join(root, ".claude-plugin", "marketplace.json")
	const theirs = `{"name":"mine","plugins":[{"name":"p","source":"./p"}]}` + "\n"
	write(t, mine, theirs)
	if err := f.run("pack", "build"); err == nil || !strings.Contains(err.Error(), mine+" exists and was not written by ipm") {
		t.Errorf("got %v", err)
	}
	if data, _ := os.ReadFile(mine); string(data) != theirs {
		t.Errorf("the file was replaced:\n%s", data)
	}
	if _, err := os.Stat(filepath.Join(root, ".ipm", "plugins")); !os.IsNotExist(err) {
		t.Errorf("a refused build wrote plugins: %v", err)
	}
}

// sameFile reports whether a and b are hard links to one file.
func sameFile(t *testing.T, a, b string) bool {
	t.Helper()
	ia, err := os.Stat(a)
	if err != nil {
		t.Fatal(err)
	}
	ib, err := os.Stat(b)
	if err != nil {
		t.Fatal(err)
	}
	return os.SameFile(ia, ib)
}

// syncedInstallFake is installFake with o/r synced as a source at the
// commit the catalog pins, and no pin store.
func syncedInstallFake(t *testing.T) (*fake, string) {
	t.Helper()
	f, root := installFake(t)
	os.RemoveAll(filepath.Join(f.env["IPM_HOME"], "pinned"))
	withSources(t, f, map[string]map[string]string{"o/r": {"p/skills/s1/SKILL.md": "---\nname: s1\n---\n", "p/agents/rev.md": "---\nname: reviewer\n---\n"}})
	for _, name := range []string{"skills.jsonl", "agents.jsonl", "plugins.jsonl", "repos.jsonl"} {
		p := filepath.Join(cacheOf(root), "catalog", name)
		data, _ := os.ReadFile(p)
		os.WriteFile(p, []byte(strings.ReplaceAll(string(data), installSHA, strings.Repeat("a", 40))), 0o644) // withSources' commit
	}
	return f, root
}

func TestPackBuildReadsSyncedSources(t *testing.T) {
	f, root := syncedInstallFake(t)
	if err := f.run("pack", "build"); err != nil {
		t.Fatalf("%v\n%s", err, f.out.String())
	}
	if c := callWith(f, "pnpm install"); c != "" {
		t.Errorf("pnpm ran: %q", c)
	}
	ipm := filepath.Join(root, ".ipm")
	for _, rel := range []string{"node_modules", "package.json", "pnpm-lock.yaml", ".pnpmfile.cjs"} {
		if _, err := os.Stat(filepath.Join(ipm, rel)); !os.IsNotExist(err) {
			t.Errorf("%s in .ipm: %v", rel, err)
		}
	}
	src := filepath.Join(f.env["IPM_HOME"], "sources", "node_modules", "o--r", "p", "agents", "rev.md")
	if !sameFile(t, src, filepath.Join(ipm, "plugins", "kit", "agents", "reviewer.md")) {
		t.Error("plugin files must be hard links to the synced source")
	}
	if _, err := os.Stat(filepath.Join(f.env["IPM_HOME"], "pinned")); !os.IsNotExist(err) {
		t.Errorf("the pin store is not needed: %v", err)
	}
}

func TestPackBuildFetchesIntoThePinStore(t *testing.T) {
	f, root := installFake(t)
	os.RemoveAll(filepath.Join(f.env["IPM_HOME"], "pinned"))
	if err := f.run("pack", "build"); err == nil {
		t.Fatal("pnpm installed nothing: want a failure")
	}
	pinned := filepath.Join(f.env["IPM_HOME"], "pinned")
	if c := callWith(f, "pnpm install"); !strings.Contains(c, "--dir "+pinned) {
		t.Errorf("pnpm call %q", c)
	}
	pkg, _ := os.ReadFile(filepath.Join(pinned, "package.json"))
	if !strings.Contains(string(pkg), `"o--r--c1c1c1c1c1c1": "github:o/r#`+installSHA+`"`) {
		t.Errorf("package.json:\n%s", pkg)
	}
	if _, err := os.Stat(filepath.Join(root, ".ipm")); !os.IsNotExist(err) {
		t.Errorf("a failed fetch writes nothing in .ipm: %v", err)
	}

	// pnpm fetched it; a second project with the same pin runs no pnpm
	write(t, filepath.Join(pinnedRepo(f, "o--r", installSHA), "p", "skills", "s1", "SKILL.md"), "---\nname: s1\n---\n")
	write(t, filepath.Join(pinnedRepo(f, "o--r", installSHA), "p", "agents", "rev.md"), "---\nname: reviewer\n---\n")
	if err := f.run("pack", "build"); err != nil {
		t.Fatalf("%v\n%s", err, f.out.String())
	}
	other := filepath.Join(filepath.Dir(root), "other")
	os.MkdirAll(other, 0o755)
	data, _ := os.ReadFile(filepath.Join(root, project.File))
	write(t, filepath.Join(other, project.File), string(data))
	f.cwd, f.calls = other, nil
	if err := f.run("pack", "build"); err != nil {
		t.Fatalf("%v\n%s", err, f.out.String())
	}
	if c := callWith(f, "pnpm install"); c != "" {
		t.Errorf("pnpm ran for a pin already fetched: %q", c)
	}
	if !sameFile(t, filepath.Join(pinnedRepo(f, "o--r", installSHA), "p", "agents", "rev.md"), filepath.Join(other, ".ipm", "plugins", "kit", "agents", "reviewer.md")) {
		t.Error("plugin files must be hard links into the pin store")
	}
}

func TestPackBuildPnpmFailureKeepsDotIPM(t *testing.T) {
	f, root := installFake(t)
	if err := f.run("pack", "build"); err != nil {
		t.Fatal(err)
	}
	ipm := filepath.Join(root, ".ipm")
	for _, rel := range []string{"package.json", "pnpm-lock.yaml", ".pnpmfile.cjs", "node_modules/o--r/x.md"} {
		write(t, filepath.Join(ipm, rel), "old")
	}
	snap := func() map[string]string {
		m := map[string]string{}
		filepath.WalkDir(ipm, func(p string, d os.DirEntry, err error) error {
			if err == nil && !d.IsDir() {
				b, _ := os.ReadFile(p)
				m[p] = string(b)
			}
			return nil
		})
		return m
	}
	before := snap()
	os.RemoveAll(filepath.Join(f.env["IPM_HOME"], "pinned"))
	f.results["pnpm inst"] = result{"ERR_PNPM_FETCH_404", errors.New("exit 1")}
	var exit *ExitError
	if err := f.run("pack", "build"); !errors.As(err, &exit) {
		t.Fatalf("got %v\n%s", err, f.out.String())
	}
	if after := snap(); !reflect.DeepEqual(before, after) {
		t.Errorf("a failed fetch changed .ipm:\nbefore %v\nafter  %v", before, after)
	}
}

func TestPackBuildRemovesOldPnpmFiles(t *testing.T) {
	f, root := installFake(t)
	ipm := filepath.Join(root, ".ipm")
	for _, rel := range []string{"package.json", "pnpm-lock.yaml", ".pnpmfile.cjs", "node_modules/o--r/x.md"} {
		write(t, filepath.Join(ipm, rel), "old")
	}
	if err := f.run("pack", "build"); err != nil {
		t.Fatalf("%v\n%s", err, f.out.String())
	}
	for _, rel := range []string{"package.json", "pnpm-lock.yaml", ".pnpmfile.cjs", "node_modules"} {
		if _, err := os.Stat(filepath.Join(ipm, rel)); !os.IsNotExist(err) {
			t.Errorf("%s left in .ipm: %v", rel, err)
		}
	}
}

func TestPackBuildWritesStamp(t *testing.T) {
	f, root := installFake(t)
	if err := f.run("pack", "build"); err != nil {
		t.Fatalf("%v\n%s", err, f.out.String())
	}
	scope, _ := currentScope(f.system(), false)
	if _, err := os.Stat(filepath.Join(root, ".ipm", "build.stamp")); err != nil {
		t.Fatal("missing build.stamp")
	}
	if !buildCurrent(f.system(), scope) {
		t.Error("a fresh build must be current")
	}
	packs, _ := project.LoadPacks(root)
	packs[0].Items = []string{"agent:o/r:p/agents/rev.md"}
	project.SavePacks(root, packs)
	if buildCurrent(f.system(), scope) {
		t.Error("editing ipm.toml items must make the build stale")
	}
}

func TestPackBuildKeepsPinsUnlessUpdate(t *testing.T) {
	f, root := installFake(t)
	f.run("pack", "build")
	ipm := filepath.Join(root, ".ipm")
	lock, _ := project.LoadLock(ipm)
	s1 := lock["skill:o/r:p/skills/s1"]
	s1.SHA = strings.Repeat("d", 40)
	lock[s1.ID] = s1
	project.SaveLock(ipm, lock)
	f.run("pack", "build")
	if l, _ := project.LoadLock(ipm); l[s1.ID].SHA != strings.Repeat("d", 40) {
		t.Errorf("install must keep the pin: %+v", l[s1.ID])
	}
	f.run("pack", "build", "--update")
	if l, _ := project.LoadLock(ipm); l[s1.ID].SHA != "c1c1c1c1c1c1c1c1c1c1c1c1c1c1c1c1c1c1c1c1" {
		t.Errorf("--update must re-pin: %+v", l[s1.ID])
	}
}

func TestPackBuildFromLockWithoutCatalog(t *testing.T) {
	f, root := installFake(t)
	f.run("pack", "build")
	os.RemoveAll(filepath.Join(cacheOf(root), "catalog"))
	os.RemoveAll(filepath.Join(root, ".ipm", "plugins"))
	if err := f.run("pack", "build"); err != nil {
		t.Fatalf("%v\n%s", err, f.out.String())
	}
	if _, err := os.Stat(filepath.Join(root, ".ipm", "plugins", "kit", "agents", "reviewer.md")); err != nil {
		t.Error("the lock alone must be enough to rebuild")
	}
}

func TestPackBuildUnknownItem(t *testing.T) {
	f, root := installFake(t)
	packs, _ := project.LoadPacks(root)
	packs[0].Items = append(packs[0].Items, "skill:gone")
	project.SavePacks(root, packs)
	if err := f.run("pack", "build"); err == nil || !strings.Contains(err.Error(), "skill:gone") {
		t.Errorf("got %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, ".ipm", "ipm.lock")); !os.IsNotExist(err) {
		t.Error("nothing should be written")
	}
}

func TestPackBuildIsDeterministic(t *testing.T) {
	f, root := installFake(t)
	f.run("pack", "build")
	snap := func() map[string]string {
		m := map[string]string{}
		filepath.WalkDir(filepath.Join(root, ".ipm"), func(p string, d os.DirEntry, err error) error {
			if err == nil && !d.IsDir() {
				b, _ := os.ReadFile(p)
				m[p] = string(b)
			}
			return nil
		})
		return m
	}
	first := snap()
	packs, _ := project.LoadPacks(root)
	project.SavePacks(root, packs)
	f.run("pack", "build")
	if !reflect.DeepEqual(first, snap()) {
		t.Error("a second build changed .ipm")
	}
	packs[0].Items = []string{"agent:o/r:p/agents/rev.md"}
	project.SavePacks(root, packs)
	f.run("pack", "build")
	if _, err := os.Stat(filepath.Join(root, ".ipm", "plugins", "kit", "skills")); !os.IsNotExist(err) {
		t.Error("a removed item's files must go")
	}
}

func TestPackBuildValidates(t *testing.T) {
	f, root := installFake(t)
	f.onPath["claude"] = true
	if err := f.run("pack", "build"); err != nil {
		t.Fatal(err)
	}
	if callWith(f, "claude plugin validate --strict "+filepath.Join(root, ".claude-plugin", "marketplace.json")) == "" {
		t.Errorf("calls %v", f.calls)
	}
	f.results["claude plug"] = result{"✘ Validation failed", errors.New("exit 1")}
	var exit *ExitError
	if err := f.run("pack", "build"); !errors.As(err, &exit) || !strings.Contains(f.out.String(), "Validation failed") {
		t.Errorf("got %v\n%s", err, f.out.String())
	}
}

func TestPackBuildGlobal(t *testing.T) {
	f, _ := installFake(t)
	f.run("pack", "-g", "new", "mine")
	f.run("pack", "-g", "add", "mine", "agent:o/r:p/agents/rev.md")
	if err := f.run("pack", "build", "-g"); err != nil {
		t.Fatalf("%v\n%s", err, f.out.String())
	}
	mp, _ := os.ReadFile(filepath.Join(f.env["IPM_HOME"], "global", ".claude-plugin", "marketplace.json"))
	if !strings.Contains(string(mp), `"ipm-global"`) {
		t.Errorf("marketplace:\n%s", mp)
	}
}

func TestPackBuildFailureKeepsPreviousBuild(t *testing.T) {
	f, root := installFake(t)
	if err := f.run("pack", "build"); err != nil {
		t.Fatal(err)
	}
	lockBefore, _ := os.ReadFile(filepath.Join(root, ".ipm", "ipm.lock"))
	os.RemoveAll(filepath.Join(pinnedRepo(f, "o--r", installSHA), "p")) // placement will fail
	packs, _ := project.LoadPacks(root)
	packs[0].Description = "changed"
	project.SavePacks(root, packs)
	if err := f.run("pack", "build"); err == nil {
		t.Fatal("want a failure")
	}
	if _, err := os.Stat(filepath.Join(root, ".ipm", "plugins", "kit", "agents", "reviewer.md")); err != nil {
		t.Error("the previous plugins must survive a failed install")
	}
	if after, _ := os.ReadFile(filepath.Join(root, ".ipm", "ipm.lock")); string(after) != string(lockBefore) {
		t.Error("the lock must only change when the build succeeds")
	}
}

func TestSearchShowsAndListsIDs(t *testing.T) {
	f, _ := searchFake(t, 0)
	if err := f.run("search", "tdd"); err != nil {
		t.Fatal(err)
	}
	if out := f.out.String(); !strings.Contains(out, "\n       skill:o/r:a\n") || !strings.Contains(out, "\n       skill:o/r:b\n") {
		t.Errorf("each hit needs its ID beneath it:\n%s", out)
	}
	f.out.Reset()
	if err := f.run("search", "tdd", "--ids"); err != nil {
		t.Fatal(err)
	}
	if f.out.String() != "skill:o/r:a\nskill:o/r:b\n" {
		t.Errorf("--ids prints only IDs, one per line:\n%q", f.out.String())
	}
	if err := f.run("search", "tdd", "--ids", "--json"); err == nil {
		t.Error("--ids and --json don't combine")
	}
}

func TestSearchUsesTheTerminalWidth(t *testing.T) {
	longest := func(out string) int {
		n := 0
		for _, l := range strings.Split(out, "\n") {
			if !strings.HasPrefix(l, " ") {
				n = max(n, utf8.RuneCountInString(l))
			}
		}
		return n
	}
	f, _ := searchFake(t, 0)
	f.width = 50
	f.run("search", "tdd")
	if n := longest(f.out.String()); n > 50 {
		t.Errorf("a 50-column terminal got a %d-column line:\n%s", n, f.out.String())
	}
	f.out.Reset()
	f.width, f.env["COLUMNS"] = 0, "60"
	f.run("search", "tdd")
	if n := longest(f.out.String()); n > 60 {
		t.Errorf("COLUMNS=60 got a %d-column line:\n%s", n, f.out.String())
	}
	f.out.Reset()
	delete(f.env, "COLUMNS")
	f.run("search", "tdd")
	if strings.Contains(f.out.String(), "…") {
		t.Errorf("piped output (no terminal, no COLUMNS) must not be cut:\n%s", f.out.String())
	}
}

func TestCobraCommandLine(t *testing.T) {
	f := newFake("")
	err := f.run("pack", "buidl")
	if err == nil || !strings.Contains(err.Error(), "did you mean build?") {
		t.Errorf("want a suggestion, got %v", err)
	}
	f.out.Reset()
	if err := f.run("help", "pack", "add"); err != nil || !strings.Contains(f.out.String(), "ipm pack add <pack> [<id>...] [--agents <folder>] [--skills <folder>]") || !strings.Contains(f.out.String(), "-g, --global") {
		t.Errorf("help pack add: %v\n%s", err, f.out.String())
	}
	f.out.Reset()
	if err := f.run("completion", "zsh"); err != nil || !strings.Contains(f.out.String(), "compdef") {
		t.Errorf("completion zsh: %v", err)
	}
	f.out.Reset()
	if err := f.run("version"); err != nil || f.out.String() != "ipm test\n" {
		t.Errorf("version: %v %q", err, f.out.String())
	}
}

func TestPackGlobalFlagEitherSide(t *testing.T) {
	f, _ := packFake(t)
	if err := f.run("pack", "-g", "new", "one"); err != nil {
		t.Fatal(err)
	}
	if err := f.run("pack", "new", "two", "--global", "--description", "Second"); err != nil {
		t.Fatal(err)
	}
	f.out.Reset()
	if err := f.run("pack", "list", "-g"); err != nil || !strings.Contains(f.out.String(), "one") || !strings.Contains(f.out.String(), "Second") {
		t.Errorf("pack list -g: %v\n%s", err, f.out.String())
	}
}

func TestCommandLineHints(t *testing.T) {
	for args, want := range map[string]string{
		"serach tdd":            "did you mean search?",
		"pack ad kit":           "did you mean add?",
		"catalog sync -upgrade": "long flags take two dashes: --upgrade",
	} {
		err := newFake("").run(strings.Fields(args)...)
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: want %q, got %v", args, want, err)
		}
	}
}

func TestPackOperationsWithoutOutput(t *testing.T) {
	f, root := packFake(t)
	scope := project.Scope{Root: root}
	sys := f.system()
	if err := createPack(scope, "kit", "My kit"); err != nil {
		t.Fatal(err)
	}
	s1 := "skill:o/r:p/skills/s1"
	p, err := addToPack(sys, scope, "kit", []string{s1})
	if err != nil || !reflect.DeepEqual(p.Items, []string{s1}) {
		t.Fatalf("add: %v %v", p.Items, err)
	}
	if p, _ = addToPack(sys, scope, "kit", []string{s1}); len(p.Items) != 1 {
		t.Errorf("a second add duplicated: %v", p.Items)
	}
	if _, err := addToPack(sys, scope, "kit", []string{"hook:o/r:p/hooks/hooks.json"}); err == nil || !strings.Contains(err.Error(), "comes only with its plugin") {
		t.Errorf("hook: %v", err)
	}
	if packs, _ := project.LoadPacks(root); !reflect.DeepEqual(packs[0].Items, []string{s1}) {
		t.Errorf("a refused add must not write: %v", packs[0].Items)
	}
	if p, err = removeFromPack(scope, "kit", []string{s1}); err != nil || len(p.Items) != 0 {
		t.Errorf("remove: %v %v", p.Items, err)
	}
	if f.out.Len() != 0 {
		t.Errorf("pack operations must not print: %q", f.out.String())
	}
}

func TestTuiSearcherFallsBack(t *testing.T) {
	f := newFake(checkout(t))
	s := newTuiSearcher(f.system(), "")
	if s.Mode() != "local" || !strings.Contains(s.Notice(), "server off") {
		t.Errorf("no server: mode %q notice %q", s.Mode(), s.Notice())
	}
	docs := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/health":
			fmt.Fprint(w, `{"ok":true}`)
		case "/collections/artifacts":
			fmt.Fprintf(w, `{"num_documents":%d}`, docs)
		}
	}))
	t.Cleanup(srv.Close)
	root := checkout(t)
	write(t, filepath.Join(cacheOf(root), "typesense", "api-key"), "k")
	f = newFake(root)
	typesenseAt(f, srv)
	s = newTuiSearcher(f.system(), "")
	if s.Mode() != "local" || s.Notice() != "search index empty — run `ipm catalog serve`" {
		t.Errorf("empty index: mode %q notice %q", s.Mode(), s.Notice())
	}
	docs = 3
	s.Recheck()
	if s.Mode() != "hybrid" || s.Notice() != "" {
		t.Errorf("ready: mode %q notice %q", s.Mode(), s.Notice())
	}
}

func TestTuiHybridSearch(t *testing.T) {
	f, last := searchFake(t, 0)
	s := &tuiSearcher{sys: f.system()}
	c, _ := tsClient(f.system())
	s.client, s.mode = c, "hybrid"
	res, err := s.Search(context.Background(), "tdd", tui.Filter{Type: "skill"})
	if err != nil || len(res.Hits) != 2 || res.Found != 2 || res.Hits[0].ID != "skill:o/r:a" || res.Hits[0].Stars != 12 {
		t.Fatalf("hits %+v %v", res, err)
	}
	if !strings.Contains(last.Get("filter_by"), "type:=[`skill`]") || last.Get("per_page") != "50" {
		t.Errorf("query %v", *last)
	}
	if _, err := s.Search(context.Background(), "", tui.Filter{Repo: "o/r"}); err != nil {
		t.Fatal(err)
	}
	if last.Get("q") != "*" || last.Get("filter_by") != "repo:=[`o/r`]" {
		t.Errorf("repo filter with no text: q %q filter_by %q", last.Get("q"), last.Get("filter_by"))
	}
}

func TestTuiLocalSearch(t *testing.T) {
	root := checkout(t)
	withGraphCatalog(t, root)
	s := newTuiSearcher(newFake(root).system(), filepath.Join(cacheOf(root), "catalog"))
	res, err := s.Search(context.Background(), "test", tui.Filter{Repo: "O/R"})
	if err != nil || res.Found != 1 || res.Hits[0].ID != "skill:o/r:p/skills/s1" || res.Hits[0].Stars != 10 ||
		!reflect.DeepEqual(res.Hits[0].Plugins, []string{"p"}) || res.Hits[0].Score != "100" {
		t.Errorf("keyword search over the catalog, with stars and plugins: %+v %v", res, err)
	}
	if res, _ := s.Search(context.Background(), "", tui.Filter{Type: "hook"}); res.Found != 1 {
		t.Errorf("a blank query is every document the filters keep, as on the server: %+v", res)
	}
}

func TestTuiPacks(t *testing.T) {
	f, root := packFake(t)
	p := tuiPacks{sys: f.system(), scope: project.Scope{Root: root}}
	if p.Scope() != "project "+root {
		t.Errorf("scope %q", p.Scope())
	}
	if err := p.Create("kit", "My kit"); err != nil {
		t.Fatal(err)
	}
	if err := p.Add("kit", "skill:o/r:p/skills/s1"); err != nil {
		t.Fatal(err)
	}
	if err := p.Add("kit", "hook:o/r:p/hooks/hooks.json"); err == nil || !strings.Contains(err.Error(), "comes only with its plugin") {
		t.Errorf("hook: %v", err)
	}
	packs, err := p.List(false)
	if err != nil || len(packs) != 1 || packs[0].Description != "My kit" || !reflect.DeepEqual(packs[0].Items, []string{"skill:o/r:p/skills/s1"}) {
		t.Errorf("list %+v %v", packs, err)
	}
	if err := p.Remove("kit", "skill:o/r:p/skills/s1"); err != nil {
		t.Fatal(err)
	}
	if (tuiPacks{global: true}).Scope() != "global" {
		t.Error("global scope")
	}
}

func TestTuiBuilderStreams(t *testing.T) {
	f, _ := installFake(t)
	var out bytes.Buffer
	if err := (tuiBuilder{sys: f.system()}).Build(context.Background(), &out); err != nil {
		t.Fatalf("%v\n%s", err, out.String())
	}
	if !strings.Contains(out.String(), "✓ kit:") || strings.Contains(f.out.String(), "✓ kit:") {
		t.Errorf("install output must go to the writer, not stdout:\n%s", out.String())
	}
}

func TestTuiNeedsTerminal(t *testing.T) {
	f := newFake(checkout(t))
	if err := f.run("tui"); err == nil || err.Error() != "ipm tui needs a terminal" {
		t.Errorf("no terminal: %v", err)
	}
	f.width = 120
	if err := f.run("tui"); err == nil || err.Error() != "no catalog — run `ipm catalog sync`" {
		t.Errorf("no catalog: %v", err)
	}
}

func TestTuiSearcherNoCollectionIsEmptyIndex(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/health" {
			fmt.Fprint(w, `{"ok":true}`)
			return
		}
		w.WriteHeader(http.StatusNotFound)
		fmt.Fprint(w, `{"message":"Not Found"}`)
	}))
	t.Cleanup(srv.Close)
	root := checkout(t)
	write(t, filepath.Join(cacheOf(root), "typesense", "api-key"), "k")
	f := newFake(root)
	typesenseAt(f, srv)
	if s := newTuiSearcher(f.system(), ""); s.Notice() != noticeIndexEmpty {
		t.Errorf("server up, no collection: notice %q", s.Notice())
	}
}

func TestTuiSearcherConcurrentFirstSearches(t *testing.T) {
	root := checkout(t)
	withGraphCatalog(t, root)
	dir := filepath.Join(cacheOf(root), "catalog")
	docs, _ := search.Documents(dir)
	want := len(docs)
	s := newTuiSearcher(newFake(root).system(), dir)
	var wg sync.WaitGroup
	for range 8 {
		wg.Add(2)
		go func() { defer wg.Done(); s.Search(context.Background(), "s1", tui.Filter{}) }()
		go func() { defer wg.Done(); s.Recheck() }()
	}
	wg.Wait()
	if len(s.docs) != want {
		t.Errorf("documents loaded %d times over: %d, want %d", len(s.docs)/max(1, want), len(s.docs), want)
	}
}

// claudeFake is installFake with claude on PATH and empty claude listings;
// it builds the project first so .ipm/ exists.
func claudeFake(t *testing.T) (*fake, string) {
	t.Helper()
	f, root := installFake(t)
	f.onPath["claude"] = true
	f.full = map[string]result{
		"claude plugin marketplace list --json": {"[]", nil},
		"claude plugin list --json":             {"[]", nil},
	}
	if err := f.run("pack", "build"); err != nil {
		t.Fatalf("%v\n%s", err, f.out.String())
	}
	f.calls, f.dirs = nil, nil
	f.out.Reset()
	return f, root
}

// claudeFixture is a captured claude --json listing with its paths filled in.
func claudeFixture(t *testing.T, name, root string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return strings.NewReplacer("{{ROOT}}", root, "{{CONFIG}}", "/cfg").Replace(string(data))
}

func cmdLines(cmds []claudeCmd) []string {
	var out []string
	for _, c := range cmds {
		out = append(out, c.Dir+" | "+c.String())
	}
	return out
}

func TestPlanDeployFirstTime(t *testing.T) {
	f, root := claudeFake(t)
	cmds, err := planDeploy(f.system(), root, "work-ipm", "kit", claudeTarget{Scope: "project", Path: root})
	want := []string{
		root + " | claude plugin marketplace add " + root + " --scope project",
		root + " | claude plugin install kit@work-ipm --scope project",
	}
	if err != nil || !reflect.DeepEqual(cmdLines(cmds), want) {
		t.Errorf("got %v %v\nwant %v", cmdLines(cmds), err, want)
	}
}

func TestPlanDeployAgain(t *testing.T) {
	f, root := claudeFake(t)
	// The marketplace as claude lists it once added from the root.
	f.full["claude plugin marketplace list --json"] = result{strings.ReplaceAll(claudeFixture(t, "claude-marketplace-list.json", root), "/.ipm", ""), nil}
	f.full["claude plugin list --json"] = result{claudeFixture(t, "claude-plugin-list.json", root), nil}
	cmds, err := planDeploy(f.system(), root, "work-ipm", "kit", claudeTarget{Scope: "project", Path: root})
	want := []string{
		root + " | claude plugin marketplace add " + root + " --scope project",
		root + " | claude plugin marketplace update work-ipm",
		root + " | claude plugin update kit@work-ipm --scope project",
	}
	if err != nil || !reflect.DeepEqual(cmdLines(cmds), want) {
		t.Errorf("got %v %v\nwant %v", cmdLines(cmds), err, want)
	}
}

func TestPlanDeployUserScope(t *testing.T) {
	f, root := claudeFake(t)
	// The fixture's marketplace was added from root/.ipm, where builds
	// wrote it before it moved to the root: adding the root repoints it.
	f.full["claude plugin marketplace list --json"] = result{claudeFixture(t, "claude-marketplace-list.json", root), nil}
	f.full["claude plugin list --json"] = result{claudeFixture(t, "claude-plugin-list.json", root), nil}
	cmds, err := planDeploy(f.system(), root, "work-ipm", "kit", claudeTarget{Scope: "user"})
	want := []string{
		root + " | claude plugin marketplace add " + root + " --scope user",
		root + " | claude plugin marketplace update work-ipm",
		root + " | claude plugin install kit@work-ipm --scope user", // installed only at project scope
	}
	if err != nil || !reflect.DeepEqual(cmdLines(cmds), want) {
		t.Errorf("got %v %v\nwant %v", cmdLines(cmds), err, want)
	}
}

func TestPlanDeployUnreadableClaudeJSON(t *testing.T) {
	f, root := claudeFake(t)
	f.full["claude plugin list --json"] = result{"not json", nil}
	_, err := planDeploy(f.system(), root, "work-ipm", "kit", claudeTarget{Scope: "project", Path: root})
	if err == nil || !strings.Contains(err.Error(), "claude plugin list --json") {
		t.Errorf("got %v", err)
	}
}

func TestClaudeTargetPathExpanded(t *testing.T) {
	home := t.TempDir()
	os.MkdirAll(filepath.Join(home, "work"), 0o755)
	os.WriteFile(filepath.Join(home, "file"), []byte("x"), 0o644)
	got, err := cleanTarget(claudeTarget{Scope: "project", Path: "~/work/"}, "/elsewhere", home)
	if err != nil || got.Path != filepath.Join(home, "work") {
		t.Errorf("~ expansion: %+v %v", got, err)
	}
	if got, err := cleanTarget(claudeTarget{Scope: "local", Path: "work"}, home, home); err != nil || got.Path != filepath.Join(home, "work") {
		t.Errorf("relative path: %+v %v", got, err)
	}
	for _, bad := range []claudeTarget{{Scope: "project", Path: "~/file"}, {Scope: "project", Path: "~/missing"}, {Scope: "team"}, {Scope: "project"}} {
		if _, err := cleanTarget(bad, home, home); err == nil {
			t.Errorf("%+v accepted", bad)
		}
	}
	if got, err := cleanTarget(claudeTarget{Scope: "user", Path: "~/work"}, home, home); err != nil || got.Path != "" {
		t.Errorf("user scope keeps no path: %+v %v", got, err)
	}
}

func TestInstallClaudeBuildsWhenStale(t *testing.T) {
	f, root := claudeFake(t)
	os.Remove(filepath.Join(root, ".ipm", project.StampFile))
	if err := f.run("install", "claude", "kit"); err != nil {
		t.Fatalf("%v\n%s", err, f.out.String())
	}
	var order []string
	for _, c := range f.calls {
		switch {
		case c == "git config user.name", strings.HasPrefix(c, "claude plugin marketplace add"), strings.HasPrefix(c, "claude plugin install"):
			order = append(order, strings.Join(strings.Fields(c)[:3], " "))
		}
	}
	if strings.Join(order, ";") != "git config user.name;claude plugin marketplace;claude plugin install" {
		t.Errorf("order %v", order)
	}
	out := f.out.String()
	if !strings.Contains(out, "$ claude plugin install kit@work-ipm --scope project") || !strings.Contains(out, "✓ installed kit (project "+root+")") {
		t.Errorf("output:\n%s", out)
	}
}

func TestInstallClaudeStopsOnFailure(t *testing.T) {
	f, root := claudeFake(t)
	f.full["claude plugin install kit@work-ipm --scope project"] = result{"boom", errors.New("exit status 1")}
	err := f.run("install", "claude", "kit", "--path", root)
	if err == nil || !strings.Contains(err.Error(), "claude plugin install kit@work-ipm") || strings.Contains(f.out.String(), "✓ installed") {
		t.Errorf("err %v\n%s", err, f.out.String())
	}
}

func TestInstallClaudeNeedsClaude(t *testing.T) {
	f, _ := claudeFake(t)
	f.onPath["claude"] = false
	if err := f.run("install", "claude", "kit"); err == nil || !strings.Contains(err.Error(), "claude") {
		t.Errorf("got %v", err)
	}
}

func TestInstallClaudePackRequired(t *testing.T) {
	f, _ := claudeFake(t)
	f.run("pack", "new", "second")
	var usage *UsageError
	if err := f.run("install", "claude"); !errors.As(err, &usage) || !strings.Contains(err.Error(), "name a pack") {
		t.Errorf("got %v", err)
	}
}

func TestTuiCatalogNode(t *testing.T) {
	root := checkout(t)
	withGraphCatalog(t, root)
	g, err := catgraph.Load(filepath.Join(cacheOf(root), "catalog"))
	if err != nil {
		t.Fatal(err)
	}
	n, err := tuiCatalog{g}.Node("skill:o/r:p/skills/s1")
	if err != nil || n.Name != "s1" || n.Description != "Test first" {
		t.Fatalf("%+v %v", n, err)
	}
	var parents []string
	for _, p := range n.Parents {
		parents = append(parents, p.ID+"="+p.Type)
	}
	if !slices.Contains(parents, "plugin:o/r:p=plugin") {
		t.Errorf("parents %v", parents)
	}
	if _, err := (tuiCatalog{g}).Node("skill:gone"); err == nil {
		t.Error("an unknown ID is an error")
	}
}

func TestTuiInstallerPlan(t *testing.T) {
	f, root := installFake(t) // not built yet: the plan must not need .ipm/
	f.onPath["claude"] = true
	f.full = map[string]result{
		"claude plugin marketplace list --json": {"[]", nil},
		"claude plugin list --json":             {"[]", nil},
	}
	d := tuiInstaller{sys: f.system(), scope: project.Scope{Root: root}}
	if got := d.Default("kit", "claude"); got.Scope != "project" || got.Path != root {
		t.Errorf("default %+v", got)
	}
	cleaned, plan, err := d.Plan("kit", tui.Target{Kind: "claude", Scope: "project", Path: root + "/"})
	if cleaned.Path != root {
		t.Errorf("Plan should return the cleaned target: %+v", cleaned)
	}
	want := []string{"ipm pack build", "claude plugin marketplace add " + root + " --scope project", "claude plugin install kit@work-ipm --scope project"}
	if err != nil || !reflect.DeepEqual(plan, want) {
		t.Errorf("plan %v %v\nwant %v", plan, err, want)
	}
	f.onPath["claude"] = false
	if _, _, err := d.Plan("kit", tui.Target{Kind: "claude", Scope: "user"}); err == nil || !strings.Contains(err.Error(), "claude") {
		t.Errorf("no claude: %v", err)
	}
}

func TestInstallClaudeOutputSaysEachThingOnce(t *testing.T) {
	f, root := claudeFake(t)
	var out bytes.Buffer
	if err := (tuiInstaller{sys: f.system(), scope: project.Scope{Root: root}}).Install(context.Background(), "kit", tui.Target{Kind: "claude", Scope: "project", Path: root}, &out); err != nil {
		t.Fatalf("%v\n%s", err, out.String())
	}
	if strings.Contains(out.String(), "✓ installed") || strings.Contains(out.String(), "Install in Claude Code") {
		t.Errorf("the TUI shows its own result, and install claude installs it itself:\n%s", out.String())
	}
	f.out.Reset()
	if err := f.run("install", "claude", "kit"); err != nil {
		t.Fatal(err)
	}
	if n := strings.Count(f.out.String(), "✓ installed kit"); n != 1 || strings.Contains(f.out.String(), "Install in Claude Code") {
		t.Errorf("ipm install claude prints its result once (%d) and no install hints:\n%s", n, f.out.String())
	}
}

func TestPlanDeployRefusesOtherProjectsMarketplace(t *testing.T) {
	f, root := claudeFake(t)
	other := filepath.Join(t.TempDir(), "work")
	f.full["claude plugin marketplace list --json"] = result{claudeFixture(t, "claude-marketplace-list.json", other), nil}
	_, err := planDeploy(f.system(), root, "work-ipm", "kit", claudeTarget{Scope: "project", Path: root})
	if err == nil || !strings.Contains(err.Error(), "work-ipm") || !strings.Contains(err.Error(), other) {
		t.Errorf("a same-named marketplace from another folder must stop the install: %v", err)
	}
}

func TestTuiInstallerPlanGlobal(t *testing.T) {
	f, _ := installFake(t)
	f.onPath["claude"] = true
	f.full = map[string]result{
		"claude plugin marketplace list --json": {"[]", nil},
		"claude plugin list --json":             {"[]", nil},
	}
	home := filepath.Join(t.TempDir(), "home")
	os.MkdirAll(filepath.Join(home, "global"), 0o755)
	d := tuiInstaller{sys: f.system(), scope: project.Scope{Root: filepath.Join(home, "global"), Global: true}}
	_, plan, err := d.Plan("kit", tui.Target{Kind: "claude", Scope: "user"})
	if err != nil || len(plan) == 0 || plan[0] != "ipm pack build -g" {
		t.Errorf("plan %v %v", plan, err)
	}
}

func TestShowUsedBy(t *testing.T) {
	root := checkout(t)
	withGraphCatalog(t, root)
	f := newFake(root)
	if err := f.run("show", "repo:x/c"); err != nil {
		t.Fatal(err)
	}
	// x/c is only a placeholder (not a source), so nothing references it.
	if strings.Contains(f.out.String(), "used by:") {
		t.Errorf("a repo that isn't a source has no used-by:\n%s", f.out.String())
	}
}

func TestTuiCatalogNodeReferences(t *testing.T) {
	root := checkout(t)
	withGraphCatalog(t, root)
	g, err := catgraph.Load(filepath.Join(cacheOf(root), "catalog"))
	if err != nil {
		t.Fatal(err)
	}
	c := tuiCatalog{g}
	e, _ := c.Node("plugin:o/r#e")
	if e.External != nil || e.Unresolved != "x/c" {
		t.Errorf("x/c isn't a source: External %+v Unresolved %q", e.External, e.Unresolved)
	}
	m, _ := c.Node("marketplace:o/r:.")
	var ext bool
	for _, ch := range m.Children {
		if ch.ID == "plugin:o/r#e" {
			ext = ch.External
		}
	}
	if !ext {
		t.Error("the marketplace's child ref should be marked external")
	}
	x, _ := c.Node("repo:x/c")
	if len(x.UsedBy) != 0 || x.UsedByRepos != 0 || len(x.Parents) != 0 {
		t.Errorf("repo:x/c %+v", x)
	}
}

func TestShowUsedByCountsAnythingInARepo(t *testing.T) {
	root := checkout(t)
	dir := filepath.Join(cacheOf(root), "catalog")
	files := map[string]string{
		"repos.jsonl": `{"id":"repo:a/m","type":"repo","name":"a/m","repo":"a/m"}` + "\n" + `{"id":"repo:b/s","type":"repo","name":"b/s","repo":"b/s"}` + "\n",
		"plugins.jsonl": `{"id":"plugin:a/m#cf","type":"plugin","name":"cf","repo":"a/m","source_repo":"b/s","entry":{"name":"cf","source":{"source":"url","url":"u"}}}` + "\n" +
			`{"id":"plugin:b/s:.","type":"plugin","name":"skills","repo":"b/s","path":"."}` + "\n",
	}
	for _, typ := range catalog.Types {
		body := files[catalog.Files[typ]]
		write(t, filepath.Join(dir, catalog.Files[typ]), body)
	}
	f := newFake(root)
	if err := f.run("show", "repo:b/s"); err != nil {
		t.Fatal(err)
	}
	if out := f.out.String(); !strings.Contains(out, "used by:") || !strings.Contains(out[strings.Index(out, "used by:"):], "plugin:a/m#cf") {
		t.Errorf("a repo's used-by includes references to its plugins:\n%s", out)
	}
}

func TestShowSourceHintOnlyWhenUnresolved(t *testing.T) {
	root := checkout(t)
	dir := filepath.Join(cacheOf(root), "catalog")
	files := map[string]string{
		"repos.jsonl": `{"id":"repo:a/m","type":"repo","name":"a/m","repo":"a/m","followed":true}` + "\n" +
			`{"id":"repo:b/s","type":"repo","name":"b/s","repo":"b/s","followed":true}` + "\n" +
			`{"id":"repo:c/x","type":"repo","name":"c/x","repo":"c/x","followed":false}` + "\n",
		"plugins.jsonl": `{"id":"plugin:a/m#cf","type":"plugin","name":"cf","repo":"a/m","source_repo":"b/s","entry":{"name":"cf","source":{"source":"url","url":"u"}}}` + "\n" +
			`{"id":"plugin:a/m#other","type":"plugin","name":"other","repo":"a/m","source_repo":"c/x","entry":{"name":"other","source":{"source":"url","url":"u"}}}` + "\n" +
			`{"id":"plugin:b/s:.","type":"plugin","name":"cf","repo":"b/s","path":"."}` + "\n",
	}
	for _, typ := range catalog.Types {
		write(t, filepath.Join(dir, catalog.Files[typ]), files[catalog.Files[typ]])
	}
	f := newFake(root)
	f.run("show", "plugin:a/m#cf")
	if strings.Contains(f.out.String(), "ipm marketplace add") {
		t.Errorf("b/s is already a source:\n%s", f.out.String())
	}
	f.out.Reset()
	f.run("show", "plugin:a/m#other")
	if !strings.Contains(f.out.String(), "ipm marketplace add plugin:a/m#other") {
		t.Errorf("c/x isn't a source:\n%s", f.out.String())
	}
}

// upServer is a Typesense stand-in that is healthy and records imports.
func upServer(t *testing.T, f *fake, rec *tsRecorder) {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/health" {
			fmt.Fprint(w, `{"ok":true}`)
			return
		}
		rec.ServeHTTP(w, r)
	}))
	t.Cleanup(srv.Close)
	typesenseAt(f, srv)
}

func syncFake(t *testing.T) *fake {
	t.Helper()
	f := newFake(checkout(t))
	f.onPath["pnpm"] = true
	f.results["pnpm --ve"] = result{"12.16.1\n", nil}
	withSources(t, f, map[string]map[string]string{"o/r": {"skills/one/SKILL.md": "---\nname: one\n---\n"}})
	return f
}

func TestCatalogSyncLoadsWhenServerUp(t *testing.T) {
	f := syncFake(t)
	f.onPath["docker"] = true
	f.results["docker info"] = result{"ok", nil}
	write(t, filepath.Join(f.env["IPM_CACHE_DIR"], "typesense", "api-key"), "k")
	rec := &tsRecorder{}
	upServer(t, f, rec)
	if err := f.run("catalog", "sync"); err != nil {
		t.Fatalf("%v\n%s", err, f.out.String())
	}
	if callWith(f, "pnpm install") == "" {
		t.Errorf("pnpm not called: %v", f.calls)
	}
	if data, _ := os.ReadFile(filepath.Join(f.env["IPM_CACHE_DIR"], "catalog", "skills.jsonl")); !strings.Contains(string(data), "skill:o/r:skills/one") {
		t.Errorf("catalog %q", data)
	}
	if !slices.Contains(rec.requests, "POST /collections/artifacts/documents/import") || len(rec.batches) == 0 {
		t.Errorf("documents not imported: %v", rec.requests)
	}
}

func TestCatalogSyncWithoutDocker(t *testing.T) {
	f := syncFake(t)
	if err := f.run("catalog", "sync"); err != nil {
		t.Fatalf("%v\n%s", err, f.out.String())
	}
	if !strings.Contains(f.out.String(), "- search not loaded: run `ipm catalog serve`, which loads it") {
		t.Errorf("want the serve hint:\n%s", f.out.String())
	}
}

func TestCatalogRebuild(t *testing.T) {
	f := syncFake(t)
	if err := f.run("catalog", "rebuild"); err != nil {
		t.Fatalf("%v\n%s", err, f.out.String())
	}
	if !strings.Contains(f.out.String(), "catalog: ") || !strings.Contains(f.out.String(), "ipm catalog serve") {
		t.Errorf("without a server:\n%s", f.out.String())
	}
	g := syncFake(t)
	g.onPath["docker"] = true
	g.results["docker info"] = result{"ok", nil}
	write(t, filepath.Join(g.env["IPM_CACHE_DIR"], "typesense", "api-key"), "k")
	rec := &tsRecorder{}
	upServer(t, g, rec)
	if err := g.run("catalog", "rebuild"); err != nil {
		t.Fatalf("%v\n%s", err, g.out.String())
	}
	if len(rec.batches) == 0 || strings.Contains(g.out.String(), "search not loaded") {
		t.Errorf("want index then load:\n%s", g.out.String())
	}
}

func TestCatalogSummary(t *testing.T) {
	f := syncFake(t)
	if _, err := sources.Add(filepath.Join(f.env["IPM_HOME"], "sources"), []string{"x/y"}); err != nil {
		t.Fatal(err)
	}
	cat := filepath.Join(f.env["IPM_CACHE_DIR"], "catalog")
	write(t, filepath.Join(cat, catalog.Files[catalog.TypeSkill]), "{}\n{}\n{}\n")
	write(t, filepath.Join(cat, catalog.Files[catalog.TypeAgent]), "{}\n")
	write(t, filepath.Join(cat, catalog.Files[catalog.TypeRepo]), "")
	if err := f.run("catalog"); err != nil {
		t.Fatalf("%v\n%s", err, f.out.String())
	}
	out := f.out.String()
	for _, want := range []string{`(?m)^sources\s+2 followed, 1 synced$`, `(?m)^items\s+skill 3 · agent 1$`, `(?m)^last index\s+\d{4}-\d\d-\d\d`, `(?m)^search\s+\S`} {
		if !regexpMatch(want, out) {
			t.Errorf("missing %q in:\n%s", want, out)
		}
	}
	// A fresh home has never been indexed.
	g := newFake(checkout(t))
	if err := g.run("catalog"); err != nil || !strings.Contains(g.out.String(), "never — run `ipm catalog sync`") {
		t.Errorf("%v\n%s", err, g.out.String())
	}
}

func TestCatalogUnknownWord(t *testing.T) {
	var usage *UsageError
	err := newFake(checkout(t)).run("catalog", "bogus")
	if !errors.As(err, &usage) || !strings.Contains(err.Error(), "sync, rebuild, serve, scan, search") {
		t.Errorf("got %v", err)
	}
}

func TestTopLevelSearchMatchesCatalogSearch(t *testing.T) {
	run := func(args ...string) string {
		f, _ := searchFake(t, 0)
		if err := f.run(args...); err != nil {
			t.Fatal(err)
		}
		return f.out.String()
	}
	a, b := run("search", "x"), run("catalog", "search", "x")
	if a == "" || a != b {
		t.Errorf("top level:\n%s\ncatalog:\n%s", a, b)
	}
}

func TestRootHelpGroups(t *testing.T) {
	f := newFake("")
	if err := f.run("-h"); err != nil {
		t.Fatal(err)
	}
	out := f.out.String()
	titles := []string{
		"Workflow: onboard → marketplace → catalog → search → pack → install",
		"Getting started:",
		"Marketplace — curated repos you can follow:",
		"Catalog — the repos you follow, fetched and searchable:",
		"Packs — your picks, built and installed:",
		"Tools:",
	}
	at := -1
	for _, title := range titles {
		i := strings.Index(out, title)
		if i < 0 || i < at {
			t.Fatalf("%q missing or out of order:\n%s", title, out)
		}
		at = i
	}
	section := func(from, to string) string {
		a := strings.Index(out, from)
		b := len(out)
		if to != "" {
			b = strings.Index(out, to)
		}
		return out[a:b]
	}
	for _, c := range []struct {
		from, to string
		names    []string
	}{
		{titles[1], titles[2], []string{"onboard"}},
		{titles[2], titles[3], []string{"marketplace"}},
		{titles[3], titles[4], []string{"catalog", "search", "show"}},
		{titles[4], titles[5], []string{"pack", "install"}},
		{titles[5], "", []string{"tui", "doctor", "uninstall", "version", "completion", "help"}},
	} {
		sec := section(c.from, c.to)
		last := -1
		for _, n := range c.names {
			i := strings.Index(sec, "\n  "+n+" ")
			if i < 0 {
				t.Errorf("%q lacks %s:\n%s", c.from, n, sec)
			} else if i < last {
				t.Errorf("%q lists %s out of order:\n%s", c.from, n, sec)
			}
			last = i
		}
	}
	for _, gone := range []string{"source", "stats", "sync", "index", "load", "serve", "scan", "tree", "graph", "deploy"} {
		if strings.Contains(out, "\n  "+gone+" ") {
			t.Errorf("help lists removed %s:\n%s", gone, out)
		}
	}
}

func TestRenamedCommands(t *testing.T) {
	for _, c := range []struct {
		args []string
		want string
	}{
		{[]string{"deploy", "--scope", "user", "kit"}, "ipm deploy was renamed: use ipm install claude"},
		{[]string{"source", "list"}, "use ipm marketplace"},
		{[]string{"stats"}, "ipm marketplace stats"},
		{[]string{"sync", "--upgrade"}, "ipm catalog sync"},
		{[]string{"index"}, "ipm catalog rebuild"},
		{[]string{"load"}, "ipm catalog rebuild"},
		{[]string{"serve"}, "ipm catalog serve"},
		{[]string{"scan"}, "ipm catalog scan"},
		{[]string{"tree", "x"}, "ipm show tree"},
		{[]string{"graph", "x"}, "ipm show graph"},
	} {
		f := newFake("")
		err := f.run(c.args...)
		var usage *UsageError
		if !errors.As(err, &usage) || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%v: err = %v, want a usage error with %q", c.args, err, c.want)
		}
	}
}

func TestPackNewDefaultsTheDescription(t *testing.T) {
	f, root := packFake(t)
	if err := f.run("pack", "new", "kit"); err != nil {
		t.Fatal(err)
	}
	if packs, _ := project.LoadPacks(root); len(packs) != 1 || packs[0].Description != "ipm pack kit" {
		t.Errorf("packs %+v", packs)
	}
}

func TestPackBuildDefaultsAnEmptyDescription(t *testing.T) {
	f, root := installFake(t)
	packs, _ := project.LoadPacks(root)
	packs[0].Description = ""
	project.SavePacks(root, packs)
	if err := f.run("pack", "build"); err != nil {
		t.Fatalf("%v\n%s", err, f.out.String())
	}
	pj, _ := os.ReadFile(filepath.Join(root, ".ipm", "plugins", "kit", ".claude-plugin", "plugin.json"))
	mp, _ := os.ReadFile(filepath.Join(root, ".claude-plugin", "marketplace.json"))
	if !strings.Contains(string(pj), `"description": "ipm pack kit"`) || !strings.Contains(string(mp), `"description": "ipm pack kit"`) {
		t.Errorf("plugin.json:\n%s\nmarketplace.json:\n%s", pj, mp)
	}
}

// localPack writes a pack folder with one Gas City agent and one skill under
// root/packs/kit.
func localPack(t *testing.T, root string) {
	t.Helper()
	write(t, filepath.Join(root, "packs/kit/agents/architect/agent.toml"), "description = \"plans\"\n")
	write(t, filepath.Join(root, "packs/kit/agents/architect/prompt.template.md"), "You plan.\n")
	write(t, filepath.Join(root, "packs/kit/skills/alpha/SKILL.md"), "---\nname: alpha\ndescription: a\n---\nA.\n")
}

func TestPackNewSourceFolderTakesLocalAgentsAndSkills(t *testing.T) {
	f, root := packFake(t)
	localPack(t, root)
	if err := f.run("pack", "new", "kit", "--source-folder", "packs/kit"); err != nil {
		t.Fatalf("%v\n%s", err, f.out.String())
	}
	packs, _ := project.LoadPacks(root)
	if len(packs) != 1 || !reflect.DeepEqual(packs[0].Agents, []string{"packs/kit/agents"}) || !reflect.DeepEqual(packs[0].Skills, []string{"packs/kit/skills"}) {
		t.Fatalf("packs %+v", packs)
	}
	if !strings.Contains(f.out.String(), "1 agent(s) and 1 skill(s) from 2 local folder(s)") {
		t.Errorf("out:\n%s", f.out.String())
	}
	f.out.Reset()
	f.run("pack", "show", "kit")
	for _, want := range []string{"agent:local:packs/kit/agents/architect", "skill:local:packs/kit/skills/alpha", "local skills: packs/kit/skills"} {
		if !strings.Contains(f.out.String(), want) {
			t.Errorf("show lacks %q:\n%s", want, f.out.String())
		}
	}
	f.out.Reset()
	f.run("pack", "list")
	if !regexpMatch(`kit\s+2\s`, f.out.String()) {
		t.Errorf("list:\n%s", f.out.String())
	}
	var usage *UsageError
	if err := f.run("pack", "new", "none", "--source-folder", "packs"); !errors.As(err, &usage) {
		t.Errorf("a source folder without agents or skills: %v", err)
	}
	if packs, _ := project.LoadPacks(root); len(packs) != 1 {
		t.Errorf("a refused pack must not be created: %+v", packs)
	}
}

func TestPackAddAndRemoveLocalFolders(t *testing.T) {
	f, root := packFake(t)
	localPack(t, root)
	f.run("pack", "new", "kit")
	if err := f.run("pack", "add", "kit", "--agents", "packs/kit/agents", "--skills", filepath.Join(root, "packs/kit/skills"), "--skills", "packs/kit/skills"); err != nil {
		t.Fatalf("%v\n%s", err, f.out.String())
	}
	packs, _ := project.LoadPacks(root)
	if !reflect.DeepEqual(packs[0].Agents, []string{"packs/kit/agents"}) || !reflect.DeepEqual(packs[0].Skills, []string{"packs/kit/skills"}) {
		t.Fatalf("packs %+v", packs)
	}
	var usage *UsageError
	for _, args := range [][]string{
		{"pack", "add", "kit"},
		{"pack", "add", "kit", "--skills", "missing"},
		{"pack", "add", "kit", "--skills", filepath.Dir(root)},
	} {
		if err := f.run(args...); !errors.As(err, &usage) {
			t.Errorf("%v: %v", args, err)
		}
	}
	if err := f.run("pack", "remove", "kit", "--skills", "packs/other"); err == nil {
		t.Error("removing a folder the pack doesn't have must fail")
	}
	if err := f.run("pack", "remove", "kit", "--agents", "packs/kit/agents", "--skills", "packs/kit/skills"); err != nil {
		t.Fatal(err)
	}
	if packs, _ := project.LoadPacks(root); len(packs[0].Agents)+len(packs[0].Skills) != 0 {
		t.Errorf("packs %+v", packs)
	}
}

func TestPackBuildBuildsLocalFoldersAndGoesStaleWithThem(t *testing.T) {
	f, root := packFake(t)
	localPack(t, root)
	f.run("pack", "new", "kit", "--source-folder", "packs/kit")
	if err := f.run("pack", "build", "--no-validate"); err != nil {
		t.Fatalf("%v\n%s", err, f.out.String())
	}
	ipm := filepath.Join(root, ".ipm")
	agent, _ := os.ReadFile(filepath.Join(ipm, "plugins/kit/agents/architect.md"))
	if !strings.Contains(string(agent), "description: \"plans\"") || !strings.HasSuffix(string(agent), "You plan.\n") {
		t.Errorf("architect.md:\n%s", agent)
	}
	if _, err := os.Stat(filepath.Join(ipm, "plugins/kit/skills/alpha/SKILL.md")); err != nil {
		t.Error("missing the local skill")
	}
	if lock, _ := os.ReadFile(filepath.Join(ipm, "ipm.lock")); strings.Contains(string(lock), "local") {
		t.Errorf("local items must stay out of ipm.lock:\n%s", lock)
	}
	// The marketplace lists the local skill where it is; the Gas City agent
	// has no Claude agent file there, so it is left out.
	mp, _ := os.ReadFile(filepath.Join(root, ".claude-plugin", "marketplace.json"))
	var m struct {
		Plugins []map[string]any `json:"plugins"`
	}
	json.Unmarshal(mp, &m)
	if len(m.Plugins) != 1 || m.Plugins[0]["source"] != "./packs/kit" || !reflect.DeepEqual(m.Plugins[0]["skills"], []any{"./skills/alpha"}) || m.Plugins[0]["agents"] != nil {
		t.Errorf("marketplace.json:\n%s", mp)
	}
	if !strings.Contains(f.out.String(), "kit: left out agent:local:packs/kit/agents/architect from the Claude marketplace: a Gas City agent has no Claude agent file to point at") {
		t.Errorf("out:\n%s", f.out.String())
	}
	scope := project.Scope{Root: root}
	if !buildCurrent(f.system(), scope) {
		t.Fatal("the build must be current")
	}
	write(t, filepath.Join(root, "packs/kit/skills/beta/SKILL.md"), "---\nname: beta\ndescription: b\n---\nB.\n")
	if buildCurrent(f.system(), scope) {
		t.Error("a new local skill must make the build stale")
	}
	if err := f.run("pack", "build", "--no-validate"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(ipm, "plugins/kit/skills/beta/SKILL.md")); err != nil {
		t.Error("the rebuild must pick up the new skill")
	}
}
