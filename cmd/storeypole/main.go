package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"go/parser"
	"go/token"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/bradwestness/storeypole"
	"github.com/bradwestness/storeypole/internal/specfile"
)

const usage = "usage: storeypole generate [-check] <file.go.v.md>\n       storeypole parse [-json] <file.v.md>\n       storeypole verify [-json] [-z3 path] [-attestations file] <file.go.v.md | directory>..."

// Usage errors include the literal command synopsis, including its variadic argument.
var errUsage = errors.New(usage) //nolint:staticcheck // ST1005 is intended for prose errors.

func main() {
	if err := run(os.Args[1:], os.Stdout, os.Stderr); err != nil {
		fmt.Fprintln(os.Stderr, "storeypole:", err)
		os.Exit(1)
	}
}

func run(args []string, stdout, stderr io.Writer) error {
	if len(args) == 1 && (args[0] == "help" || args[0] == "-h" || args[0] == "--help") {
		_, err := fmt.Fprintln(stderr, usage)
		return err
	}
	if len(args) > 0 && args[0] == "verify" {
		return verify(args[1:], stdout, stderr)
	}
	if len(args) > 0 && args[0] == "parse" {
		return parseSpec(args[1:], stdout, stderr)
	}
	if len(args) == 0 || args[0] != "generate" {
		return errUsage
	}
	flags := flag.NewFlagSet("generate", flag.ContinueOnError)
	flags.SetOutput(stderr)
	flags.Usage = func() {
		_, _ = fmt.Fprintln(stderr, usage)
		flags.PrintDefaults()
	}
	check := flags.Bool("check", false, "report stale tests without writing files")
	if err := flags.Parse(args[1:]); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if flags.NArg() != 1 {
		return errUsage
	}
	return generate(flags.Arg(0), *check)
}

func parseSpec(args []string, stdout, stderr io.Writer) error {
	flags := flag.NewFlagSet("parse", flag.ContinueOnError)
	flags.SetOutput(stderr)
	flags.Usage = func() { _, _ = fmt.Fprintln(stderr, usage) }
	asJSON := flags.Bool("json", true, "write a VerifiedMark v0.2 AST JSON document")
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if !*asJSON || flags.NArg() != 1 {
		return errUsage
	}
	path := flags.Arg(0)
	report, err := parsePath(path)
	if err != nil {
		return err
	}
	for i := range report.Diagnostics {
		report.Diagnostics[i].Spec = filepath.ToSlash(path)
	}
	encoder := json.NewEncoder(stdout)
	encoder.SetIndent("", "  ")
	if err := encoder.Encode(report); err != nil {
		return err
	}
	if !report.Passed {
		return errors.New("parse failed")
	}
	return nil
}

func parsePath(path string) (storeypole.ASTReport, error) {
	goSpec := strings.HasSuffix(path, ".go.v.md")
	manifest := specfile.IsManifest(filepath.Base(path))
	if goSpec && !manifest {
		return storeypole.ParseGoFile(path), nil
	}
	input, err := os.ReadFile(path)
	if err != nil {
		return storeypole.ASTReport{}, err
	}
	if goSpec {
		return storeypole.ParseManifest(bytes.NewReader(input)), nil
	}
	return storeypole.ParseCore(bytes.NewReader(input)), nil
}

func verify(args []string, stdout, stderr io.Writer) error {
	flags := flag.NewFlagSet("verify", flag.ContinueOnError)
	flags.SetOutput(stderr)
	flags.Usage = func() {
		_, _ = fmt.Fprintln(stderr, usage)
		flags.PrintDefaults()
	}
	asJSON := flags.Bool("json", false, "write a VerifiedMark v0.2 JSON report")
	z3 := flags.String("z3", "z3", "Z3 executable or absolute path")
	attestations := flags.String("attestations", "", "optional VerifiedMark v0.2 attestation bundle file")
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if flags.NArg() == 0 {
		return errUsage
	}
	report := storeypole.Verify(context.Background(), flags.Args(), storeypole.VerifyOptions{Z3: *z3, Attestations: *attestations})
	if *asJSON {
		encoder := json.NewEncoder(stdout)
		encoder.SetIndent("", "  ")
		if err := encoder.Encode(report); err != nil {
			return err
		}
	} else if err := writeVerificationReport(stdout, stderr, report); err != nil {
		return err
	}
	if !report.Passed {
		return errors.New("verification failed")
	}
	return nil
}

func writeVerificationReport(stdout, stderr io.Writer, report storeypole.Report) error {
	if _, err := fmt.Fprintf(stdout, "%s %d spec(s), %d proof obligations, %d examples.\n", report.Message, report.Summary.Specs, report.Summary.Proofs, report.Summary.Examples); err != nil {
		return err
	}
	for _, diagnostic := range report.Diagnostics {
		if _, err := fmt.Fprintf(stderr, "%s:%d: %s: %s\n", diagnostic.Spec, diagnostic.Line, diagnostic.Stage, diagnostic.Message); err != nil {
			return err
		}
	}
	return nil
}

func generate(path string, check bool) error {
	stem, ok := strings.CutSuffix(path, ".go.v.md")
	if !ok || filepath.Base(path) == ".go.v.md" || strings.HasSuffix(stem, "_test") {
		return fmt.Errorf("%s: expected a .go.v.md specification paired with a production Go file", path)
	}
	sourcePath := stem + ".go"
	source, err := parser.ParseFile(token.NewFileSet(), sourcePath, nil, parser.PackageClauseOnly)
	if err != nil {
		return fmt.Errorf("read paired Go package: %w", err)
	}
	var generated bytes.Buffer
	if err := storeypole.GenerateFile(&generated, source.Name.Name, path); err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	return update(stem+"_storeypole_test.go", generated.Bytes(), check)
}

func update(path string, source []byte, check bool) error {
	existing, err := os.ReadFile(path)
	if err == nil && bytes.Equal(existing, source) {
		return nil
	}
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if check {
		return fmt.Errorf("%s: generated tests are missing or stale", path)
	}
	marker, _, _ := bytes.Cut(source, []byte("\n"))
	firstLine, _, _ := bytes.Cut(existing, []byte("\n"))
	if err == nil && !bytes.Equal(firstLine, marker) {
		return fmt.Errorf("%s: refusing to overwrite a file without the storeypole generator marker", path)
	}
	return replaceFile(path, source)
}

func replaceFile(path string, source []byte) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), ".storeypole-*")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(tmp.Name()) }()
	_, writeErr := tmp.Write(source)
	if err := errors.Join(writeErr, tmp.Close()); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}
