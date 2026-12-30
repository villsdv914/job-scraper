package main

import "time"

// Company is one entry in companies.json.
type Company struct {
	Name     string      `json:"name"`
	Source   string      `json:"source"`             // greenhouse, lever, ashby, workable, rippling, smartrecruiters, workday, amazon, eightfold, oracle, kula, keka, zohorecruit, trakstar, freshteam, phenom, radancy, ibm, cards, json
	Slug     string      `json:"slug,omitempty"`     // board token / company id for greenhouse, lever, ashby, workable, rippling, smartrecruiters
	Host     string      `json:"host,omitempty"`     // workday: tenant.wdN.myworkdayjobs.com; eightfold/oracle: careers host
	Tenant   string      `json:"tenant,omitempty"`   // workday tenant
	Site     string      `json:"site,omitempty"`     // workday site, oracle siteNumber
	Domain   string      `json:"domain,omitempty"`   // eightfold domain param
	Query    string      `json:"query,omitempty"`    // search text for sources that need one (workday, amazon, eightfold, oracle)
	URL      string      `json:"url,omitempty"`      // cards, json: search page or API, with {page} or {offset}
	Link     string      `json:"link,omitempty"`     // cards: regexp for job link hrefs
	JSON     *JSONFields `json:"json,omitempty"`     // json: where to find each field
	Verified bool        `json:"verified,omitempty"` // true when the feed was confirmed to return jobs
	Note     string      `json:"note,omitempty"`
}

// Job is one normalized posting.
type Job struct {
	Company  string
	ID       string
	Title    string
	Location string
	URL      string
	Posted   string
	Undated  bool // source gives no posting date; skip the age filter and rely on seen state
}

func (j Job) Key() string { return j.Company + "|" + j.ID }

// Filters decides which jobs are worth mailing.
type Filters struct {
	TitleInclude    []string `json:"title_include"`
	TitleExclude    []string `json:"title_exclude"`
	LocationInclude []string `json:"location_include"`
	// Dropped when the location matches one of these and none of the India terms.
	LocationExclude []string `json:"location_exclude"`
	IndiaTerms      []string `json:"india_terms"`
	// Dropped when the location matches one of these, unless it also names a
	// city from LocationInclude ("India" alone doesn't count).
	CityExclude []string `json:"city_exclude"`
	// Jobs whose location is empty or vague ("3 Locations") are kept when true.
	KeepVagueLocation bool `json:"keep_vague_location"`
	// Drop jobs posted more than MaxAgeDays ago (0 disables the age filter).
	MaxAgeDays int `json:"max_age_days"`
	// Keep jobs whose posted date is missing or unparseable when MaxAgeDays > 0.
	KeepUnknownDate bool `json:"keep_unknown_date"`
}

type Config struct {
	Filters        Filters `json:"filters"`
	DefaultQuery   string  `json:"default_query"`
	MaxPages       int     `json:"max_pages"`
	Concurrency    int     `json:"concurrency"`
	TimeoutSeconds int     `json:"timeout_seconds"`
}

type Result struct {
	Company Company
	Jobs    []Job
	Err     error
	Took    time.Duration
}
