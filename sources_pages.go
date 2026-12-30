package main

// Adapters for hiring systems whose job lists come from a careers page or its
// page-level API. Jobs without a posting date are marked Undated.

import (
	"context"
	"encoding/json"
	"fmt"
	"html"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
)

func (f *Fetcher) getText(ctx context.Context, u string) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", userAgent)
	req.Header.Set("Accept", "text/html")
	var s string
	err = f.do(req, &s)
	return s, err
}

func cleanText(s string) string {
	return strings.Join(strings.Fields(html.UnescapeString(s)), " ")
}

// ---- Kula: job list embedded in https://careers.kula.ai/{slug}

var kulaChunkRe = regexp.MustCompile(`self\.__next_f\.push\(\[1,("(?:[^"\\]|\\.)*")\]\)`)

func (f *Fetcher) kula(ctx context.Context, c Company) ([]Job, error) {
	page, err := f.getText(ctx, f.base("kula", "https://careers.kula.ai")+"/"+url.PathEscape(c.Slug))
	if err != nil {
		return nil, err
	}
	var data strings.Builder
	for _, m := range kulaChunkRe.FindAllStringSubmatch(page, -1) {
		var s string
		if err := json.Unmarshal([]byte(m[1]), &s); err != nil {
			return nil, fmt.Errorf("kula: bad page data: %w", err)
		}
		data.WriteString(s)
	}
	_, list, ok := strings.Cut(data.String(), `"jobs":[`)
	if !ok {
		return nil, fmt.Errorf("kula: job list not found in page")
	}
	var r []struct {
		ID       int64  `json:"id"`
		Title    string `json:"title"`
		Listed   bool   `json:"listed"`
		LaunchAt string `json:"launch_at"`
		ATSJob   struct {
			Offices []struct {
				Location string `json:"location"`
				Remote   bool   `json:"remote"`
			} `json:"offices"`
		} `json:"ats_job"`
	}
	if err := json.NewDecoder(strings.NewReader("[" + list)).Decode(&r); err != nil {
		return nil, fmt.Errorf("kula: bad job list: %w", err)
	}
	var jobs []Job
	for _, j := range r {
		if !j.Listed {
			continue
		}
		var locs []string
		for _, o := range j.ATSJob.Offices {
			loc := o.Location
			if o.Remote {
				loc += " (remote)"
			}
			locs = append(locs, loc)
		}
		id := strconv.FormatInt(j.ID, 10)
		jobs = append(jobs, Job{Company: c.Name, ID: id, Title: j.Title, Location: strings.Join(locs, "; "),
			URL: "https://careers.kula.ai/" + c.Slug + "/" + id, Posted: j.LaunchAt, Undated: j.LaunchAt == ""})
	}
	return jobs, nil
}

// ---- Keka: https://{slug}.keka.com/careers/api/jobs/default/active

func (f *Fetcher) keka(ctx context.Context, c Company) ([]Job, error) {
	var r []struct {
		ID          json.Number `json:"id"`
		Title       string      `json:"title"`
		PublishedOn string      `json:"publishedOn"`
		Locations   []struct {
			Name    string `json:"name"`
			City    string `json:"city"`
			Country string `json:"countryCode"`
		} `json:"jobLocations"`
	}
	host := "https://" + c.Slug + ".keka.com"
	if err := f.getJSON(ctx, f.base("keka", host)+"/careers/api/jobs/default/active", &r); err != nil {
		return nil, err
	}
	var jobs []Job
	for _, j := range r {
		var locs []string
		for _, l := range j.Locations {
			locs = append(locs, joinNonEmpty(", ", l.Name, l.City, countryName(l.Country)))
		}
		jobs = append(jobs, Job{Company: c.Name, ID: j.ID.String(), Title: j.Title, Location: strings.Join(locs, "; "),
			URL: host + "/careers/jobdetails/" + j.ID.String(), Posted: j.PublishedOn, Undated: j.PublishedOn == ""})
	}
	return jobs, nil
}

// ---- Zoho Recruit: job list embedded in https://{host}/jobs/Careers

var zohoJobsRe = regexp.MustCompile(`<input[^>]*value="([^"]*)"[^>]*id="jobs"`)

func (f *Fetcher) zohorecruit(ctx context.Context, c Company) ([]Job, error) {
	page, err := f.getText(ctx, f.base("zohorecruit", "https://"+c.Host)+"/jobs/Careers")
	if err != nil {
		return nil, err
	}
	m := zohoJobsRe.FindStringSubmatch(page)
	if m == nil {
		return nil, fmt.Errorf("zohorecruit: job list not found in page")
	}
	var r []struct {
		ID      string `json:"id"`
		Title   string `json:"Posting_Title"`
		City    string `json:"City"`
		State   string `json:"State"`
		Country string `json:"Country"`
		Remote  bool   `json:"Remote_Job"`
		Opened  string `json:"Date_Opened"`
	}
	if err := json.Unmarshal([]byte(html.UnescapeString(m[1])), &r); err != nil {
		return nil, fmt.Errorf("zohorecruit: bad job list: %w", err)
	}
	var jobs []Job
	for _, j := range r {
		loc := joinNonEmpty(", ", j.City, j.State, j.Country)
		if j.Remote {
			loc += " (remote)"
		}
		jobs = append(jobs, Job{Company: c.Name, ID: j.ID, Title: j.Title, Location: loc,
			URL: "https://" + c.Host + "/jobs/Careers/" + j.ID, Posted: j.Opened, Undated: j.Opened == ""})
	}
	return jobs, nil
}

// ---- Trakstar: https://{slug}.hire.trakstar.com/jobs (no posting dates)

var (
	trakstarCardRe  = regexp.MustCompile(`data-href="/jobs/([a-z0-9]+)/"`)
	trakstarTitleRe = regexp.MustCompile(`(?s)js-job-list-opening-name.*?title="([^"]*)"`)
	trakstarLocRe   = regexp.MustCompile(`(?s)js-job-list-opening-loc.*?title="([^"]*)"`)
)

func (f *Fetcher) trakstar(ctx context.Context, c Company) ([]Job, error) {
	host := "https://" + c.Slug + ".hire.trakstar.com"
	page, err := f.getText(ctx, f.base("trakstar", host)+"/jobs")
	if err != nil {
		return nil, err
	}
	var jobs []Job
	for _, b := range blocks(trakstarCardRe, page) {
		title := trakstarTitleRe.FindStringSubmatch(b.text)
		if title == nil {
			return nil, fmt.Errorf("trakstar: job title not found in page")
		}
		loc := ""
		if m := trakstarLocRe.FindStringSubmatch(b.text); m != nil {
			loc = cleanText(m[1])
		}
		jobs = append(jobs, Job{Company: c.Name, ID: b.match[1], Title: cleanText(title[1]), Location: loc,
			URL: host + "/jobs/" + b.match[1] + "/", Undated: true})
	}
	return jobs, nil
}

// ---- Freshteam: https://{slug}.freshteam.com/jobs (no posting dates)

var (
	freshteamJobRe = regexp.MustCompile(`<a href="(/jobs/([A-Za-z0-9_-]+)/[^"]*)"[^>]*?(?:class="job-title">|>(?:\s*<div[^>]*>)+)([^<]+)<`)
	freshteamLocRe = regexp.MustCompile(`class="location-info">([^<]*)<`)
)

func (f *Fetcher) freshteam(ctx context.Context, c Company) ([]Job, error) {
	host := "https://" + c.Slug + ".freshteam.com"
	page, err := f.getText(ctx, f.base("freshteam", host)+"/jobs")
	if err != nil {
		return nil, err
	}
	var jobs []Job
	for _, b := range blocks(freshteamJobRe, page) {
		loc := ""
		if m := freshteamLocRe.FindStringSubmatch(b.text); m != nil {
			loc = cleanText(m[1])
		}
		jobs = append(jobs, Job{Company: c.Name, ID: b.match[2], Title: cleanText(b.match[3]), Location: loc,
			URL: host + b.match[1], Undated: true})
	}
	return jobs, nil
}

// ---- Phenom: POST https://{host}/widgets, site is "{region}/{language}" from the careers URL

func (f *Fetcher) phenom(ctx context.Context, c Company, q string) ([]Job, error) {
	region, lang, _ := strings.Cut(c.Site, "/")
	var jobs []Job
	const limit = 100
	for page := 0; page < f.pages(); page++ {
		var r struct {
			RefineSearch struct {
				TotalHits int `json:"totalHits"`
				Data      struct {
					Jobs []struct {
						ID         string `json:"jobSeqNo"`
						Title      string `json:"title"`
						Location   string `json:"location"`
						Country    string `json:"country"`
						PostedDate string `json:"postedDate"`
					} `json:"jobs"`
				} `json:"data"`
			} `json:"refineSearch"`
		}
		body := map[string]any{
			"ddoKey": "refineSearch", "pageName": "search-results", "deviceType": "desktop",
			"lang": lang + "_" + region, "country": region, "global": true, "jobs": true, "counts": true,
			"keywords": q, "from": page * limit, "size": limit, "all_fields": []string{"country"},
			"selected_fields": map[string]any{"country": []string{"India", "IND"}},
		}
		if err := f.postJSON(ctx, f.base("phenom", "https://"+c.Host)+"/widgets", body, &r); err != nil {
			return jobs, err
		}
		list := r.RefineSearch.Data.Jobs
		for _, j := range list {
			loc := j.Location
			if !strings.Contains(strings.ToLower(loc), "india") {
				loc = joinNonEmpty(", ", loc, "India")
			}
			jobs = append(jobs, Job{Company: c.Name, ID: j.ID, Title: j.Title, Location: loc,
				URL: "https://" + c.Host + "/" + c.Site + "/job/" + j.ID, Posted: j.PostedDate, Undated: j.PostedDate == ""})
		}
		if len(list) == 0 || (page+1)*limit >= r.RefineSearch.TotalHits {
			break
		}
	}
	return jobs, nil
}

// ---- Radancy: https://{host}/search-jobs/results, site is the numeric organization id

const radancyIndia = "1269750" // GeoNames id for India

var (
	radancyJobRe   = regexp.MustCompile(`<a[^>]*href="(/[^"]*job/[^"]+)"[^>]*data-job-id="(\d+)"[^>]*>(?:\s*<(?:div|h2)[^>]*>)*\s*([^<\s][^<]*)<`)
	radancyLocRe   = regexp.MustCompile(`class="(?:job-)?location(?: [^"]*)?"[^>]*>(?:\s*<img[^>]*>)*([^<]+)<`)
	radancyDateRe  = regexp.MustCompile(`class="job-date-posted"[^>]*>([^<]+)<`)
	radancyTotalRe = regexp.MustCompile(`data-total-job-results="(\d+)"`)
)

func (f *Fetcher) radancy(ctx context.Context, c Company, q string) ([]Job, error) {
	var jobs []Job
	const limit = 100
	for page := 0; page < f.pages(); page++ {
		v := url.Values{}
		for k, s := range map[string]string{
			"ActiveFacetID": radancyIndia, "CurrentPage": strconv.Itoa(page + 1), "RecordsPerPage": strconv.Itoa(limit),
			"Distance": "50", "RadiusUnitType": "0", "Keywords": q, "ShowRadius": "False", "IsPagination": "False", "FacetType": "0",
			"FacetFilters[0].ID": radancyIndia, "FacetFilters[0].FacetType": "2", "FacetFilters[0].Count": "1",
			"FacetFilters[0].Display": "India", "FacetFilters[0].IsApplied": "true",
			"SearchResultsModuleName": "Search Results", "SearchFiltersModuleName": "Search Filters",
			"SortCriteria": "0", "SortDirection": "0", "SearchType": "1", "OrganizationIds": c.Site,
		} {
			v.Set(k, s)
		}
		var r struct {
			Results string `json:"results"`
		}
		if err := f.getJSON(ctx, f.base("radancy", "https://"+c.Host)+"/search-jobs/results?"+v.Encode(), &r); err != nil {
			return jobs, err
		}
		total := radancyTotalRe.FindStringSubmatch(r.Results)
		if total == nil {
			return jobs, fmt.Errorf("radancy: result count not found in page")
		}
		list := blocks(radancyJobRe, r.Results)
		for _, b := range list {
			loc := ""
			if m := radancyLocRe.FindStringSubmatch(b.text); m != nil {
				loc = cleanText(m[1])
			}
			if !strings.Contains(strings.ToLower(loc), "india") {
				loc = joinNonEmpty(", ", loc, "India")
			}
			posted := ""
			if m := radancyDateRe.FindStringSubmatch(b.text); m != nil {
				if t, err := time.Parse("01/02/2006", strings.TrimSpace(m[1])); err == nil {
					posted = t.Format("2006-01-02")
				}
			}
			jobs = append(jobs, Job{Company: c.Name, ID: b.match[2], Title: cleanText(b.match[3]), Location: loc,
				URL: "https://" + c.Host + b.match[1], Posted: posted, Undated: posted == ""})
		}
		if n, _ := strconv.Atoi(total[1]); len(list) == 0 || (page+1)*limit >= n {
			break
		}
	}
	return jobs, nil
}

type block struct {
	match []string // regexp groups of the block's start
	text  string   // from the start of this match to the next one
}

// blocks splits page into one piece per match of re.
func blocks(re *regexp.Regexp, page string) []block {
	idx := re.FindAllStringIndex(page, -1)
	groups := re.FindAllStringSubmatch(page, -1)
	out := make([]block, len(idx))
	for i := range idx {
		end := len(page)
		if i+1 < len(idx) {
			end = idx[i+1][0]
		}
		out[i] = block{groups[i], page[idx[i][0]:end]}
	}
	return out
}

// ---- IBM: POST https://www-api.ibm.com/search/api/v2

func (f *Fetcher) ibm(ctx context.Context, c Company, q string) ([]Job, error) {
	var jobs []Job
	const limit = 100
	for page := 0; page < f.pages(); page++ {
		var r struct {
			Hits struct {
				Hits []struct {
					Source struct {
						Title    string `json:"title"`
						URL      string `json:"url"`
						Location string `json:"field_keyword_19"`
						Date     string `json:"dcdate"`
					} `json:"_source"`
				} `json:"hits"`
			} `json:"hits"`
		}
		body := map[string]any{
			"appId": "careers", "scopes": []string{"careers2"}, "size": limit, "from": page * limit,
			"query": map[string]any{"bool": map[string]any{"must": []any{map[string]any{"simple_query_string": map[string]any{
				"query": q, "fields": []string{"keywords^1", "body^1", "url^2", "description^2", "h1s_content^2", "title^3", "field_text_01"}}}}}},
			"post_filter": map[string]any{"term": map[string]any{"field_keyword_05": "India"}},
			"sort":        []any{map[string]string{"dcdate": "desc"}},
			"_source":     []string{"title", "url", "field_keyword_19", "dcdate"},
		}
		if err := f.postJSON(ctx, f.base("ibm", "https://www-api.ibm.com")+"/search/api/v2", body, &r); err != nil {
			return jobs, err
		}
		for _, h := range r.Hits.Hits {
			j := h.Source
			_, id, _ := strings.Cut(j.URL, "jobId=")
			if id == "" {
				id = j.URL
			}
			jobs = append(jobs, Job{Company: c.Name, ID: id, Title: j.Title, Location: j.Location, URL: j.URL, Posted: j.Date, Undated: j.Date == ""})
		}
		if len(r.Hits.Hits) < limit {
			break
		}
	}
	return jobs, nil
}

// ---- Cards: any careers page that lists jobs as plain HTML links.
// url is the search page, with {page} (from 1) or {offset} (jobs read so far);
// link is a regexp matching a job link's href. Location is the first text after
// the link that names India or a big Indian city; jobs elsewhere get an empty one.

var (
	anchorRe = regexp.MustCompile(`(?s)<a\s[^>]*?href="([^"]+)"[^>]*>(.*?)</a>`)
	tagRe    = regexp.MustCompile(`(?s)<[^>]*>`)
	indiaRe  = regexp.MustCompile(`(?i)\b(india|bengaluru|bangalore|hyderabad|pune|mumbai|chennai|gurgaon|gurugram|noida|delhi)\b`)
)

func (f *Fetcher) cards(ctx context.Context, c Company) ([]Job, error) {
	linkRe, err := regexp.Compile(c.Link)
	if err != nil {
		return nil, err
	}
	var jobs []Job
	seen := map[string]bool{}
	for page := 1; page <= f.pages()*2; page++ {
		u := strings.NewReplacer("{page}", strconv.Itoa(page), "{offset}", strconv.Itoa(len(jobs))).Replace(c.URL)
		base, err := url.Parse(u)
		if err != nil {
			return jobs, err
		}
		text, err := f.getText(ctx, u)
		if err != nil {
			return jobs, err
		}
		added := 0
		var links [][]int
		for _, m := range anchorRe.FindAllStringSubmatchIndex(text, -1) {
			if linkRe.MatchString(html.UnescapeString(text[m[2]:m[3]])) && cleanText(tagRe.ReplaceAllString(text[m[4]:m[5]], " ")) != "" {
				links = append(links, m)
			}
		}
		for i, m := range links {
			href, err := base.Parse(html.UnescapeString(text[m[2]:m[3]]))
			if err != nil || seen[href.String()] {
				continue
			}
			seen[href.String()] = true
			added++
			end := len(text)
			if i+1 < len(links) {
				end = links[i+1][0]
			}
			loc := ""
			for _, s := range tagRe.Split(text[m[1]:end], -1) {
				if s = cleanText(s); len(s) < 200 && indiaRe.MatchString(s) {
					loc = s
					break
				}
			}
			jobs = append(jobs, Job{Company: c.Name, ID: href.Path, Title: cleanText(tagRe.ReplaceAllString(text[m[4]:m[5]], " ")),
				Location: loc, URL: href.String(), Undated: true})
		}
		if added == 0 || u == c.URL {
			break
		}
	}
	return jobs, nil
}

// ---- JSON: any public JSON job list, described by the entry's "json" fields.
// url may use {page} (from 1) or {offset} (jobs read so far), as for cards.

// JSONFields says where a job's fields are. Paths are dot-separated keys. A list
// is searched item by item, including lists of {"name": key, "value": ...}.
type JSONFields struct {
	Items    string          `json:"items"`
	ID       string          `json:"id"`
	Title    string          `json:"title"`
	Location string          `json:"location"` // comma-separated paths, joined
	Posted   string          `json:"posted,omitempty"`
	URL      string          `json:"url"`            // path to the job URL, or a URL containing {id}
	Body     json.RawMessage `json:"body,omitempty"` // sent as a POST when set
}

func (f *Fetcher) jsonFeed(ctx context.Context, c Company) ([]Job, error) {
	if c.JSON == nil {
		return nil, fmt.Errorf("json: missing json fields")
	}
	p := *c.JSON
	first := func(v any, path string) string {
		if s := jsonText(v, path); len(s) > 0 {
			return s[0]
		}
		return ""
	}
	var jobs []Job
	seen := map[string]bool{}
	for page := 1; page <= f.pages()*2; page++ {
		u := strings.NewReplacer("{page}", strconv.Itoa(page), "{offset}", strconv.Itoa(len(jobs))).Replace(c.URL)
		var r any
		var err error
		if len(p.Body) > 0 {
			err = f.postJSON(ctx, u, p.Body, &r)
		} else {
			err = f.getJSON(ctx, u, &r)
		}
		if err != nil {
			return jobs, err
		}
		items := jsonFind(r, p.Items)
		if len(items) == 0 && page == 1 {
			return nil, fmt.Errorf("json: no jobs at %q", p.Items)
		}
		added := 0
		for _, it := range items {
			id := first(it, p.ID)
			if id == "" || seen[id] {
				continue
			}
			seen[id] = true
			added++
			var locs []string
			for _, path := range strings.Split(p.Location, ",") {
				locs = append(locs, jsonText(it, path)...)
			}
			link := strings.ReplaceAll(p.URL, "{id}", id)
			if link == p.URL {
				link = first(it, p.URL)
			}
			posted := ""
			if p.Posted != "" {
				posted = strings.ReplaceAll(first(it, p.Posted), "/", "-")
			}
			jobs = append(jobs, Job{Company: c.Name, ID: id, Title: cleanText(first(it, p.Title)), Location: joinNonEmpty(", ", locs...),
				URL: link, Posted: posted, Undated: posted == ""})
		}
		if added == 0 || u == c.URL {
			break
		}
	}
	return jobs, nil
}

// jsonFind returns the values at path, with lists flattened.
func jsonFind(v any, path string) []any {
	if l, ok := v.([]any); ok {
		var out []any
		for _, e := range l {
			out = append(out, jsonFind(e, path)...)
		}
		return out
	}
	if path == "" {
		if v == nil {
			return nil
		}
		return []any{v}
	}
	m, ok := v.(map[string]any)
	if !ok {
		return nil
	}
	key, rest, _ := strings.Cut(path, ".")
	if e, ok := m[key]; ok {
		return jsonFind(e, rest)
	}
	if m["name"] == key {
		return jsonFind(m["value"], rest)
	}
	return nil
}

func jsonText(v any, path string) []string {
	var out []string
	for _, e := range jsonFind(v, path) {
		switch e := e.(type) {
		case string:
			out = append(out, e)
		case float64:
			out = append(out, strconv.FormatFloat(e, 'f', -1, 64))
		}
	}
	return out
}
