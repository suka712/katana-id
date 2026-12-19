package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"gitlab.com/nauri/katana-id/server/benchfmt"
)

const (
	tableStart = "<!-- results:start -->"
	tableEnd   = "<!-- results:end -->"
)

var benchNames = map[string]string{
	"VerifyCached": "Cached token checks, in-process",
	"VerifyCold":   "Cold token checks (signature), in-process",
	"Issue":        "Token signing, in-process",
}

// reportCmd rebuilds the results table in bench/README.md from the result files.
func reportCmd(args []string) error {
	fs := flag.NewFlagSet("report", flag.ExitOnError)
	dir := fs.String("results", "", "results directory (default <repo>/bench/results)")
	readme := fs.String("readme", "", "file with the table markers (default <repo>/bench/README.md)")
	fs.Parse(args)
	root, err := repoRoot()
	if err != nil {
		return err
	}
	if *dir == "" {
		*dir = filepath.Join(root, "bench", "results")
	}
	if *readme == "" {
		*readme = filepath.Join(root, "bench", "README.md")
	}

	files, err := filepath.Glob(filepath.Join(*dir, "*.json"))
	if err != nil {
		return err
	}
	var results []Result
	for _, f := range files {
		data, err := os.ReadFile(f)
		if err != nil {
			return err
		}
		var r Result
		if err := json.Unmarshal(data, &r); err != nil {
			return fmt.Errorf("%s: %w", f, err)
		}
		results = append(results, r)
	}
	slices.SortFunc(results, func(a, b Result) int { return b.Date.Compare(a.Date) }) // newest first

	var t strings.Builder
	t.WriteString("| Date (UTC) | Label | Machine | Test | Result | Latency p50 / p99 / p99.9 | Commit |\n")
	t.WriteString("|---|---|---|---|---|---|---|\n")
	for _, r := range results {
		mach := r.Machine.CPU
		if r.Machine.Instance != "" {
			mach = r.Machine.Instance + " " + r.Machine.Region
		}
		mach = fmt.Sprintf("%s, %d cores", mach, r.Machine.Cores)
		commit := r.Commit
		if r.Dirty {
			commit += " (modified)"
		}
		row := func(test, result, latency string) {
			fmt.Fprintf(&t, "| %s | %s | %s | %s | %s | %s | `%s` |\n", r.Date.Format("2006-01-02 15:04"), r.Label, mach, test, result, latency, commit)
		}
		switch {
		case r.Kind == "micro":
			for _, m := range r.Micro {
				name := benchNames[m.Name]
				if name == "" {
					name = m.Name
				}
				unit := "checks/s"
				if m.Name == "Issue" {
					unit = "tokens/s"
				}
				row(name, fmt.Sprintf("**%s %s** (median of %d)%s", human(m.PerSecond), unit, m.Runs, cost(r.Machine, m.PerSecond, unit)), "")
			}
		case r.Policy != nil:
			pl := r.Policy
			var best *benchfmt.EngineStats // OPA at its fastest (p50, the steady figure): the baseline to beat
			for i, e := range pl.Engines {
				if strings.HasPrefix(e.Name, "OPA") && (best == nil || e.LatencyNS.P50 < best.LatencyNS.P50) {
					best = &pl.Engines[i]
				}
			}
			for _, e := range pl.Engines {
				result := fmt.Sprintf("**%s decisions/s** on all cores", human(e.PerSecond))
				if best != nil && !strings.HasPrefix(e.Name, "OPA") {
					result += fmt.Sprintf("; **%.0fx** faster than %s at p50", float64(best.LatencyNS.P50)/float64(max(e.LatencyNS.P50, 1)), best.Name)
				}
				l := e.LatencyNS
				row(fmt.Sprintf("Policy decision, %d rules: %s", pl.Rules, e.Name), result,
					fmt.Sprintf("%s / **%s** / %s", micros(l.P50), micros(l.P99), micros(l.P999)))
			}
		case r.Revocation != nil:
			rv := r.Revocation
			result := fmt.Sprintf("**all %d by %s** at p99, %d of %d reports missing", rv.Verifiers, ms(rv.FleetUS.P99), rv.Missing, rv.Expected)
			if rv.NotRefused > 0 {
				result += fmt.Sprintf(", %d NOT REFUSED", rv.NotRefused)
			}
			l := rv.PerVerifierUS
			row(fmt.Sprintf("Revocation reach: %s revocations at %d/s to %d verifiers (per verifier)", human(float64(rv.Revocations)), rv.Rate, rv.Verifiers),
				result, fmt.Sprintf("%s / **%s** / %s", ms(l.P50), ms(l.P99), ms(l.P999)))
		case r.Audit != nil && r.Audit.IngestAfter:
			a := r.Audit
			row(fmt.Sprintf("Audit ingest alone: a backlog of %s events on NATS, drained into ClickHouse", human(float64(a.Sent))),
				fmt.Sprintf("**%s events/s**, %d lost, %d duplicated", human(float64(a.Unique)/a.DrainSeconds), a.Lost, a.Duplicates), "–")
		case r.Audit != nil:
			a := r.Audit
			// Lost counts every event not stored; those the emitters dropped
			// when the stream was full were counted as they went. Anything
			// else missing is unaccounted for: a bug.
			unaccounted := a.Lost - min(a.Lost, a.Dropped)
			result := fmt.Sprintf("**%s of %s stored**, %s dropped by emitters (stream full), %d unaccounted, %d duplicated; %s stored/s",
				human(float64(a.Unique)), human(float64(a.Sent)), human(float64(a.Dropped)), unaccounted, a.Duplicates, human(a.StoredPerSecond))
			if a.Dropped == 0 {
				result = fmt.Sprintf("**%s of %s stored**, %d lost, %d duplicated; %s stored/s", human(float64(a.Unique)), human(float64(a.Sent)), a.Lost, a.Duplicates, human(a.StoredPerSecond))
			}
			if a.SentPerSecond < 0.97*float64(a.Rate) {
				result += fmt.Sprintf("; the emitters managed only %s/s", human(a.SentPerSecond))
			}
			l := a.LagUS
			row(fmt.Sprintf("Audit ingest: %s events/s for %s from %d emitters, through NATS on disk into ClickHouse (lag from Emit to stored)", human(float64(a.Rate)), a.Duration, a.Emitters),
				result, fmt.Sprintf("%s / **%s** / %s", ms(l.P50), ms(l.P99), ms(l.P999)))
		case r.HTTP != nil:
			h := r.HTTP
			l := h.LatencyUS
			result := fmt.Sprintf("**%s req/s**, %d failed", human(h.Achieved), h.Failed)
			if h.Achieved < 0.97*float64(h.TargetRate) {
				// The rate wasn't kept up, so the latency is mostly queueing: say so.
				result = fmt.Sprintf("overloaded: %s req/s of %s asked, %d failed", human(h.Achieved), human(float64(h.TargetRate)), h.Failed)
			}
			what, unit := "Verify over HTTP", "checks"
			if r.Kind == "http-issue" {
				what, unit = "Token issue over HTTP (grant lookup, then signing)", "tokens"
			}
			if h.Achieved >= 0.97*float64(h.TargetRate) {
				result += cost(r.Machine, h.Achieved, unit)
			}
			row(fmt.Sprintf("%s at %s req/s for %s", what, human(float64(h.TargetRate)), h.Duration),
				result, fmt.Sprintf("%s / **%s** / %s", ms(l.P50), ms(l.P99), ms(l.P999)))
		}
	}

	data, err := os.ReadFile(*readme)
	if err != nil {
		return err
	}
	doc := string(data)
	i, j := strings.Index(doc, tableStart), strings.Index(doc, tableEnd)
	if i < 0 || j < i {
		return errors.New("the README has no results markers")
	}
	doc = doc[:i+len(tableStart)] + "\n" + t.String() + doc[j:]
	if err := os.WriteFile(*readme, []byte(doc), 0o644); err != nil {
		return err
	}
	fmt.Printf("%d results into %s\n", len(results), *readme)
	return nil
}

// cost says what a billion operations cost at perSecond on this machine,
// when its price is known: for HTTP runs, on one machine of the type the
// server ran on (the load generator's, the same type, is not counted).
func cost(m benchfmt.Machine, perSecond float64, unit string) string {
	c := benchfmt.CostPerBillion(m.PricePerHour, perSecond)
	if c == 0 {
		return ""
	}
	unit = strings.TrimSuffix(strings.TrimSuffix(unit, "/s"), "s")
	return fmt.Sprintf("; **$%s per billion %ss** at $%.4f an hour", money(c), unit, m.PricePerHour)
}

// money keeps three significant figures, however small.
func money(usd float64) string {
	switch {
	case usd >= 100:
		return fmt.Sprintf("%.0f", usd)
	case usd >= 10:
		return fmt.Sprintf("%.1f", usd)
	case usd >= 1:
		return fmt.Sprintf("%.2f", usd)
	}
	return strconv.FormatFloat(usd, 'f', 2-int(math.Floor(math.Log10(usd))), 64) // 0.0183, 0.000412
}

// micros formats nanoseconds as microseconds.
func micros(ns int64) string { return fmt.Sprintf("%.2f µs", float64(ns)/1000) }

func ms(us int64) string {
	if us >= 1_000_000 {
		return fmt.Sprintf("%.1f s", float64(us)/1e6)
	}
	return fmt.Sprintf("%.2f ms", float64(us)/1000)
}
