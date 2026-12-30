package main

import (
	"bufio"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// DiscoveredEntry is a candidate written by `discover` and checked by `verify`.
type DiscoveredEntry struct {
	Company
	Method string `json:"method,omitempty"` // "page" (from careers URL) or "slug" (guessed)
	Status string `json:"status,omitempty"` // "pending" or "rejected"
	Reason string `json:"reason,omitempty"` // why verification rejected it
}

// discover.txt format: one company per line, "Name" or "Name | https://careers-page".
// For each company it reads the careers page (if given) and looks for a known job
// board in it, then tries likely board names on Greenhouse, Lever, Ashby, Workable
// and SmartRecruiters. Paste the found entries into companies.json.

var boardPatterns = []struct {
	source string
	re     *regexp.Regexp
}{
	{"workday", regexp.MustCompile(`https?://([a-z0-9-]+)\.(wd\d+)\.myworkdayjobs\.com/(?:[a-z]{2}-[A-Z]{2}/)?([A-Za-z0-9_-]+)`)},
	{"greenhouse", regexp.MustCompile(`(?:boards|job-boards)(?:\.eu)?\.greenhouse\.io/(?:embed/job_board\?for=)?([A-Za-z0-9_-]+)`)},
	{"greenhouse", regexp.MustCompile(`boards-api\.greenhouse\.io/v1/boards/([A-Za-z0-9_-]+)`)},
	{"lever", regexp.MustCompile(`jobs\.(?:eu\.)?lever\.co/([A-Za-z0-9_.-]+)`)},
	{"ashby", regexp.MustCompile(`jobs\.ashbyhq\.com/([A-Za-z0-9_.%-]+)`)},
	{"workable", regexp.MustCompile(`apply\.workable\.com/([A-Za-z0-9_-]+)`)},
	{"rippling", regexp.MustCompile(`ats\.rippling\.com/([A-Za-z0-9_-]+)`)},
	{"smartrecruiters", regexp.MustCompile(`(?:jobs|careers)\.smartrecruiters\.com/([A-Za-z0-9_-]+)`)},
	{"kula", regexp.MustCompile(`careers\.kula\.ai/([a-z0-9-]+)`)},
	{"keka", regexp.MustCompile(`https?://([a-z0-9-]+)\.keka\.com/careers`)},
	{"trakstar", regexp.MustCompile(`https?://([a-z0-9-]+)\.hire\.trakstar\.com`)},
	{"oracle", regexp.MustCompile(`https?://([a-z0-9.-]+\.oraclecloud\.com)/hcmUI/CandidateExperience/[a-z]{2}/sites/([A-Za-z0-9_]+)`)},
	{"eightfold", regexp.MustCompile(`https?://([a-z0-9.-]+)/careers\?[^"']*domain=([a-z0-9.-]+)`)},
}

func cmdDiscover(args []string) {
	fs := flag.NewFlagSet("discover", flag.ExitOnError)
	in := fs.String("in", "discover.txt", "input list")
	out := fs.String("out", "state/discovered.json", "found entries")
	workers := fs.Int("workers", 16, "concurrent companies")
	timeoutSec := fs.Int("timeout", 6, "per-request timeout in seconds")
	retries := fs.Int("retries", 1, "HTTP attempts per request (1 = fail fast, 3 = retry on 429/5xx/network errors)")
	offset := fs.Int("offset", 0, "start index in discover.txt (for batching)")
	limit := fs.Int("limit", 0, "max companies to check (0 = all remaining)")
	fs.Parse(args)

	file, err := os.Open(*in)
	must(err)
	type item struct{ name, url string }
	var items []item
	sc := bufio.NewScanner(file)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		name, u, _ := strings.Cut(line, "|")
		items = append(items, item{strings.TrimSpace(name), strings.TrimSpace(u)})
	}
	file.Close()

	if *offset > len(items) {
		items = nil
	} else if *offset > 0 {
		items = items[*offset:]
	}
	if *limit > 0 && *limit < len(items) {
		items = items[:*limit]
	}

	f := &Fetcher{
		Client:   &http.Client{Timeout: time.Duration(max(*timeoutSec, 2)) * time.Second},
		MaxPages: 1,
		Query:    "software engineer",
		NoRetry:  *retries <= 1,
	}
	perCompanyTimeout := 45 * time.Second
	if *retries > 1 || *timeoutSec >= 20 {
		perCompanyTimeout = 2 * time.Minute
	}
	found := make([]*DiscoveredEntry, len(items))
	var wg sync.WaitGroup
	var printMu sync.Mutex
	var done atomic.Int64
	sem := make(chan struct{}, max(*workers, 1))
	for i, it := range items {
		wg.Add(1)
		go func(i int, name, u string) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			c := discoverOne(f, name, u, perCompanyTimeout)
			found[i] = c
			n := done.Add(1)
			printMu.Lock()
			if c == nil {
				fmt.Fprintf(os.Stderr, "[%d/%d] miss       %s\n", n, len(items), name)
			} else {
				fmt.Fprintf(os.Stderr, "[%d/%d] found      %-28s %s %s%s (%s, %s)\n", n, len(items), c.Name, c.Source, c.Slug, c.Host, c.Method, c.Note)
			}
			printMu.Unlock()
		}(i, it.name, it.url)
	}
	wg.Wait()

	// Merge with any existing entries in state/discovered.json (avoiding duplicates).
	var existing []DiscoveredEntry
	if b, err := os.ReadFile(*out); err == nil {
		_ = json.Unmarshal(b, &existing)
	}
	idxByName := map[string]int{}
	for i, e := range existing {
		idxByName[strings.ToLower(e.Name)] = i
	}
	newHits := 0
	for _, c := range found {
		if c == nil {
			continue
		}
		newHits++
		key := strings.ToLower(c.Name)
		if idx, ok := idxByName[key]; ok {
			// Refresh pending entry; preserve already-rejected entry if same board.
			if existing[idx].Status == "rejected" && existing[idx].Source == c.Source && existing[idx].Slug == c.Slug && existing[idx].Host == c.Host {
				continue
			}
			existing[idx] = *c
		} else {
			idxByName[key] = len(existing)
			existing = append(existing, *c)
		}
	}
	must(writeJSON(*out, existing))
	fmt.Printf("%d of %d found (offset %d), %d total pending/tracked in %s\n", newHits, len(items), *offset, len(existing), *out)
}

func discoverOne(f *Fetcher, name, careersURL string, timeout time.Duration) *DiscoveredEntry {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	if careersURL != "" {
		if c := fromPage(ctx, f, name, careersURL); c != nil && works(ctx, f, c) {
			return &DiscoveredEntry{Company: *c, Method: "page", Status: "pending"}
		}
	}
	for _, slug := range slugGuesses(name) {
		for _, src := range []string{"greenhouse", "lever", "ashby", "workable", "rippling", "smartrecruiters"} {
			if ctx.Err() != nil {
				return nil
			}
			c := &Company{Name: name, Source: src, Slug: slug}
			if works(ctx, f, c) {
				return &DiscoveredEntry{Company: *c, Method: "slug", Status: "pending"}
			}
		}
	}
	return nil
}

func writeJSON(path string, v any) error {
	if dir := filepath.Dir(path); dir != "." {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return err
		}
	}
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	b = append(b, '\n')
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// cmdVerify validates entries in state/discovered.json. Verified companies are
// promoted to companies.json and removed from both discover.txt and discovered.json.
func cmdVerify(args []string) {
	fs := flag.NewFlagSet("verify", flag.ExitOnError)
	in := fs.String("in", "state/discovered.json", "discovered candidates file")
	companiesPath := fs.String("companies", "companies.json", "target companies list")
	discoverPath := fs.String("discover", "discover.txt", "pending discovery list")
	configPath := fs.String("config", "config.json", "filters config")
	dry := fs.Bool("dry", false, "report verification decisions without modifying files")
	fs.Parse(args)

	var candidates []DiscoveredEntry
	if err := readJSON(*in, &candidates); err != nil {
		if os.IsNotExist(err) {
			fmt.Println("No discovered candidates file; nothing to verify.")
			return
		}
		must(err)
	}
	var companies []Company
	must(readJSON(*companiesPath, &companies))
	var cfg Config
	must(readJSON(*configPath, &cfg))

	f := &Fetcher{
		Client:   &http.Client{Timeout: time.Duration(max(cfg.TimeoutSeconds, 10)) * time.Second},
		MaxPages: 2,
		Query:    cfg.DefaultQuery,
		NoRetry:  true,
	}
	promoted, kept, dropped := verifyAndPromote(context.Background(), f, candidates, companies, cfg.Filters)
	if *dry {
		fmt.Printf("dry run: %d would promote, %d already in companies.json, %d kept/rejected\n", len(promoted)-len(companies), len(dropped), len(kept))
		return
	}
	must(writeJSON(*companiesPath, promoted))
	must(writeJSON(*in, kept))

	removeNames := map[string]bool{}
	for _, c := range promoted {
		removeNames[strings.ToLower(c.Name)] = true
	}
	for _, n := range dropped {
		removeNames[strings.ToLower(n)] = true
	}
	if len(removeNames) > 0 {
		must(removeFromDiscoverFile(*discoverPath, removeNames))
	}
	fmt.Printf("Verified: %d promoted to %s, %d cleaned (already present), %d remaining in %s\n",
		len(promoted)-len(companies), *companiesPath, len(dropped), len(kept), *in)
}

var engTitleTerms = []string{
	"software", "engineer", "developer", "backend", "back-end", "platform",
	"infrastructure", "infra", "sde", "sre", "devops", "machine learning",
	"ml ", "ai ", "llm", "genai", "inference", "data engineer", "architect",
	"member of technical staff", "golang", "python",
}

func isEngineeringTitle(title string) bool {
	low := strings.ToLower(title)
	return anyMatch(low, engTitleTerms)
}

func normAlphaNum(s string) string {
	return nonAlnum.ReplaceAllString(strings.ToLower(s), "")
}

func checkGreenhouseIdentity(ctx context.Context, f *Fetcher, c Company) (ok bool, reason string) {
	var r struct {
		Jobs []struct {
			CompanyName string `json:"company_name"`
		} `json:"jobs"`
	}
	u := f.base("greenhouse", "https://boards-api.greenhouse.io") + "/v1/boards/" + url.PathEscape(c.Slug) + "/jobs"
	if err := f.getJSON(ctx, u, &r); err != nil {
		return false, fmt.Sprintf("greenhouse fetch failed: %v", err)
	}
	want := normAlphaNum(c.Name)
	for _, j := range r.Jobs {
		if strings.TrimSpace(j.CompanyName) == "" {
			continue
		}
		got := normAlphaNum(j.CompanyName)
		if got != "" && want != "" && !strings.Contains(got, want) && !strings.Contains(want, got) {
			return false, fmt.Sprintf("company_name mismatch: board says %q", j.CompanyName)
		}
		return true, ""
	}
	return true, ""
}

func verifyCandidate(ctx context.Context, f *Fetcher, e DiscoveredEntry, filters Filters) (ok bool, reason string) {
	jobs, err := f.Fetch(ctx, e.Company)
	if err != nil {
		return false, fmt.Sprintf("fetch failed: %v", err)
	}
	if len(jobs) == 0 {
		return false, "0 jobs returned"
	}
	if e.Source == "greenhouse" {
		if idOK, idReason := checkGreenhouseIdentity(ctx, f, e.Company); !idOK {
			return false, idReason
		}
	}
	indiaCount, engCount, remoteCount := 0, 0, 0
	for _, j := range jobs {
		lowTitle := strings.ToLower(strings.TrimSpace(j.Title))
		if lowTitle == "test" || strings.Contains(lowTitle, "general interest") {
			continue
		}
		if anyMatch(j.Location, filters.IndiaTerms) {
			indiaCount++
		}
		if strings.Contains(strings.ToLower(j.Location), "remote") {
			remoteCount++
		}
		if isEngineeringTitle(j.Title) {
			engCount++
		}
	}
	method := e.Method
	if method == "" {
		method = "slug" // conservative default for legacy entries
	}
	if method == "page" {
		if engCount == 0 && indiaCount == 0 && remoteCount == 0 {
			return false, fmt.Sprintf("page board has %d roles but 0 India/remote/engineering roles", len(jobs))
		}
		return true, fmt.Sprintf("page verified: %d roles (%d India, %d eng)", len(jobs), indiaCount, engCount)
	}
	// Strict checks for slug-guessed candidates to avoid wrong-company collisions.
	if len(jobs) < 2 {
		return false, fmt.Sprintf("slug guess has only %d role (sample %q)", len(jobs), jobs[0].Title)
	}
	if indiaCount == 0 {
		return false, fmt.Sprintf("slug guess has %d roles, 0 in India (sample %q)", len(jobs), jobs[0].Title)
	}
	if engCount == 0 {
		return false, fmt.Sprintf("slug guess has %d roles (%d India), 0 engineering roles (sample %q)", len(jobs), indiaCount, jobs[0].Title)
	}
	return true, fmt.Sprintf("slug verified: %d roles (%d India, %d eng)", len(jobs), indiaCount, engCount)
}

func verifyAndPromote(ctx context.Context, f *Fetcher, candidates []DiscoveredEntry, companies []Company, filters Filters) (updatedCompanies []Company, remaining []DiscoveredEntry, cleaned []string) {
	updatedCompanies = append([]Company(nil), companies...)
	existing := map[string]bool{}
	for _, c := range updatedCompanies {
		existing[strings.ToLower(c.Name)] = true
	}
	for _, e := range candidates {
		key := strings.ToLower(e.Name)
		if existing[key] {
			fmt.Fprintf(os.Stderr, "clean      %-28s already in companies.json\n", e.Name)
			cleaned = append(cleaned, e.Name)
			continue
		}
		cctx, cancel := context.WithTimeout(ctx, 30*time.Second)
		ok, reason := verifyCandidate(cctx, f, e, filters)
		cancel()
		if ok {
			fmt.Fprintf(os.Stderr, "PROMOTE    %-28s %s %s (%s)\n", e.Name, e.Source, e.Slug, reason)
			promoted := e.Company
			promoted.Verified = true
			promoted.Note = reason
			updatedCompanies = append(updatedCompanies, promoted)
			existing[key] = true
		} else {
			fmt.Fprintf(os.Stderr, "reject     %-28s %s %s (%s)\n", e.Name, e.Source, e.Slug, reason)
			e.Status = "rejected"
			e.Reason = reason
			remaining = append(remaining, e)
		}
	}
	return updatedCompanies, remaining, cleaned
}

func removeFromDiscoverFile(path string, names map[string]bool) error {
	b, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	var out []string
	for _, line := range strings.Split(strings.ReplaceAll(string(b), "\r\n", "\n"), "\n") {
		s := strings.TrimSpace(line)
		if s == "" || strings.HasPrefix(s, "#") {
			out = append(out, line)
			continue
		}
		nm := strings.ToLower(strings.TrimSpace(strings.SplitN(s, "|", 2)[0]))
		if names[nm] {
			continue
		}
		out = append(out, line)
	}
	// Avoid piling up trailing blank lines.
	for len(out) > 0 && out[len(out)-1] == "" {
		out = out[:len(out)-1]
	}
	return os.WriteFile(path, []byte(strings.Join(out, "\n")+"\n"), 0o644)
}

func fromPage(ctx context.Context, f *Fetcher, name, u string) *Company {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil
	}
	req.Header.Set("User-Agent", userAgent)
	resp, err := f.Client.Do(req)
	if err != nil {
		return nil
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 5<<20))
	text := resp.Request.URL.String() + "\n" + string(data) // include the final URL after redirects
	for _, p := range boardPatterns {
		m := p.re.FindStringSubmatch(text)
		if m == nil {
			continue
		}
		c := &Company{Name: name, Source: p.source, Verified: true}
		switch p.source {
		case "workday":
			c.Tenant, c.Host, c.Site = m[1], m[1]+"."+m[2]+".myworkdayjobs.com", m[3]
		case "oracle":
			c.Host, c.Site = m[1], m[2]
		case "eightfold":
			c.Host, c.Domain = m[1], m[2]
		default:
			c.Slug = m[1]
		}
		return c
	}
	return nil
}

func works(ctx context.Context, f *Fetcher, c *Company) bool {
	jobs, err := f.Fetch(ctx, *c)
	if err != nil || len(jobs) == 0 {
		return false
	}
	india := 0
	for _, j := range jobs {
		if matchTerm(j.Location, "india") || matchTerm(j.Location, "bengaluru") || matchTerm(j.Location, "bangalore") {
			india++
		}
	}
	c.Verified = true
	c.Note = fmt.Sprintf("discovered: %d roles, %d in India, e.g. %q", len(jobs), india, jobs[0].Title)
	return true
}

var nonAlnum = regexp.MustCompile(`[^a-z0-9]+`)

func slugGuesses(name string) []string {
	n := strings.ToLower(name)
	n = strings.NewReplacer("&", "and", ".", "", "'", "").Replace(n)
	words := strings.Fields(nonAlnum.ReplaceAllString(n, " "))
	if len(words) == 0 {
		return nil
	}
	joined := strings.Join(words, "")
	seen := map[string]bool{}
	var out []string
	add := func(s string) {
		if s != "" && !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	add(joined)
	add(strings.Join(words, "-"))
	for _, suf := range []string{"hq", "inc", "careers", "jobs", "technologies", "tech", "ai"} {
		add(joined + suf)
	}
	return out
}
