package e2e

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"testing"

	// Used only by a README program; imported to keep it in go.mod.
	_ "go.opentelemetry.io/otel/exporters/stdout/stdoutmetric"
)

var readmeProgram = regexp.MustCompile("(?s)```go\n(package main\n.*?)```")

func TestREADMEProgramsCompile(t *testing.T) {
	readme, err := os.ReadFile("../README.md")
	if err != nil {
		t.Fatalf("reading README: %v", err)
	}

	programs := readmeProgram.FindAllSubmatch(readme, -1)
	if len(programs) == 0 {
		t.Fatal("README contains no complete Go programs")
	}

	for i, program := range programs {
		t.Run(fmt.Sprintf("program_%d", i+1), func(t *testing.T) {
			dir := t.TempDir()
			file := filepath.Join(dir, "main.go")
			if err := os.WriteFile(file, program[1], 0o600); err != nil {
				t.Fatalf("writing program: %v", err)
			}

			build := exec.CommandContext(t.Context(), "go", "build", "-o", filepath.Join(dir, "program"), file)
			if output, err := build.CombinedOutput(); err != nil {
				t.Fatalf("go build: %v\n%s", err, output)
			}
		})
	}
}
