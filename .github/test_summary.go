//go:build ignore

// Command test_summary reads `go test -json` events on stdin, echoes the
// regular test output, and finishes with a pass/fail/skip summary plus a
// skip report grouped by the reason each test passed to t.Skip.
// It exits non-zero when any package or test failed.
package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"regexp"
	"sort"
	"strings"
)

type event struct {
	Action  string
	Package string
	Test    string
	Output  string
}

var fileLine = regexp.MustCompile(`^[A-Za-z0-9_.\-]+\.go:\d+: `)

func main() {
	sc := bufio.NewScanner(os.Stdin)
	sc.Buffer(make([]byte, 1<<20), 64<<20)

	lastMsg := map[string]string{}
	byReason := map[string][]string{}
	var failed []string
	pass, fail, skip, pkgOK, pkgFail, pkgNoTests := 0, 0, 0, 0, 0, 0

	for sc.Scan() {
		line := sc.Bytes()
		var e event
		if err := json.Unmarshal(line, &e); err != nil || e.Action == "" {
			fmt.Println(string(line))
			continue
		}
		if e.Output != "" {
			fmt.Print(e.Output)
		}
		key := e.Package + " " + e.Test
		switch e.Action {
		case "output":
			if e.Test != "" {
				t := strings.TrimSpace(e.Output)
				// Only t.Log/t.Skip lines ("file.go:N: msg") carry the reason;
				// continuation lines of multi-line logs (e.g. sshd output) do not.
				// A t.Skip message wins over anything logged after it (for
				// example sshd output dumped from a t.Cleanup).
				if fileLine.MatchString(t) && !strings.Contains(strings.ToLower(lastMsg[key]), "skip") {
					lastMsg[key] = fileLine.ReplaceAllString(t, "")
				}
			}
		case "pass":
			if e.Test == "" {
				pkgOK++
			} else {
				pass++
			}
		case "fail":
			if e.Test == "" {
				pkgFail++
				failed = append(failed, e.Package)
			} else {
				fail++
				failed = append(failed, e.Package+" "+e.Test)
			}
		case "skip":
			if e.Test == "" {
				pkgNoTests++
				continue
			}
			skip++
			reason := lastMsg[key]
			for name := e.Test; reason == "" && strings.Contains(name, "/"); {
				name = name[:strings.LastIndex(name, "/")]
				reason = lastMsg[e.Package+" "+name]
			}
			if reason == "" {
				reason = "(t.Skip called without a message)"
			}
			short := strings.TrimPrefix(e.Package, "golang.org/x/crypto/")
			byReason[reason] = append(byReason[reason], short+"."+e.Test)
		}
	}
	if err := sc.Err(); err != nil {
		fmt.Fprintln(os.Stderr, "reading go test output:", err)
		os.Exit(2)
	}

	fmt.Println()
	fmt.Println("==================== TEST SUMMARY ====================")
	if len(failed) > 0 {
		fmt.Println("FAILED:")
		for _, f := range failed {
			fmt.Println("  " + f)
		}
	}
	fmt.Printf("SKIP REPORT (%d skipped tests, grouped by t.Skip reason):\n", skip)
	if extra := os.Getenv("SEAL_EXCLUDED_TESTS"); extra != "" {
		fmt.Printf("  EXCLUDED via go test -skip (not run): %s\n", extra)
	}
	for _, note := range strings.Split(os.Getenv("SEAL_SKIP_NOTES"), ";") {
		if note = strings.TrimSpace(note); note != "" {
			fmt.Printf("  NOTE: %s\n", note)
		}
	}
	reasons := make([]string, 0, len(byReason))
	for r := range byReason {
		reasons = append(reasons, r)
	}
	sort.Strings(reasons)
	for _, r := range reasons {
		names := byReason[r]
		shown := names
		more := ""
		if len(shown) > 4 {
			shown = shown[:4]
			more = fmt.Sprintf(" ... and %d more", len(names)-4)
		}
		fmt.Printf("  SKIP x%d reason=%q tests: %s%s\n", len(names), r, strings.Join(shown, ", "), more)
	}
	fmt.Printf("packages ok: %d, packages FAIL: %d, packages with no test files: %d\n", pkgOK, pkgFail, pkgNoTests)
	fmt.Printf("tests passed: %d, tests failed: %d, tests skipped: %d\n", pass, fail, skip)
	if fail > 0 || pkgFail > 0 {
		os.Exit(1)
	}
}
