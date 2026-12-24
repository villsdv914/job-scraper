// jobwatch checks company career feeds for new roles and mails the new matches.
//
//	go run . run       # check every company in companies.json, mail new matches
//	go run . discover  # find the job board behind each name in discover.txt
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"net/http"
	"os"
	"sort"
	"sync"
	"time"
)

func main() {
	if len(os.Args) < 2 {
		usage()
	}
	switch os.Args[1] {
	case "run":
		cmdRun(os.Args[2:])
	case "discover":
		cmdDiscover(os.Args[2:])
	case "verify":
		cmdVerify(os.Args[2:])
	default:
		usage()
	}
}

func usage() {
	fmt.Fprintln(os.Stderr, "usage: jobwatch run [-companies companies.json] [-config config.json] [-state state/seen.json] [-only NAME] [-dry]\n       jobwatch discover [-in discover.txt] [-out state/discovered.json]\n       jobwatch verify [-in state/discovered.json] [-companies companies.json] [-discover discover.txt] [-config config.json]")
	os.Exit(2)
}

func readJSON(path string, v any) error {
	b, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	return json.Unmarshal(b, v)
}

func cmdRun(args []string) {
	fs := flag.NewFlagSet("run", flag.ExitOnError)
	companiesPath := fs.String("companies", "companies.json", "company list")
	configPath := fs.String("config", "config.json", "filters and limits")
	statePath := fs.String("state", "state/seen.json", "seen-jobs state file")
	reportPath := fs.String("report", "state/last_run.txt", "where to write the report")
	only := fs.String("only", "", "check just this company (for testing)")
	dry := fs.Bool("dry", false, "print the report, don't mail or save state")
	fs.Parse(args)

	var companies []Company
	must(readJSON(*companiesPath, &companies))
	var cfg Config
	must(readJSON(*configPath, &cfg))
	if *only != "" {
		var keep []Company
		for _, c := range companies {
			if c.Name == *only {
				keep = append(keep, c)
			}
		}
		companies = keep
	}

	st, err := loadState(*statePath)
	must(err)
	firstRun := len(st.Seen) == 0

	f := &Fetcher{
		Client:   &http.Client{Timeout: time.Duration(max(cfg.TimeoutSeconds, 10)) * time.Second},
		MaxPages: cfg.MaxPages,
		Query:    cfg.DefaultQuery,
	}
	results := fetchAll(f, companies, max(cfg.Concurrency, 1))

	now := time.Now()
	today := now.UTC().Format("2006-01-02")
	var newJobs []Job
	for _, r := range results {
		if r.Err != nil {
			fmt.Fprintf(os.Stderr, "FAIL %-28s %s: %v\n", r.Company.Name, r.Company.Source, r.Err)
			continue
		}
		matched := 0
		for _, j := range r.Jobs {
			if !cfg.Filters.KeepAt(j, now) {
				continue
			}
			matched++
			k := j.Key()
			e, seen := st.Seen[k]
			if !seen {
				newJobs = append(newJobs, j)
				e = SeenEntry{First: today, Title: j.Title}
			}
			e.Last = today
			st.Seen[k] = e
		}
		fmt.Fprintf(os.Stderr, "ok   %-28s %4d roles, %3d match (%s)\n", r.Company.Name, len(r.Jobs), matched, r.Took.Round(time.Millisecond))
	}
	sort.Slice(newJobs, func(i, k int) bool {
		if newJobs[i].Company != newJobs[k].Company {
			return newJobs[i].Company < newJobs[k].Company
		}
		return newJobs[i].Title < newJobs[k].Title
	})

	subject, body := buildReport(newJobs, results, firstRun, now)
	if *dry {
		fmt.Println(subject)
		fmt.Println(body)
		return
	}
	must(os.WriteFile(*reportPath, []byte(subject+"\n\n"+body), 0o644))
	if len(newJobs) > 0 {
		sent, err := sendMail(subject, body)
		if err != nil {
			// Don't save state, so the same roles are mailed next run.
			fmt.Fprintln(os.Stderr, "mail failed:", err)
			os.Exit(1)
		}
		if !sent {
			fmt.Println("SMTP not configured; report follows")
			fmt.Println(subject)
			fmt.Println(body)
		}
	}
	st.prune(now, 90)
	must(st.save(*statePath))
	fmt.Fprintf(os.Stderr, "%d new matching roles\n", len(newJobs))
}

func fetchAll(f *Fetcher, companies []Company, workers int) []Result {
	results := make([]Result, len(companies))
	idx := make(chan int)
	var wg sync.WaitGroup
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range idx {
				c := companies[i]
				ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
				start := time.Now()
				jobs, err := f.Fetch(ctx, c)
				cancel()
				results[i] = Result{Company: c, Jobs: jobs, Err: err, Took: time.Since(start)}
			}
		}()
	}
	for i := range companies {
		idx <- i
	}
	close(idx)
	wg.Wait()
	return results
}

func must(err error) {
	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}
