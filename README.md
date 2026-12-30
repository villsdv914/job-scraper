# jobwatch

Checks company job boards three times a day on GitHub Actions and emails you the
new roles that match your filters. Go standard library only, no dependencies.

## What it reads

Most career sites sit on a hiring system with a public JSON feed, so no browser is needed:

| source | companies.json fields |
|---|---|
| greenhouse, lever, ashby, workable, smartrecruiters | `slug` |
| workday | `host`, `tenant`, `site` (from the careers URL `https://TENANT.wdN.myworkdayjobs.com/SITE`) |
| amazon | none |
| eightfold | `host`, `domain` |
| oracle | `host`, `site` (siteNumber, e.g. CX_45001) |
| kula, keka, trakstar, freshteam | `slug` |
| zohorecruit | `host` |
| phenom | `host`, `site` (region/language from the careers URL, e.g. `us/en`) |
| radancy | `host`, `site` (numeric organization id from a job URL) |
| ibm | none |
| cards | `url` (search page with `{page}` or `{offset}`), `link` (regexp for job links); for sites that list jobs as plain HTML |
| json | `url` (API address, may use `{page}` or `{offset}`), `json` (paths to `items`, `id`, `title`, `location`, `posted`, `url`; optional POST `body`); for any public JSON job list |

Some of these give no posting date. Those jobs skip the age filter and are mailed
the first time they're seen.

`companies.json` starts with 102 companies. Entries with `"verified": true` were
confirmed to return jobs on Dec 24, 2026. The rest (mostly Workday tenants) are
best guesses; if one is wrong, the email's "Failed sources" section says so.

`discover.txt` holds the other 220 companies. Google, Apple, Meta and a few others
run their own JavaScript-only sites and aren't supported.

## Setup

1. Create a **private** GitHub repo and push this folder to it.
2. Make a Gmail app password (Google Account → Security → 2-Step Verification must be on → App passwords).
3. In the repo: Settings → Secrets and variables → Actions → add
   - `SMTP_USER`: your Gmail address
   - `SMTP_PASS`: the app password
   - `MAIL_TO` (optional): where to send, defaults to `SMTP_USER`
4. Actions → **Discover job boards** → Run workflow. It writes `state/discovered.json`.
   Look over each entry's `note` (role count, India count, a sample title), then copy
   the good ones into `companies.json` and delete those names from `discover.txt`.
   Adding `Name | https://careers-page` lines to `discover.txt` helps a lot: it reads
   the page and finds the board behind it.
5. Actions → **Job watch** → Run workflow. The first email lists every current
   match; after that you only get new ones. It then runs on its own at
   8:47 AM, 2:47 PM and 8:47 PM IST.

## Local use

```sh
go test ./...
go run . run -dry                 # print the report, don't mail or save
go run . run -only "Databricks" -dry
go run . discover
```

## Tuning

`config.json` holds the title and location filters. Short words like `go`, `ai` and
`sse` match only as whole words, so "go" doesn't match "Google". A location like
"Remote - US" is dropped unless it also names an Indian city. Cities in
`city_exclude` are dropped even when the location says "India", unless the role is
also open in one of your `location_include` cities. Seen jobs live in
`state/seen.json`, which the workflow commits back after each run; entries unseen
for 90 days are dropped.

If mailing fails, the run exits without saving state, so the same roles are mailed next time.
