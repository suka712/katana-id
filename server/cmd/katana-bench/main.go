// katana-bench measures KatanaID and records every run as a dated result file.
//
//	katana-bench keys    -dir DIR                  make a signing key and its JWKS for a test verifier
//	katana-bench http    -keys DIR -url URL ...    open-loop load against an HTTP verify endpoint
//	katana-bench issue   -db URL -url URL ...      open-loop load against the token exchange
//	katana-bench micro   ...                       run the Go micro benchmarks and record them
//	katana-bench revoke  -verifiers 50 ...         time a revocation's reach to a fleet of verifiers
//	katana-bench audit   -clickhouse URL ...       audit events through NATS into ClickHouse: rate, loss, lag
//	katana-bench report                            rebuild the results table in bench/README.md
//	katana-bench compare OLD NEW                   exit 3 if NEW is over -threshold % slower (CI)
//
// See bench/README.md.
package main

import (
	"fmt"
	"os"
)

func main() {
	if len(os.Args) < 2 {
		usage()
	}
	cmds := map[string]func([]string) error{
		"keys":    keysCmd,
		"http":    httpCmd,
		"issue":   issueCmd,
		"micro":   microCmd,
		"report":  reportCmd,
		"compare": compareCmd,
		"revoke":  revokeCmd,
		"audit":   auditCmd,
		// one verifier of revoke's fleet, started by revoke itself
		"fleet-member": fleetMemberCmd,
		// audit's own processes, started by audit itself
		"audit-emit":   auditEmitCmd,
		"audit-nats":   auditNATSCmd,
		"audit-ingest": auditIngestCmd,
	}
	run, ok := cmds[os.Args[1]]
	if !ok {
		usage()
	}
	if err := run(os.Args[2:]); err != nil {
		fmt.Fprintln(os.Stderr, "katana-bench:", err)
		if code, ok := err.(exitCode); ok {
			os.Exit(int(code))
		}
		os.Exit(1)
	}
}

func usage() {
	fmt.Fprintln(os.Stderr, "usage: katana-bench keys|http|issue|micro|revoke|audit|report|compare [flags]   (see bench/README.md)")
	os.Exit(2)
}

// exitCode ends the program with a code other than 1.
type exitCode int

func (e exitCode) Error() string { return fmt.Sprintf("exit %d", int(e)) }
