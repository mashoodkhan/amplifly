// Command demo renders a sample report from made-up data, with no API keys.
//
//	go run ./cmd/demo -out sample-report.html
package main

import (
	"flag"
	"fmt"
	"log"
	"os"
	"time"

	"amplifly/internal/report"
	"amplifly/internal/sample"
)

func main() {
	out := flag.String("out", "sample-report.html", "output HTML file")
	tz := flag.String("tz", "Asia/Kolkata", "timezone")
	flag.Parse()

	loc, err := time.LoadLocation(*tz)
	if err != nil {
		log.Fatal(err)
	}
	// Friday Nov 27 2026, 9 AM -> window Thu Nov 19 – Wed Nov 25
	now := time.Date(2026, 11, 27, 9, 0, 0, 0, loc)
	r, err := sample.Report(now, loc)
	if err != nil {
		log.Fatal(err)
	}
	html, err := report.Render(r, "")
	if err != nil {
		log.Fatal(err)
	}
	if err := os.WriteFile(*out, html, 0o644); err != nil {
		log.Fatal(err)
	}
	fmt.Printf("wrote %s (insights source=%s, dropped=%d)\n", *out, r.Insights.Source, r.Insights.Dropped)
}
