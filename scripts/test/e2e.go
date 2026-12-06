package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"time"
)

type ExpectedDiag struct {
	Line     int    `json:"line"`
	Column   int    `json:"column"`
	Severity string `json:"severity"` // "error" or "warning"
	Contains string `json:"contains"`
}

type Spec struct {
	Cmd  string   `json:"cmd"`
	Args []string `json:"args"`

	Stdin string `json:"stdin,omitempty"`

	ExitCode       int      `json:"exit_code"`
	StdoutContains []string `json:"stdout_contains,omitempty"`
	StderrContains []string `json:"stderr_contains,omitempty"`

	Diagnostics []ExpectedDiag `json:"diagnostics,omitempty"`

	TimeoutSeconds int `json:"timeout_seconds,omitempty"` // default 5
}

type Result struct {
	Name   string
	Passed bool
	Output string
}

func loadSpec(filename string) (Spec, error) {
	var spec Spec
	file, err := os.ReadFile(filename)
	if err != nil {
		return spec, err
	}
	err = json.Unmarshal(file, &spec)
	return spec, err
}

// Matches: file:10:5: error: expected ;
// Also matches: file:10:5: warning: unused variable
var diagRe = regexp.MustCompile(`(?m)^.*:(\d+):(\d+): (warning|error): (.*)$`)

func main() {
	workers := runtime.NumCPU()

	binary := flag.String("binary", "", "path to wick binary")
	testDir := flag.String("testDir", "tests/", "path to the tests")
	flag.Parse()

	if *binary == "" {
		fmt.Fprintln(os.Stderr, "missing --binary flag")
		os.Exit(2)
	}

	entries, err := os.ReadDir(*testDir)
	if err != nil {
		fmt.Fprintf(os.Stderr, "failed to read test dir %s: %v\n", *testDir, err)
		os.Exit(2)
	}

	result := make(chan []Result, len(entries))
	var wg sync.WaitGroup
	sum := make(chan struct{}, workers) // limit concurrency to number of CPUs
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".wk") {
			continue
		}

		wg.Add(1)
		go func(e os.DirEntry) {
			defer wg.Done()
			sum <- struct{}{}
			defer func() { <-sum }()
			base := strings.TrimSuffix(e.Name(), ".wk")
			wkFile := filepath.Join(*testDir, base+".wk")
			jsonFile := filepath.Join(*testDir, base+".json")

			spec, err := loadSpec(jsonFile)
			if err != nil {
				result <- []Result{{Name: base, Passed: false, Output: fmt.Sprintf("FAIL %s: failed to load spec %s: %v\n", base, jsonFile, err)}}
				return
			}

			// Run: <binary> <cmd> <args...> <file> -o /tmp/wick-test/<base>
			outDir := filepath.Join(os.TempDir(), "wick-test", base)
			_ = os.MkdirAll(outDir, 0o755)
			outFile := filepath.Join(outDir, "out")

			args := append([]string{spec.Cmd}, spec.Args...)
			args = append(args, wkFile, "-do", outFile)

			timeout := spec.TimeoutSeconds
			if timeout == 0 {
				timeout = 5
			}
			ctx, cancel := context.WithTimeout(context.Background(), time.Duration(timeout)*time.Second)

			cmd := exec.CommandContext(ctx, *binary, args...)
			cmd.Stdin = strings.NewReader(spec.Stdin)
			out, runErr := cmd.CombinedOutput()

			if ctx.Err() == context.DeadlineExceeded {
				cancel()
				result <- []Result{{Name: base, Passed: false, Output: fmt.Sprintf("FAIL %s: timed out after %ds\n", base, timeout)}}
				return
			}
			cancel()

			if cmd.ProcessState == nil {
				result <- []Result{{Name: base, Passed: false, Output: fmt.Sprintf("FAIL %s: process did not start: %v\ncommand: %q %q\n", base, runErr, *binary, args)}}
				return
			}

			exitCode := cmd.ProcessState.ExitCode()
			if runErr != nil && exitCode == 0 {
				result <- []Result{{Name: base, Passed: false, Output: fmt.Sprintf("FAIL %s: command error: %v\noutput:\n%s\n", base, runErr, out)}}
				return
			}

			// Check exit code
			if exitCode != spec.ExitCode {
				result <- []Result{{Name: base, Passed: false, Output: fmt.Sprintf("FAIL %s: expected exit_code %d, got %d\noutput:\n%s\n", base, spec.ExitCode, exitCode, string(out))}}
				return
			}

			// Check stdout / stderr contains
			output := string(out)
			pass := true
			for _, s := range spec.StdoutContains {
				if !strings.Contains(output, s) {
					result <- []Result{{Name: base, Passed: false, Output: fmt.Sprintf("FAIL %s: stdout missing %q\noutput:\n%s\n", base, s, output)}}
					pass = false
				}
			}
			for _, s := range spec.StderrContains {
				if !strings.Contains(output, s) {
					result <- []Result{{Name: base, Passed: false, Output: fmt.Sprintf("FAIL %s: stderr missing %q\noutput:\n%s\n", base, s, output)}}
					pass = false
				}
			}

			// Check structured diagnostics via regex
			if len(spec.Diagnostics) > 0 {
				matches := diagRe.FindAllStringSubmatch(output, -1)
				if len(matches) != len(spec.Diagnostics) {
					result <- []Result{{Name: base, Passed: false, Output: fmt.Sprintf("FAIL %s: expected %d diagnostics, got %d\noutput:\n%s\n", base, len(spec.Diagnostics), len(matches), output)}}
					pass = false
				} else {
					for i, exp := range spec.Diagnostics {
						m := matches[i]
						// m[1]=line, m[2]=col, m[3]=severity, m[4]=msg
						var line, col int
						fmt.Sscanf(m[1], "%d", &line)
						fmt.Sscanf(m[2], "%d", &col)
						if line != exp.Line || col != exp.Column || m[3] != exp.Severity || !strings.Contains(m[4], exp.Contains) {
							result <- []Result{{Name: base, Passed: false, Output: fmt.Sprintf("FAIL %s: diag %d expected %d:%d %s contains %q, got %s:%s %s: %s\n", base, i, exp.Line, exp.Column, exp.Severity, exp.Contains, m[1], m[2], m[3], m[4])}}
							pass = false
						}
					}
				}
			}

			if !pass {
				result <- []Result{{Name: base, Passed: false, Output: fmt.Sprintf("FAIL %s: test failed\n", base)}}
				return
			}
		}(e)
	}

	wg.Wait()

	close(result)
	close(sum)

	// Print results
	var failed []Result
	for r := range result {
		for _, res := range r {
			if !res.Passed {
				failed = append(failed, res)
			}
		}
	}

	if len(failed) > 0 {
		fmt.Printf("%d/%d tests failed:\n", len(failed), len(entries))
		for _, f := range failed {
			fmt.Println(f.Output)
		}
		os.Exit(1)
	} else {
		fmt.Printf("All %d tests passed!\n", len(entries))
	}
}
