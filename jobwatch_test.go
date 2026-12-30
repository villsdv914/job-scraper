package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
)

func fakeServer(t *testing.T) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("/v1/boards/acme/jobs", func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, `{"jobs":[{"id":11,"title":"Senior Software Engineer, Go","absolute_url":"https://x/11","first_published":"2026-12-01T10:00:00Z","updated_at":"2026-12-20T10:00:00Z","location":{"name":"Bengaluru, India"}},
		{"id":12,"title":"Account Executive","absolute_url":"https://x/12","location":{"name":"Mumbai"}}]}`)
	})
	mux.HandleFunc("/v0/postings/acme", func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, `[{"id":"a1","text":"Staff Backend Engineer","hostedUrl":"https://l/a1","createdAt":1766000000000,"categories":{"location":"Bangalore"},"workplaceType":"hybrid"}]`)
	})
	mux.HandleFunc("/posting-api/job-board/acme", func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, `{"jobs":[{"id":"b1","title":"AI Infra Engineer","location":"Remote","secondaryLocations":[{"location":"India"}],"isRemote":true,"isListed":true,"jobUrl":"https://a/b1","publishedAt":"2026-12-21"},
		{"id":"b2","title":"Hidden","location":"India","isListed":false,"jobUrl":"https://a/b2"}]}`)
	})
	mux.HandleFunc("/api/v3/accounts/acme/jobs", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			t.Errorf("workable: want POST, got %s", r.Method)
		}
		io.WriteString(w, `{"total":1,"nextPage":"","results":[{"shortcode":"W1","title":"Senior Python Developer","published":"2026-12-01T00:00:00.000Z","remote":false,"location":{"city":"Noida","country":"India"}}]}`)
	})
	mux.HandleFunc("/platform/api/ats/v1/board/acme/jobs", func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, `[{"uuid":"r1","name":"Staff Backend Engineer","url":"https://ats.rippling.com/acme/jobs/r1","workLocation":{"label":"Bengaluru, India"}}]`)
	})
	mux.HandleFunc("/v1/companies/Acme/postings", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("country") != "in" {
			t.Errorf("smartrecruiters: missing country filter")
		}
		io.WriteString(w, `{"totalFound":1,"content":[{"id":"S1","name":"Senior Software Engineer","releasedDate":"2026-12-02","location":{"city":"Hyderabad","country":"in"}}]}`)
	})
	mux.HandleFunc("/wday/cxs/acme/External/jobs", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			t.Errorf("workday: want POST, got %s", r.Method)
		}
		var body map[string]any
		json.NewDecoder(r.Body).Decode(&body)
		if body["offset"].(float64) > 0 {
			io.WriteString(w, `{"total":0,"jobPostings":[]}`)
			return
		}
		io.WriteString(w, `{"total":2,"jobPostings":[{"title":"Senior Software Engineer - Golang","externalPath":"/job/Bangalore/SSE_R1","locationsText":"Bangalore, India","postedOn":"Posted Today","bulletFields":["R1"]},
		{"title":"Software Engineer","externalPath":"/job/X/SE_R2","locationsText":"2 Locations","postedOn":"Posted 3 Days Ago","bulletFields":["R2"]}]}`)
	})
	mux.HandleFunc("/en/search.json", func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, `{"hits":1,"jobs":[{"id_icims":"123","title":"SDE III, Platform","city":"Bengaluru","country_code":"IND","job_path":"/en/jobs/123","posted_date":"December 20, 2026"}]}`)
	})
	mux.HandleFunc("/api/apply/v2/jobs", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("domain") == "new.com" {
			http.Error(w, `{"message": "Not authorized for PCSX"}`, http.StatusForbidden)
			return
		}
		io.WriteString(w, `{"count":1,"positions":[{"id":99,"name":"Staff Engineer, ML Platform","location":"Hyderabad, India","canonicalPositionUrl":"https://e/99","t_create":1766000000}]}`)
	})
	mux.HandleFunc("/api/pcsx/search", func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, `{"data":{"count":1,"positions":[{"id":98,"name":"Senior Software Engineer","locations":["Noida,UP,India"],"postedTs":1766000000,"positionUrl":"/careers/job/98"}]}}`)
	})
	mux.HandleFunc("/hcmRestApi/resources/latest/recruitingCEJobRequisitions", func(w http.ResponseWriter, r *http.Request) {
		if !strings.Contains(r.URL.RawQuery, "siteNumber%3DCX_1") {
			t.Errorf("oracle: finder not encoded: %s", r.URL.RawQuery)
		}
		io.WriteString(w, `{"items":[{"TotalJobsCount":1,"requisitionList":[{"Id":"77","Title":"Principal Engineer, OCI","PrimaryLocation":"Bangalore, Karnataka, India","PostedDate":"2026-12-10"}]}]}`)
	})
	mux.HandleFunc("/v1/boards/missing/jobs", func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "not found", http.StatusNotFound)
	})
	return httptest.NewServer(mux)
}

func testFetcher(srv *httptest.Server) *Fetcher {
	b := map[string]string{}
	for _, s := range []string{"greenhouse", "lever", "ashby", "workable", "rippling", "smartrecruiters", "workday", "amazon", "eightfold", "oracle"} {
		b[s] = srv.URL
	}
	return &Fetcher{Client: &http.Client{Timeout: 5 * time.Second}, MaxPages: 3, Query: "software engineer", Base: b}
}

func TestSources(t *testing.T) {
	srv := fakeServer(t)
	defer srv.Close()
	f := testFetcher(srv)
	cases := []struct {
		c       Company
		want    int
		title   string
		urlPart string
	}{
		{Company{Name: "G", Source: "greenhouse", Slug: "acme"}, 2, "Senior Software Engineer, Go", "https://x/11"},
		{Company{Name: "L", Source: "lever", Slug: "acme"}, 1, "Staff Backend Engineer", "https://l/a1"},
		{Company{Name: "A", Source: "ashby", Slug: "acme"}, 1, "AI Infra Engineer", "https://a/b1"},
		{Company{Name: "W", Source: "workable", Slug: "acme"}, 1, "Senior Python Developer", "apply.workable.com/acme/j/W1"},
		{Company{Name: "R", Source: "rippling", Slug: "acme"}, 1, "Staff Backend Engineer", "ats.rippling.com/acme/jobs/r1"},
		{Company{Name: "S", Source: "smartrecruiters", Slug: "Acme"}, 1, "Senior Software Engineer", "jobs.smartrecruiters.com/Acme/S1"},
		{Company{Name: "D", Source: "workday", Host: "acme.wd5.myworkdayjobs.com", Tenant: "acme", Site: "External"}, 2, "Senior Software Engineer - Golang", "acme.wd5.myworkdayjobs.com/en-US/External/job/Bangalore/SSE_R1"},
		{Company{Name: "Amazon", Source: "amazon"}, 1, "SDE III, Platform", "amazon.jobs/en/jobs/123"},
		{Company{Name: "Q", Source: "eightfold", Host: "careers.x.com", Domain: "x.com"}, 1, "Staff Engineer, ML Platform", "https://e/99"},
		{Company{Name: "Q2", Source: "eightfold", Host: "careers.new.com", Domain: "new.com"}, 1, "Senior Software Engineer", "https://careers.new.com/careers/job/98"},
		{Company{Name: "O", Source: "oracle", Host: "x.oraclecloud.com", Site: "CX_1"}, 1, "Principal Engineer, OCI", "/sites/CX_1/job/77"},
	}
	for _, tc := range cases {
		jobs, err := f.Fetch(context.Background(), tc.c)
		if err != nil {
			t.Fatalf("%s: %v", tc.c.Source, err)
		}
		if len(jobs) != tc.want {
			t.Fatalf("%s: got %d jobs, want %d: %+v", tc.c.Source, len(jobs), tc.want, jobs)
		}
		if jobs[0].Title != tc.title || !strings.Contains(jobs[0].URL, tc.urlPart) || jobs[0].ID == "" {
			t.Errorf("%s: bad first job %+v", tc.c.Source, jobs[0])
		}
		if tc.c.Source == "greenhouse" && jobs[0].Posted != "2026-12-01T10:00:00Z" {
			t.Errorf("greenhouse: want first_published, got %q", jobs[0].Posted)
		}
	}
	if _, err := f.Fetch(context.Background(), Company{Name: "M", Source: "greenhouse", Slug: "missing"}); err == nil {
		t.Error("want error for missing board")
	}
}

func loadTestConfig(t *testing.T) Config {
	var cfg Config
	if err := readJSON("config.json", &cfg); err != nil {
		t.Fatal(err)
	}
	return cfg
}

func TestFilters(t *testing.T) {
	f := loadTestConfig(t).Filters
	f.MaxAgeDays = 0 // age filter tested separately in TestMaxAgeFilter
	keep := []Job{
		{Title: "Senior Software Engineer, Go", Location: "Bengaluru, India"},
		{Title: "Staff Engineer - Platform", Location: "Remote - India"},
		{Title: "AI Infra Engineer", Location: "Anywhere"},
		{Title: "SDE III, Backend", Location: "Hyderabad"},
		{Title: "Senior Backend Engineer", Location: "Pune"},
		{Title: "Senior Backend Engineer", Location: "Mumbai"},
		{Title: "Senior Backend Engineer", Location: "Chennai"},
		{Title: "Machine Learning Engineer, Inference", Location: "Remote; India"},
		{Title: "Senior Backend Engineer", Location: "Remote, Poland; Remote, India"},
	}
	drop := []Job{
		{Title: "Senior Software Engineer", Location: "Remote - US"},
		{Title: "Senior Software Engineer", Location: "Remote, Poland"},
		{Title: "Senior Software Engineer", Location: "Remote, United Kingdom"},
		{Title: "Senior Software Engineer", Location: "Ireland - Remote"},
		{Title: "Senior Software Engineer", Location: "Remote"},
		{Title: "Senior Software Engineer", Location: "Anywhere - US"},
		{Title: "Senior Software Engineer", Location: "2 Locations"},
		{Title: "Senior Software Engineer", Location: ""},
		{Title: "Senior Software Engineer", Location: "APAC - Singapore"},
		{Title: "Senior Software Engineer", Location: "Indianapolis, Indiana"}, // "ind" must not match "Indiana"
		{Title: "Engineering Manager, Backend", Location: "Bengaluru"},
		{Title: "Account Executive", Location: "Mumbai"},
		{Title: "Senior Android Engineer", Location: "Bengaluru"},
		{Title: "Google Ads Specialist", Location: "Mumbai"}, // "go" must not match "google"
		{Title: "Senior Software Engineer", Location: "London, United Kingdom"},
		{Title: "Backend Intern", Location: "Pune"},
	}
	for _, j := range keep {
		if !f.Keep(j) {
			t.Errorf("should keep %+v", j)
		}
	}
	for _, j := range drop {
		if f.Keep(j) {
			t.Errorf("should drop %+v", j)
		}
	}
}

func TestMaxAgeFilter(t *testing.T) {
	f := loadTestConfig(t).Filters
	if f.MaxAgeDays != 7 {
		t.Fatalf("expected max_age_days=7, got %d", f.MaxAgeDays)
	}
	now := time.Date(2026, 12, 24, 14, 0, 0, 0, time.UTC)
	keep := []string{
		"2026-12-24",
		"2026-12-24T10:00:00Z",
		"2026-12-17",
		"2026-12-17T23:59:59+05:30", // 18:29:59Z -> 6d 19.5h ago
		"2026-12-17T14:00:00Z",      // exact 7*24h boundary
		"Posted Today",
		"Posted Yesterday",
		"Posted 3 Days Ago",
		"Posted 7 Days Ago",
		"December 20, 2026",
		"December  18, 2026",
	}
	drop := []string{
		"2026-12-16",
		"2026-12-17T13:59:59Z", // 7d 0h 1s ago
		"2026-11-01T00:00:00Z",
		"Posted 8 Days Ago",
		"Posted 30+ Days Ago",
		"December  16, 2026",
		"",
		"not a date",
	}
	for _, p := range keep {
		j := Job{Title: "Senior Backend Engineer", Location: "Bengaluru, India", Posted: p}
		if !f.KeepAt(j, now) {
			t.Errorf("should keep posted=%q", p)
		}
	}
	for _, p := range drop {
		j := Job{Title: "Senior Backend Engineer", Location: "Bengaluru, India", Posted: p}
		if f.KeepAt(j, now) {
			t.Errorf("should drop posted=%q", p)
		}
	}
}

func TestStateAndReport(t *testing.T) {
	dir := t.TempDir()
	p := dir + "/seen.json"
	s, err := loadState(p)
	if err != nil || len(s.Seen) != 0 {
		t.Fatal(err)
	}
	s.Seen["a|1"] = SeenEntry{First: "2026-01-01", Last: "2026-01-01"}
	s.Seen["b|2"] = SeenEntry{First: "2026-12-20", Last: "2026-12-24"}
	s.prune(time.Date(2026, 12, 24, 0, 0, 0, 0, time.UTC), 90)
	if _, ok := s.Seen["a|1"]; ok {
		t.Error("old entry not pruned")
	}
	if err := s.save(p); err != nil {
		t.Fatal(err)
	}
	s2, _ := loadState(p)
	if len(s2.Seen) != 1 {
		t.Errorf("reload: %v", s2.Seen)
	}
	subj, body := buildReport([]Job{{Company: "Acme", Title: "SSE", Location: "Bengaluru", URL: "https://x"}},
		[]Result{{Company: Company{Name: "Acme"}}, {Company: Company{Name: "Bad", Source: "workday"}, Err: io.EOF}}, false, time.Now())
	if !strings.Contains(subj, "1 new roles") || !strings.Contains(body, "== Acme ==") || !strings.Contains(body, "Bad (workday)") {
		t.Errorf("report:\n%s\n%s", subj, body)
	}
}

func TestCompaniesFileValid(t *testing.T) {
	var cs []Company
	if err := readJSON("companies.json", &cs); err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for _, c := range cs {
		if seen[c.Name] {
			t.Errorf("duplicate %s", c.Name)
		}
		seen[c.Name] = true
		switch c.Source {
		case "greenhouse", "lever", "ashby", "workable", "rippling", "smartrecruiters":
			if c.Slug == "" {
				t.Errorf("%s: missing slug", c.Name)
			}
		case "workday":
			if c.Host == "" || c.Tenant == "" || c.Site == "" {
				t.Errorf("%s: incomplete workday entry", c.Name)
			}
		case "amazon":
		case "eightfold":
			if c.Host == "" || c.Domain == "" {
				t.Errorf("%s: incomplete eightfold entry", c.Name)
			}
		case "oracle":
			if c.Host == "" || c.Site == "" {
				t.Errorf("%s: incomplete oracle entry", c.Name)
			}
		default:
			t.Errorf("%s: unknown source %q", c.Name, c.Source)
		}
	}
}

func TestDiscoverFromPage(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, `<a href="https://acme.wd3.myworkdayjobs.com/en-US/AcmeCareers/job/x">jobs</a>`)
	}))
	defer srv.Close()
	f := &Fetcher{Client: srv.Client()}
	c := fromPage(context.Background(), f, "Acme", srv.URL)
	if c == nil || c.Source != "workday" || c.Tenant != "acme" || c.Site != "AcmeCareers" || c.Host != "acme.wd3.myworkdayjobs.com" {
		t.Fatalf("got %+v", c)
	}
	if g := slugGuesses("Pine Labs"); g[0] != "pinelabs" || g[1] != "pine-labs" {
		t.Errorf("slugs %v", g)
	}
}

func TestVerifyAndPromote(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/v1/boards/goodco/jobs", func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, `{"jobs":[
			{"id":1,"title":"Senior Backend Engineer","company_name":"GoodCo","absolute_url":"https://x/1","location":{"name":"Bengaluru, India"}},
			{"id":2,"title":"Account Executive","company_name":"GoodCo","absolute_url":"https://x/2","location":{"name":"Mumbai, India"}}
		]}`)
	})
	mux.HandleFunc("/v1/boards/porter/jobs", func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, `{"jobs":[
			{"id":1,"title":"Banquet Server","company_name":"Porter Hotel","absolute_url":"https://x/1","location":{"name":"Austin, US"}},
			{"id":2,"title":"Sous Chef","company_name":"Porter Hotel","absolute_url":"https://x/2","location":{"name":"Austin, US"}}
		]}`)
	})
	mux.HandleFunc("/v1/boards/whatfix/jobs", func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, `{"jobs":[{"id":1,"title":"test","company_name":"Whatfix","absolute_url":"https://x/1","location":{"name":"India"}}]}`)
	})
	mux.HandleFunc("/v1/boards/wrongname/jobs", func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, `{"jobs":[
			{"id":1,"title":"Software Engineer","company_name":"Unrelated Corp","absolute_url":"https://x/1","location":{"name":"India"}},
			{"id":2,"title":"Backend Engineer","company_name":"Unrelated Corp","absolute_url":"https://x/2","location":{"name":"Pune"}}
		]}`)
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	f := &Fetcher{Client: srv.Client(), Base: map[string]string{"greenhouse": srv.URL}, NoRetry: true}
	filters := loadTestConfig(t).Filters

	existing := []Company{{Name: "AlreadyHere", Source: "greenhouse", Slug: "already"}}
	candidates := []DiscoveredEntry{
		{Company: Company{Name: "GoodCo", Source: "greenhouse", Slug: "goodco"}, Method: "slug"},
		{Company: Company{Name: "Porter", Source: "greenhouse", Slug: "porter"}, Method: "slug"},
		{Company: Company{Name: "Whatfix", Source: "greenhouse", Slug: "whatfix"}, Method: "slug"},
		{Company: Company{Name: "TargetName", Source: "greenhouse", Slug: "wrongname"}, Method: "slug"},
		{Company: Company{Name: "AlreadyHere", Source: "greenhouse", Slug: "already"}, Method: "slug"},
	}

	promoted, remaining, cleaned := verifyAndPromote(context.Background(), f, candidates, existing, filters)
	if len(promoted) != 2 || promoted[1].Name != "GoodCo" || !promoted[1].Verified {
		t.Fatalf("promoted mismatch: %+v", promoted)
	}
	if len(cleaned) != 1 || cleaned[0] != "AlreadyHere" {
		t.Fatalf("cleaned mismatch: %+v", cleaned)
	}
	if len(remaining) != 3 {
		t.Fatalf("want 3 rejected remaining, got %d: %+v", len(remaining), remaining)
	}
	for _, r := range remaining {
		if r.Status != "rejected" || r.Reason == "" {
			t.Errorf("expected rejected with reason: %+v", r)
		}
	}

	// Verify removeFromDiscoverFile removes promoted/cleaned names only.
	p := t.TempDir() + "/discover.txt"
	if err := os.WriteFile(p, []byte("# comment\nGoodCo\nPorter\nAlreadyHere\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := removeFromDiscoverFile(p, map[string]bool{"goodco": true, "alreadyhere": true}); err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(p)
	if string(got) != "# comment\nPorter\n" {
		t.Errorf("discover.txt mismatch: %q", string(got))
	}
}
