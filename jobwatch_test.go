package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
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
		{Title: "Senior Backend Engineer", Location: "Noida, India; Bengaluru, India"}, // also open in a wanted city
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
		{Title: "Senior Backend Engineer", Location: "Noida, Uttar Pradesh, India"},
		{Title: "Senior Backend Engineer", Location: "IND - Gurugram; New Delhi, India"},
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
		case "greenhouse", "lever", "ashby", "workable", "rippling", "smartrecruiters", "kula", "keka", "trakstar", "freshteam":
			if c.Slug == "" {
				t.Errorf("%s: missing slug", c.Name)
			}
		case "workday":
			if c.Host == "" || c.Tenant == "" || c.Site == "" {
				t.Errorf("%s: incomplete workday entry", c.Name)
			}
		case "amazon", "ibm":
		case "cards":
			if c.URL == "" || c.Link == "" {
				t.Errorf("%s: incomplete cards entry", c.Name)
			}
		case "eightfold":
			if c.Host == "" || c.Domain == "" {
				t.Errorf("%s: incomplete eightfold entry", c.Name)
			}
		case "json":
			if c.URL == "" || c.JSON == nil {
				t.Errorf("%s: incomplete json entry", c.Name)
			}
		case "zohorecruit":
			if c.Host == "" {
				t.Errorf("%s: missing host", c.Name)
			}
		case "oracle", "phenom", "radancy":
			if c.Host == "" || c.Site == "" {
				t.Errorf("%s: incomplete %s entry", c.Name, c.Source)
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

func TestPageSources(t *testing.T) {
	pages := map[string]string{
		"/kco": `<script>self.__next_f.push([1,"x:{\"jobs\":[{\"id\":5,\"title\":\"SDE 3\",\"listed\":true,\"launch_at\":\"2026-12-20T06:46:30.000Z\",\"ats_job\":{\"offices\":[{\"location\":\"Bengaluru, India\"}]}},"])</script>` +
			`<script>self.__next_f.push([1,"{\"id\":6,\"title\":\"Hidden\",\"listed\":false}],\"z\":1}"])</script>`,
		"/careers/api/jobs/default/active": `[{"id":7,"title":"Senior Engineer","publishedOn":"2026-12-24T08:08:14.387Z","jobLocations":[{"name":"HQ","city":"Pune","countryCode":"IN"}]}]`,
		"/jobs/Careers":                    `<input type="hidden" value="[{&quot;id&quot;:&quot;8&quot;,&quot;Posting_Title&quot;:&quot;Backend Engineer&quot;,&quot;City&quot;:&quot;Chennai&quot;,&quot;Country&quot;:&quot;India&quot;}]" id="jobs">`,
		"/widgets":                         `{"refineSearch":{"totalHits":1,"data":{"jobs":[{"jobSeqNo":"P9","title":"Staff Engineer","location":"Hyderabad, Telangana, IND","postedDate":"2026-12-21T00:00:00.000+0000"}]}}}`,
		"/search-jobs/results": `{"results":"<ul data-total-job-results=\"3\"><a class=\"x\" href=\"/job/a/1/11\" data-job-id=\"11\">R&amp;D Engineer</a><span class=\"location\">Noida, India</span>` +
			`<a href=\"/en/job/b/1/12\" data-job-id=\"12\"> <h2>Software Engineer</h2><span class=\"job-location\">Bengaluru, Karnataka</span><span class=\"job-date-posted\">12/23/2026</span></a>` +
			`<a href=\"/job/c/1/13\" data-job-id=\"13\"> <div> <h2>Lead Engineer</h2><span class=\"job-location 1\">Hyderabad, Telangana</span></div></a></ul>"}`,
	}
	trakstar := `<div data-href="/jobs/fk1/"><h3 class="js-job-list-opening-name" title="Platform Engineer">x</h3><div class="js-job-list-opening-loc" title="Mumbai, India ">y</div></div>`
	freshteam := `<a href="/jobs/Ab1/sse" class="heading" data-x=1> <div class="row"> <div class="job-title">Senior Engineer</div></div> <div class="location-info"> Hyderabad, Telangana <br/></div></a>
		<a href="/jobs/Cd2/be" class="job-title">Backend Engineer</a><a href="/jobs/Cd2/be" class="location-info"> Noida <br/></a><a href="/jobs/Cd2/be" class="location-icon"><i></i></a>`
	cases := []struct {
		c    Company
		page string // body for /jobs, which two sources share
		want []Job
	}{
		{Company{Source: "kula", Slug: "kco"}, "", []Job{{ID: "5", Title: "SDE 3", Location: "Bengaluru, India", URL: "https://careers.kula.ai/kco/5", Posted: "2026-12-20T06:46:30.000Z"}}},
		{Company{Source: "keka", Slug: "k"}, "", []Job{{ID: "7", Title: "Senior Engineer", Location: "HQ, Pune, India", URL: "https://k.keka.com/careers/jobdetails/7", Posted: "2026-12-24T08:08:14.387Z"}}},
		{Company{Source: "zohorecruit", Host: "z.com"}, "", []Job{{ID: "8", Title: "Backend Engineer", Location: "Chennai, India", URL: "https://z.com/jobs/Careers/8", Undated: true}}},
		{Company{Source: "phenom", Host: "p.com", Site: "us/en"}, "", []Job{{ID: "P9", Title: "Staff Engineer", Location: "Hyderabad, Telangana, IND, India", URL: "https://p.com/us/en/job/P9", Posted: "2026-12-21T00:00:00.000+0000"}}},
		{Company{Source: "radancy", Host: "r.com", Site: "1"}, "", []Job{
			{ID: "11", Title: "R&D Engineer", Location: "Noida, India", URL: "https://r.com/job/a/1/11", Undated: true},
			{ID: "12", Title: "Software Engineer", Location: "Bengaluru, Karnataka, India", URL: "https://r.com/en/job/b/1/12", Posted: "2026-12-23"},
			{ID: "13", Title: "Lead Engineer", Location: "Hyderabad, Telangana, India", URL: "https://r.com/job/c/1/13", Undated: true}}},
		{Company{Source: "trakstar", Slug: "t"}, trakstar, []Job{{ID: "fk1", Title: "Platform Engineer", Location: "Mumbai, India", URL: "https://t.hire.trakstar.com/jobs/fk1/", Undated: true}}},
		{Company{Source: "freshteam", Slug: "f"}, freshteam, []Job{
			{ID: "Ab1", Title: "Senior Engineer", Location: "Hyderabad, Telangana", URL: "https://f.freshteam.com/jobs/Ab1/sse", Undated: true},
			{ID: "Cd2", Title: "Backend Engineer", Location: "Noida", URL: "https://f.freshteam.com/jobs/Cd2/be", Undated: true}}},
	}
	for _, tc := range cases {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/jobs" {
				io.WriteString(w, tc.page)
				return
			}
			io.WriteString(w, pages[r.URL.Path])
		}))
		f := &Fetcher{Client: srv.Client(), NoRetry: true, Query: "q", Base: map[string]string{tc.c.Source: srv.URL}}
		got, err := f.Fetch(context.Background(), tc.c)
		srv.Close()
		if err != nil || !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%s: err %v\n got %+v\nwant %+v", tc.c.Source, err, got, tc.want)
		}
	}
	// Undated sources skip the age filter; a missing date elsewhere is still dropped.
	fl := Filters{MaxAgeDays: 7}
	if !fl.Keep(Job{Undated: true}) || fl.Keep(Job{}) {
		t.Error("undated handling")
	}
}

func TestCardsAndIBM(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/search/api/v2" {
			io.WriteString(w, `{"hits":{"hits":[{"_source":{"title":"Backend Developer","url":"https://i/JobDetail?jobId=42","field_keyword_19":"Pune, IN","dcdate":"2026-12-30"}}]}}`)
			return
		}
		if r.URL.Query().Get("p") == "1" {
			io.WriteString(w, `<a href="/about">About India</a><h2><a class="t" href="/jobs/1/sse"> Senior <b>Engineer</b></a></h2><span>Tech</span><span> Pune, India </span>
				<a href="/jobs/2/be?a=1&amp;b=2">Backend</a><span>London</span>`)
		}
	}))
	defer srv.Close()
	f := &Fetcher{Client: srv.Client(), NoRetry: true, Query: "q", Base: map[string]string{"ibm": srv.URL}}
	got, err := f.Fetch(context.Background(), Company{Source: "cards", URL: srv.URL + "/s?p={page}", Link: `^/jobs/\d+/`})
	want := []Job{
		{ID: "/jobs/1/sse", Title: "Senior Engineer", Location: "Pune, India", URL: srv.URL + "/jobs/1/sse", Undated: true},
		{ID: "/jobs/2/be", Title: "Backend", URL: srv.URL + "/jobs/2/be?a=1&b=2", Undated: true},
	}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("cards: err %v\n got %+v\nwant %+v", err, got, want)
	}
	got, err = f.Fetch(context.Background(), Company{Source: "ibm"})
	if err != nil || len(got) != 1 || got[0].ID != "42" || got[0].Location != "Pune, IN" || got[0].Posted != "2026-12-30" {
		t.Errorf("ibm: err %v, got %+v", err, got)
	}
}

func TestJSONFeed(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			b, _ := io.ReadAll(r.Body)
			if string(b) != `{"n":5}` {
				t.Errorf("body %s", b)
			}
			io.WriteString(w, `{"hits":[{"metas":[{"name":"id","value":"9"},{"name":"title","value":"SRE"},{"name":"loc","value":"India, MH, Pune"},{"name":"d","value":"2026/12/29 09:12:22"},{"name":"u","value":"https://d/9"}]}]}`)
			return
		}
		if r.URL.Query().Get("p") == "1" {
			io.WriteString(w, `{"data":{"jobs":[{"id":1897624373,"t":"Backend Engineer","where":[{"city":"Pune"},{"city":"Chennai"}],"country":"India"}]}}`)
			return
		}
		io.WriteString(w, `{"data":{"jobs":[]}}`)
	}))
	defer srv.Close()
	f := &Fetcher{Client: srv.Client(), NoRetry: true}
	cases := []struct {
		c    Company
		want Job
	}{
		{Company{Source: "json", URL: srv.URL + "?p={page}", JSON: &JSONFields{Items: "data.jobs", ID: "id", Title: "t", Location: "where.city,country", URL: "https://j/{id}"}},
			Job{ID: "1897624373", Title: "Backend Engineer", Location: "Pune, Chennai, India", URL: "https://j/1897624373", Undated: true}},
		{Company{Source: "json", URL: srv.URL, JSON: &JSONFields{Items: "hits", ID: "metas.id", Title: "metas.title", Location: "metas.loc", Posted: "metas.d", URL: "metas.u", Body: json.RawMessage(`{"n":5}`)}},
			Job{ID: "9", Title: "SRE", Location: "India, MH, Pune", URL: "https://d/9", Posted: "2026-12-29 09:12:22"}},
	}
	for _, tc := range cases {
		got, err := f.Fetch(context.Background(), tc.c)
		if err != nil || len(got) != 1 || got[0] != tc.want {
			t.Errorf("err %v\n got %+v\nwant %+v", err, got, tc.want)
		}
	}
	if _, err := f.Fetch(context.Background(), Company{Source: "json", URL: srv.URL + "?p=2", JSON: &JSONFields{Items: "nope"}}); err == nil {
		t.Error("want error when the job list is missing")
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
