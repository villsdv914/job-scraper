package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

const userAgent = "Mozilla/5.0 (compatible; jobwatch/1.0; personal job search)"

// Fetcher holds shared settings. BaseURLs can be overridden in tests.
type Fetcher struct {
	Client   *http.Client
	MaxPages int
	Query    string
	NoRetry  bool              // fail fast without retry/backoff (used by discover)
	Base     map[string]string // source -> base URL override (tests)
}

func (f *Fetcher) base(source, def string) string {
	if f.Base != nil {
		if b, ok := f.Base[source]; ok {
			return b
		}
	}
	return def
}

func (f *Fetcher) getJSON(ctx context.Context, u string, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", userAgent)
	req.Header.Set("Accept", "application/json")
	return f.do(req, out)
}

func (f *Fetcher) postJSON(ctx context.Context, u string, body any, out any) error {
	b, err := json.Marshal(body)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, u, bytes.NewReader(b))
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", userAgent)
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Content-Type", "application/json")
	return f.do(req, out)
}

func (f *Fetcher) do(req *http.Request, out any) error {
	attempts := 3
	if f.NoRetry {
		attempts = 1
	}
	var lastErr error
	for attempt := 0; attempt < attempts; attempt++ {
		if attempt > 0 {
			select {
			case <-time.After(time.Duration(attempt*2) * time.Second):
			case <-req.Context().Done():
				return req.Context().Err()
			}
			// Rewind body for retries.
			if req.GetBody != nil {
				b, err := req.GetBody()
				if err != nil {
					return err
				}
				req.Body = b
			}
		}
		resp, err := f.Client.Do(req)
		if err != nil {
			lastErr = err
			continue
		}
		data, err := io.ReadAll(io.LimitReader(resp.Body, 50<<20))
		resp.Body.Close()
		if err != nil {
			lastErr = err
			continue
		}
		if resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode >= 500 {
			lastErr = fmt.Errorf("HTTP %d", resp.StatusCode)
			continue
		}
		if resp.StatusCode != http.StatusOK {
			return fmt.Errorf("HTTP %d from %s", resp.StatusCode, req.URL.Host)
		}
		if s, ok := out.(*string); ok {
			*s = string(data)
			return nil
		}
		if err := json.Unmarshal(data, out); err != nil {
			return fmt.Errorf("bad JSON from %s: %w", req.URL.Host, err)
		}
		return nil
	}
	return lastErr
}

func (f *Fetcher) Fetch(ctx context.Context, c Company) ([]Job, error) {
	q := c.Query
	if q == "" {
		q = f.Query
	}
	switch c.Source {
	case "greenhouse":
		return f.greenhouse(ctx, c)
	case "lever":
		return f.lever(ctx, c)
	case "ashby":
		return f.ashby(ctx, c)
	case "workable":
		return f.workable(ctx, c)
	case "rippling":
		return f.rippling(ctx, c)
	case "smartrecruiters":
		return f.smartrecruiters(ctx, c)
	case "workday":
		return f.workday(ctx, c, q)
	case "amazon":
		return f.amazon(ctx, c, q)
	case "eightfold":
		return f.eightfold(ctx, c, q)
	case "oracle":
		return f.oracle(ctx, c, q)
	case "kula":
		return f.kula(ctx, c)
	case "keka":
		return f.keka(ctx, c)
	case "zohorecruit":
		return f.zohorecruit(ctx, c)
	case "trakstar":
		return f.trakstar(ctx, c)
	case "freshteam":
		return f.freshteam(ctx, c)
	case "phenom":
		return f.phenom(ctx, c, q)
	case "radancy":
		return f.radancy(ctx, c, q)
	case "ibm":
		return f.ibm(ctx, c, q)
	case "cards":
		return f.cards(ctx, c)
	case "json":
		return f.jsonFeed(ctx, c)
	default:
		return nil, fmt.Errorf("unsupported source %q", c.Source)
	}
}

// ---- Greenhouse: https://boards-api.greenhouse.io/v1/boards/{slug}/jobs

func (f *Fetcher) greenhouse(ctx context.Context, c Company) ([]Job, error) {
	var r struct {
		Jobs []struct {
			ID             int64  `json:"id"`
			Title          string `json:"title"`
			AbsoluteURL    string `json:"absolute_url"`
			FirstPublished string `json:"first_published"`
			UpdatedAt      string `json:"updated_at"`
			Location       struct {
				Name string `json:"name"`
			} `json:"location"`
		} `json:"jobs"`
	}
	u := f.base("greenhouse", "https://boards-api.greenhouse.io") + "/v1/boards/" + url.PathEscape(c.Slug) + "/jobs"
	if err := f.getJSON(ctx, u, &r); err != nil {
		return nil, err
	}
	jobs := make([]Job, 0, len(r.Jobs))
	for _, j := range r.Jobs {
		posted := j.FirstPublished
		if posted == "" {
			posted = j.UpdatedAt
		}
		jobs = append(jobs, Job{Company: c.Name, ID: strconv.FormatInt(j.ID, 10), Title: j.Title, Location: j.Location.Name, URL: j.AbsoluteURL, Posted: posted})
	}
	return jobs, nil
}

// ---- Lever: https://api.lever.co/v0/postings/{slug}?mode=json

func (f *Fetcher) lever(ctx context.Context, c Company) ([]Job, error) {
	var r []struct {
		ID         string `json:"id"`
		Text       string `json:"text"`
		HostedURL  string `json:"hostedUrl"`
		CreatedAt  int64  `json:"createdAt"`
		Categories struct {
			Location     string   `json:"location"`
			AllLocations []string `json:"allLocations"`
		} `json:"categories"`
		WorkplaceType string `json:"workplaceType"`
	}
	u := f.base("lever", "https://api.lever.co") + "/v0/postings/" + url.PathEscape(c.Slug) + "?mode=json"
	if err := f.getJSON(ctx, u, &r); err != nil {
		return nil, err
	}
	jobs := make([]Job, 0, len(r))
	for _, j := range r {
		loc := j.Categories.Location
		if len(j.Categories.AllLocations) > 0 {
			loc = strings.Join(j.Categories.AllLocations, "; ")
		}
		if j.WorkplaceType == "remote" && !strings.Contains(strings.ToLower(loc), "remote") {
			loc += " (remote)"
		}
		jobs = append(jobs, Job{Company: c.Name, ID: j.ID, Title: j.Text, Location: loc, URL: j.HostedURL, Posted: msDate(j.CreatedAt)})
	}
	return jobs, nil
}

// ---- Ashby: https://api.ashbyhq.com/posting-api/job-board/{slug}

func (f *Fetcher) ashby(ctx context.Context, c Company) ([]Job, error) {
	var r struct {
		Jobs []struct {
			ID                 string `json:"id"`
			Title              string `json:"title"`
			Location           string `json:"location"`
			SecondaryLocations []struct {
				Location string `json:"location"`
			} `json:"secondaryLocations"`
			IsRemote    bool   `json:"isRemote"`
			IsListed    *bool  `json:"isListed"`
			JobURL      string `json:"jobUrl"`
			PublishedAt string `json:"publishedAt"`
		} `json:"jobs"`
	}
	u := f.base("ashby", "https://api.ashbyhq.com") + "/posting-api/job-board/" + url.PathEscape(c.Slug)
	if err := f.getJSON(ctx, u, &r); err != nil {
		return nil, err
	}
	var jobs []Job
	for _, j := range r.Jobs {
		if j.IsListed != nil && !*j.IsListed {
			continue
		}
		locs := []string{j.Location}
		for _, s := range j.SecondaryLocations {
			locs = append(locs, s.Location)
		}
		loc := strings.Join(locs, "; ")
		if j.IsRemote && !strings.Contains(strings.ToLower(loc), "remote") {
			loc += " (remote)"
		}
		jobs = append(jobs, Job{Company: c.Name, ID: j.ID, Title: j.Title, Location: loc, URL: j.JobURL, Posted: j.PublishedAt})
	}
	return jobs, nil
}

// ---- Workable: POST https://apply.workable.com/api/v3/accounts/{slug}/jobs

func (f *Fetcher) workable(ctx context.Context, c Company) ([]Job, error) {
	var jobs []Job
	token := ""
	for page := 0; page < f.pages()*2; page++ {
		var r struct {
			Total    int    `json:"total"`
			NextPage string `json:"nextPage"`
			Results  []struct {
				Shortcode string `json:"shortcode"`
				Title     string `json:"title"`
				Published string `json:"published"`
				Remote    bool   `json:"remote"`
				Location  struct {
					City    string `json:"city"`
					Region  string `json:"region"`
					Country string `json:"country"`
				} `json:"location"`
			} `json:"results"`
		}
		body := map[string]any{
			"query":      "",
			"location":   []string{},
			"department": []string{},
			"worktype":   []string{},
			"remote":     []string{},
		}
		if token != "" {
			body["token"] = token
		}
		u := f.base("workable", "https://apply.workable.com") + "/api/v3/accounts/" + url.PathEscape(c.Slug) + "/jobs"
		if err := f.postJSON(ctx, u, body, &r); err != nil {
			return jobs, err
		}
		for _, j := range r.Results {
			loc := joinNonEmpty(", ", j.Location.City, j.Location.Region, j.Location.Country)
			if j.Remote && !strings.Contains(strings.ToLower(loc), "remote") {
				loc += " (remote)"
			}
			jobs = append(jobs, Job{
				Company:  c.Name,
				ID:       j.Shortcode,
				Title:    j.Title,
				Location: loc,
				URL:      "https://apply.workable.com/" + c.Slug + "/j/" + j.Shortcode,
				Posted:   j.Published,
			})
		}
		if r.NextPage == "" || len(r.Results) == 0 {
			break
		}
		token = r.NextPage
	}
	return jobs, nil
}

// ---- Rippling: https://api.rippling.com/platform/api/ats/v1/board/{slug}/jobs

func (f *Fetcher) rippling(ctx context.Context, c Company) ([]Job, error) {
	var r []struct {
		UUID         string `json:"uuid"`
		Name         string `json:"name"`
		URL          string `json:"url"`
		WorkLocation struct {
			Label string `json:"label"`
		} `json:"workLocation"`
	}
	u := f.base("rippling", "https://api.rippling.com") + "/platform/api/ats/v1/board/" + url.PathEscape(c.Slug) + "/jobs"
	if err := f.getJSON(ctx, u, &r); err != nil {
		return nil, err
	}
	jobs := make([]Job, 0, len(r))
	for _, j := range r {
		jobs = append(jobs, Job{Company: c.Name, ID: j.UUID, Title: j.Name, Location: j.WorkLocation.Label, URL: j.URL})
	}
	return jobs, nil
}

// ---- SmartRecruiters: https://api.smartrecruiters.com/v1/companies/{slug}/postings?country=in

func (f *Fetcher) smartrecruiters(ctx context.Context, c Company) ([]Job, error) {
	var jobs []Job
	const limit = 100
	for page := 0; page < f.pages(); page++ {
		var r struct {
			TotalFound int `json:"totalFound"`
			Content    []struct {
				ID           string `json:"id"`
				Name         string `json:"name"`
				ReleasedDate string `json:"releasedDate"`
				Location     struct {
					City    string `json:"city"`
					Region  string `json:"region"`
					Country string `json:"country"`
					Remote  bool   `json:"remote"`
				} `json:"location"`
			} `json:"content"`
		}
		u := fmt.Sprintf("%s/v1/companies/%s/postings?country=in&limit=%d&offset=%d",
			f.base("smartrecruiters", "https://api.smartrecruiters.com"), url.PathEscape(c.Slug), limit, page*limit)
		if err := f.getJSON(ctx, u, &r); err != nil {
			return jobs, err
		}
		for _, j := range r.Content {
			loc := joinNonEmpty(", ", j.Location.City, j.Location.Region, countryName(j.Location.Country))
			if j.Location.Remote {
				loc += " (remote)"
			}
			jobs = append(jobs, Job{Company: c.Name, ID: j.ID, Title: j.Name, Location: loc,
				URL: "https://jobs.smartrecruiters.com/" + c.Slug + "/" + j.ID, Posted: j.ReleasedDate})
		}
		if (page+1)*limit >= r.TotalFound || len(r.Content) == 0 {
			break
		}
	}
	return jobs, nil
}

// ---- Workday: POST https://{host}/wday/cxs/{tenant}/{site}/jobs

func (f *Fetcher) workday(ctx context.Context, c Company, q string) ([]Job, error) {
	var jobs []Job
	const limit = 20
	host := c.Host
	base := f.base("workday", "https://"+host)
	for page := 0; page < f.pages(); page++ {
		var r struct {
			Total       int `json:"total"`
			JobPostings []struct {
				Title         string   `json:"title"`
				ExternalPath  string   `json:"externalPath"`
				LocationsText string   `json:"locationsText"`
				PostedOn      string   `json:"postedOn"`
				BulletFields  []string `json:"bulletFields"`
			} `json:"jobPostings"`
		}
		body := map[string]any{"appliedFacets": map[string]any{}, "limit": limit, "offset": page * limit, "searchText": q}
		u := base + "/wday/cxs/" + c.Tenant + "/" + c.Site + "/jobs"
		if err := f.postJSON(ctx, u, body, &r); err != nil {
			return jobs, err
		}
		for _, j := range r.JobPostings {
			id := j.ExternalPath
			if len(j.BulletFields) > 0 {
				id = j.BulletFields[0]
			}
			jobs = append(jobs, Job{Company: c.Name, ID: id, Title: j.Title, Location: j.LocationsText,
				URL: "https://" + host + "/en-US/" + c.Site + j.ExternalPath, Posted: j.PostedOn})
		}
		// Workday reports total only on the first page.
		if page == 0 && r.Total == 0 && len(r.JobPostings) == 0 {
			break
		}
		if len(r.JobPostings) < limit {
			break
		}
	}
	return jobs, nil
}

// ---- Amazon: https://www.amazon.jobs/en/search.json?country=IND

func (f *Fetcher) amazon(ctx context.Context, c Company, q string) ([]Job, error) {
	var jobs []Job
	const limit = 100
	for page := 0; page < f.pages(); page++ {
		var r struct {
			Hits int `json:"hits"`
			Jobs []struct {
				ID         string `json:"id_icims"`
				Title      string `json:"title"`
				City       string `json:"city"`
				Country    string `json:"country_code"`
				JobPath    string `json:"job_path"`
				PostedDate string `json:"posted_date"`
			} `json:"jobs"`
		}
		v := url.Values{}
		v.Set("country", "IND")
		v.Set("base_query", q)
		v.Set("result_limit", strconv.Itoa(limit))
		v.Set("offset", strconv.Itoa(page*limit))
		v.Set("sort", "recent")
		u := f.base("amazon", "https://www.amazon.jobs") + "/en/search.json?" + v.Encode()
		if err := f.getJSON(ctx, u, &r); err != nil {
			return jobs, err
		}
		for _, j := range r.Jobs {
			jobs = append(jobs, Job{Company: c.Name, ID: j.ID, Title: j.Title, Location: joinNonEmpty(", ", j.City, j.Country),
				URL: "https://www.amazon.jobs" + j.JobPath, Posted: j.PostedDate})
		}
		if len(r.Jobs) < limit || (page+1)*limit >= r.Hits {
			break
		}
	}
	return jobs, nil
}

// ---- Eightfold (Qualcomm and others): https://{host}/api/apply/v2/jobs?domain=X&location=India

func (f *Fetcher) eightfold(ctx context.Context, c Company, q string) ([]Job, error) {
	var jobs []Job
	const limit = 10
	for page := 0; page < f.pages()*2; page++ {
		var r struct {
			Count     int `json:"count"`
			Positions []struct {
				ID                   int64    `json:"id"`
				Name                 string   `json:"name"`
				Location             string   `json:"location"`
				Locations            []string `json:"locations"`
				CanonicalPositionURL string   `json:"canonicalPositionUrl"`
				TCreate              int64    `json:"t_create"`
			} `json:"positions"`
		}
		v := url.Values{}
		v.Set("domain", c.Domain)
		v.Set("location", "India")
		v.Set("query", q)
		v.Set("start", strconv.Itoa(page*limit))
		v.Set("num", strconv.Itoa(limit))
		u := f.base("eightfold", "https://"+c.Host) + "/api/apply/v2/jobs?" + v.Encode()
		if err := f.getJSON(ctx, u, &r); err != nil {
			// Sites moved to Eightfold's newer API answer 403 here.
			if page == 0 && strings.HasPrefix(err.Error(), "HTTP 403") {
				return f.eightfoldPCSX(ctx, c, q)
			}
			return jobs, err
		}
		for _, j := range r.Positions {
			loc := j.Location
			if len(j.Locations) > 0 {
				loc = strings.Join(j.Locations, "; ")
			}
			link := j.CanonicalPositionURL
			if link == "" {
				link = fmt.Sprintf("https://%s/careers?pid=%d&domain=%s", c.Host, j.ID, c.Domain)
			}
			jobs = append(jobs, Job{Company: c.Name, ID: strconv.FormatInt(j.ID, 10), Title: j.Name, Location: loc, URL: link, Posted: secDate(j.TCreate)})
		}
		if len(r.Positions) < limit || (page+1)*limit >= r.Count {
			break
		}
	}
	return jobs, nil
}

// ---- Eightfold, newer API: https://{host}/api/pcsx/search?domain=X&location=India

func (f *Fetcher) eightfoldPCSX(ctx context.Context, c Company, q string) ([]Job, error) {
	var jobs []Job
	const limit = 10 // fixed by the API
	for page := 0; page < f.pages()*2; page++ {
		var r struct {
			Data struct {
				Count     int `json:"count"`
				Positions []struct {
					ID          int64    `json:"id"`
					Name        string   `json:"name"`
					Locations   []string `json:"locations"`
					PostedTs    int64    `json:"postedTs"`
					PositionURL string   `json:"positionUrl"`
				} `json:"positions"`
			} `json:"data"`
		}
		v := url.Values{}
		v.Set("domain", c.Domain)
		v.Set("location", "India")
		v.Set("query", q)
		v.Set("start", strconv.Itoa(page*limit))
		u := f.base("eightfold", "https://"+c.Host) + "/api/pcsx/search?" + v.Encode()
		if err := f.getJSON(ctx, u, &r); err != nil {
			return jobs, err
		}
		for _, j := range r.Data.Positions {
			jobs = append(jobs, Job{Company: c.Name, ID: strconv.FormatInt(j.ID, 10), Title: j.Name, Location: strings.Join(j.Locations, "; "),
				URL: "https://" + c.Host + j.PositionURL, Posted: secDate(j.PostedTs)})
		}
		if len(r.Data.Positions) < limit || (page+1)*limit >= r.Data.Count {
			break
		}
	}
	return jobs, nil
}

// ---- Oracle Recruiting Cloud: https://{host}/hcmRestApi/resources/latest/recruitingCEJobRequisitions

func (f *Fetcher) oracle(ctx context.Context, c Company, q string) ([]Job, error) {
	var jobs []Job
	const limit = 50
	for page := 0; page < f.pages(); page++ {
		var r struct {
			Items []struct {
				TotalJobsCount  int `json:"TotalJobsCount"`
				RequisitionList []struct {
					ID              string `json:"Id"`
					Title           string `json:"Title"`
					PrimaryLocation string `json:"PrimaryLocation"`
					PostedDate      string `json:"PostedDate"`
				} `json:"requisitionList"`
			} `json:"items"`
		}
		finder := fmt.Sprintf("findReqs;siteNumber=%s,keyword=%s,limit=%d,offset=%d,sortBy=POSTING_DATES_DESC", c.Site, q, limit, page*limit)
		u := f.base("oracle", "https://"+c.Host) + "/hcmRestApi/resources/latest/recruitingCEJobRequisitions?onlyData=true&expand=requisitionList&finder=" + url.QueryEscape(finder)
		if err := f.getJSON(ctx, u, &r); err != nil {
			return jobs, err
		}
		if len(r.Items) == 0 {
			break
		}
		list := r.Items[0].RequisitionList
		for _, j := range list {
			jobs = append(jobs, Job{Company: c.Name, ID: j.ID, Title: j.Title, Location: j.PrimaryLocation,
				URL: "https://" + c.Host + "/hcmUI/CandidateExperience/en/sites/" + c.Site + "/job/" + j.ID, Posted: j.PostedDate})
		}
		if len(list) < limit {
			break
		}
	}
	return jobs, nil
}

func (f *Fetcher) pages() int {
	if f.MaxPages <= 0 {
		return 5
	}
	return f.MaxPages
}

func msDate(ms int64) string {
	if ms == 0 {
		return ""
	}
	return time.UnixMilli(ms).UTC().Format("2006-01-02")
}

func secDate(s int64) string {
	if s == 0 {
		return ""
	}
	return time.Unix(s, 0).UTC().Format("2006-01-02")
}

func joinNonEmpty(sep string, parts ...string) string {
	var out []string
	for _, p := range parts {
		if strings.TrimSpace(p) != "" {
			out = append(out, strings.TrimSpace(p))
		}
	}
	return strings.Join(out, sep)
}

func countryName(code string) string {
	if strings.EqualFold(code, "in") {
		return "India"
	}
	return strings.ToUpper(code)
}
