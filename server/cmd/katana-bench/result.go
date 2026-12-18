package main

import (
	"github.com/HdrHistogram/hdrhistogram-go"

	"gitlab.com/nauri/katana-id/server/benchfmt"
)

// The result file format lives in benchfmt, shared with bench/policy.
type (
	Result          = benchfmt.Result
	Micro           = benchfmt.Micro
	HTTPStats       = benchfmt.HTTPStats
	RevocationStats = benchfmt.RevocationStats
	LatencySummary  = benchfmt.LatencySummary
)

func newResult(kind, label string) (*Result, error) { return benchfmt.New(kind, label) }

func repoRoot() (string, error) { return benchfmt.RepoRoot() }

func summarize(h *hdrhistogram.Histogram) LatencySummary { return benchfmt.Summarize(h) }
