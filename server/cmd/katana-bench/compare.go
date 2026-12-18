package main

import (
	"errors"
	"flag"
	"fmt"
	"os"
)

// compareCmd compares two `go test -bench` outputs run on the same machine and
// exits 3 if any benchmark's median got slower by more than the threshold.
// CI runs the base and the change back to back on one runner, so machine
// differences cancel out.
func compareCmd(args []string) error {
	fs := flag.NewFlagSet("compare", flag.ExitOnError)
	threshold := fs.Float64("threshold", 10, "slowdown in percent that fails")
	fs.Parse(args)
	if fs.NArg() != 2 {
		return errors.New("usage: katana-bench compare [-threshold 10] OLD.txt NEW.txt")
	}
	old, err := readBench(fs.Arg(0))
	if err != nil {
		return err
	}
	cur, err := readBench(fs.Arg(1))
	if err != nil {
		return err
	}
	if len(old) == 0 {
		fmt.Println("no baseline results: nothing to compare against")
		return nil
	}
	base := map[string]Micro{}
	for _, m := range old {
		base[m.Name] = m
	}
	slow := 0
	fmt.Printf("%-16s %14s %14s %8s\n", "benchmark", "base ns/op", "new ns/op", "change")
	for _, m := range cur {
		b, ok := base[m.Name]
		if !ok {
			fmt.Printf("%-16s %14s %14.1f %8s\n", m.Name, "new", m.MedianNsPerOp, "")
			continue
		}
		change := (m.MedianNsPerOp/b.MedianNsPerOp - 1) * 100
		flag := ""
		if change > *threshold {
			flag = "  SLOWER"
			slow++
		}
		fmt.Printf("%-16s %14.1f %14.1f %+7.1f%%%s\n", m.Name, b.MedianNsPerOp, m.MedianNsPerOp, change, flag)
	}
	if slow > 0 {
		fmt.Printf("%d benchmark(s) more than %.0f%% slower than the base\n", slow, *threshold)
		return exitCode(3)
	}
	return nil
}

func readBench(path string) ([]Micro, error) {
	f, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return parseBench(f), nil
}
