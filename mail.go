package main

import (
	"fmt"
	"net/smtp"
	"os"
	"sort"
	"strings"
	"time"
)

func buildReport(newJobs []Job, results []Result, firstRun bool, now time.Time) (subject, body string) {
	date := now.In(ist()).Format("Jan 2, 3:04 PM")
	if firstRun {
		subject = fmt.Sprintf("Job watch: %d matching roles (first run, %s IST)", len(newJobs), date)
	} else {
		subject = fmt.Sprintf("Job watch: %d new roles (%s IST)", len(newJobs), date)
	}
	var b strings.Builder
	if len(newJobs) == 0 {
		b.WriteString("No new matching roles this run.\n\n")
	}
	byCo := map[string][]Job{}
	var cos []string
	for _, j := range newJobs {
		if _, ok := byCo[j.Company]; !ok {
			cos = append(cos, j.Company)
		}
		byCo[j.Company] = append(byCo[j.Company], j)
	}
	sort.Strings(cos)
	for _, c := range cos {
		fmt.Fprintf(&b, "== %s ==\n", c)
		for _, j := range byCo[c] {
			fmt.Fprintf(&b, "- %s | %s", j.Title, j.Location)
			if j.Posted != "" {
				fmt.Fprintf(&b, " | posted %s", shortDate(j.Posted))
			}
			fmt.Fprintf(&b, "\n  %s\n", j.URL)
		}
		b.WriteString("\n")
	}
	ok, failed, total := 0, 0, 0
	var errs []string
	for _, r := range results {
		if r.Err != nil {
			failed++
			errs = append(errs, fmt.Sprintf("- %s (%s): %v", r.Company.Name, r.Company.Source, r.Err))
		} else {
			ok++
			total += len(r.Jobs)
		}
	}
	fmt.Fprintf(&b, "Checked %d companies: %d ok (%d open roles read), %d failed.\n", len(results), ok, total, failed)
	if len(errs) > 0 {
		sort.Strings(errs)
		b.WriteString("\nFailed sources (fix these entries in companies.json or run discover):\n")
		b.WriteString(strings.Join(errs, "\n"))
		b.WriteString("\n")
	}
	return subject, b.String()
}

func shortDate(s string) string {
	if len(s) >= 10 && s[4] == '-' {
		return s[:10]
	}
	return s
}

func ist() *time.Location {
	loc, err := time.LoadLocation("Asia/Kolkata")
	if err != nil {
		return time.FixedZone("IST", 5*3600+1800)
	}
	return loc
}

// sendMail sends via SMTP (Gmail by default). Returns false when SMTP is not configured.
func sendMail(subject, body string) (bool, error) {
	user := os.Getenv("SMTP_USER")
	pass := os.Getenv("SMTP_PASS")
	if user == "" || pass == "" {
		return false, nil
	}
	to := os.Getenv("MAIL_TO")
	if to == "" {
		to = user
	}
	host := envOr("SMTP_HOST", "smtp.gmail.com")
	port := envOr("SMTP_PORT", "587")
	msg := strings.Join([]string{
		"From: " + user,
		"To: " + to,
		"Subject: " + subject,
		"MIME-Version: 1.0",
		"Content-Type: text/plain; charset=UTF-8",
		"",
		body,
	}, "\r\n")
	auth := smtp.PlainAuth("", user, pass, host)
	return true, smtp.SendMail(host+":"+port, auth, user, strings.Split(to, ","), []byte(msg))
}

func envOr(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}
