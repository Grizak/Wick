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
	"sort"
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
	ExpectedStdout *string  `json:"expected_stdout"`
	StdoutContains []string `json:"stdout_contains,omitempty"`
	StderrContains []string `json:"stderr_contains,omitempty"`

	Diagnostics []ExpectedDiag `json:"diagnostics,omitempty"`

	TimeoutSeconds int `json:"timeout_seconds,omitempty"` // default 10
}

type Result struct {
	Name   string
	Passed bool
	Output string
}

type Problem struct {
	Name string
	Msg  string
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

func normalizeStdout(stdout string) string {
	return strings.ReplaceAll(stdout, "\r\n", "\n")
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

	var tests []os.DirEntry
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(e.Name(), ".wk") {
			tests = append(tests, e)
		}
	}
	total := len(tests)

	// Collector: the only goroutine that touches failures.
	problems := make(chan Problem)
	failures := make(map[string][]string)
	collected := make(chan struct{})
	go func() {
		defer close(collected)
		for p := range problems {
			failures[p.Name] = append(failures[p.Name], p.Msg)
		}
	}()

	var wg sync.WaitGroup
	sem := make(chan struct{}, workers) // limit concurrency to number of CPUs
	for _, e := range tests {
		wg.Add(1)
		go func(e os.DirEntry) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()

			base := strings.TrimSuffix(e.Name(), ".wk")
			wkFile := filepath.Join(*testDir, base+".wk")
			jsonFile := filepath.Join(*testDir, base+".json")

			spec, err := loadSpec(jsonFile)
			if err != nil {
				problems <- Problem{base, fmt.Sprintf("failed to load spec %s: %v\n", jsonFile, err)}
				return
			}
			if spec.ExpectedStdout == nil {
				problems <- Problem{base, "missing expected_stdout in test spec\n"}
				return
			}

			// Run: <binary> <cmd> <args...> <file> -o /tmp/wick-test/<base>/out
			outDir := filepath.Join(os.TempDir(), "wick-test", base)
			if err := os.MkdirAll(outDir, 0o755); err != nil {
				problems <- Problem{base, fmt.Sprintf("failed to create output directory: %v\n", err)}
				return
			}
			outFile := filepath.Join(outDir, "out")
			if runtime.GOOS == "windows" {
				outFile += ".exe"
			}
			if err := os.Remove(outFile); err != nil && !os.IsNotExist(err) {
				problems <- Problem{base, fmt.Sprintf("failed to remove previous output: %v\n", err)}
				return
			}

			args := append([]string{spec.Cmd}, spec.Args...)
			args = append(args, wkFile, "-o", outFile)

			timeout := spec.TimeoutSeconds
			if timeout == 0 {
				timeout = 10
			}
			ctx, cancel := context.WithTimeout(context.Background(), time.Duration(timeout)*time.Second)
			defer cancel()

			cmd := exec.CommandContext(ctx, *binary, args...)
			cmd.Stdin = strings.NewReader(spec.Stdin)
			out, runErr := cmd.CombinedOutput()
			output := string(out)

			if ctx.Err() == context.DeadlineExceeded {
				problems <- Problem{base, fmt.Sprintf("timed out after %ds\n", timeout)}
				return
			}

			if cmd.ProcessState == nil {
				problems <- Problem{base, fmt.Sprintf("process did not start: %v\ncommand: %q %q\n", runErr, *binary, args)}
				return
			}

			exitCode := cmd.ProcessState.ExitCode()
			if runErr != nil && exitCode == 0 {
				problems <- Problem{base, fmt.Sprintf("command error: %v\noutput:\n%s\n", runErr, output)}
				return
			}

			if exitCode != spec.ExitCode {
				problems <- Problem{base, fmt.Sprintf("expected exit_code %d, got %d\noutput:\n%s\n", spec.ExitCode, exitCode, output)}
				return
			}

			for _, s := range spec.StdoutContains {
				if !strings.Contains(output, s) {
					problems <- Problem{base, fmt.Sprintf("stdout missing %q\noutput:\n%s\n", s, output)}
				}
			}
			for _, s := range spec.StderrContains {
				if !strings.Contains(output, s) {
					problems <- Problem{base, fmt.Sprintf("stderr missing %q\noutput:\n%s\n", s, output)}
				}
			}

			if len(spec.Diagnostics) > 0 {
				matches := diagRe.FindAllStringSubmatch(output, -1)
				if len(matches) != len(spec.Diagnostics) {
					problems <- Problem{base, fmt.Sprintf("expected %d diagnostics, got %d\noutput:\n%s\n", len(spec.Diagnostics), len(matches), output)}
					return
				}
				for i, exp := range spec.Diagnostics {
					m := matches[i]
					// m[1]=line, m[2]=col, m[3]=severity, m[4]=msg
					var line, col int
					fmt.Sscanf(m[1], "%d", &line)
					fmt.Sscanf(m[2], "%d", &col)
					if line != exp.Line || col != exp.Column || m[3] != exp.Severity || !strings.Contains(m[4], exp.Contains) {
						problems <- Problem{base, fmt.Sprintf("diag %d expected %d:%d %s contains %q, got %s:%s %s: %s\n", i, exp.Line, exp.Column, exp.Severity, exp.Contains, m[1], m[2], m[3], m[4])}
					}
				}
			}

			if exitCode == 0 {
				runCtx, runCancel := context.WithTimeout(context.Background(), time.Duration(timeout)*time.Second)
				program := exec.CommandContext(runCtx, outFile)
				var stderr strings.Builder
				program.Stderr = &stderr
				stdout, runErr := program.Output()
				runCancel()

				if runCtx.Err() == context.DeadlineExceeded {
					problems <- Problem{base, fmt.Sprintf("program timed out after %ds\n", timeout)}
					return
				}
				if program.ProcessState == nil {
					problems <- Problem{base, fmt.Sprintf("program did not start: %v\n", runErr)}
					return
				}
				if runErr != nil {
					problems <- Problem{base, fmt.Sprintf("program exited with code %d\nstdout:\n%s\nstderr:\n%s\n", program.ProcessState.ExitCode(), stdout, stderr.String())}
					return
				}
				actualStdout := normalizeStdout(string(stdout))
				if actualStdout != *spec.ExpectedStdout {
					problems <- Problem{base, fmt.Sprintf("expected stdout %q, got %q\n", *spec.ExpectedStdout, actualStdout)}
				}
			}
		}(e)
	}

	wg.Wait()
	close(problems)
	<-collected

	if len(failures) > 0 {
		names := make([]string, 0, len(failures))
		for name := range failures {
			names = append(names, name)
		}
		sort.Strings(names)

		fmt.Printf("%d/%d tests failed:\n", len(failures), total)
		for _, name := range names {
			fmt.Printf("FAIL %s:\n%s\n", name, strings.Join(failures[name], ""))
		}
		os.Exit(1)
	}
	fmt.Printf("All %d tests passed!\n", total)
}
