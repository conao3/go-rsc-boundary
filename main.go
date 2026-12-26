package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

type Config struct {
	Directives       []string
	SearchExtensions []string
	MaxReadBytes     int64
}

func DefaultConfig() *Config {
	return &Config{
		Directives:       []string{"'use client'", "\"use client\""},
		SearchExtensions: []string{".tsx", ".ts", ".jsx", ".js"},
		MaxReadBytes:     4096,
	}
}

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("go-rsc-boundary", flag.ContinueOnError)
	flags.SetOutput(stderr)
	path := flags.String("path", ".", "path to scan")
	verbose := flags.Bool("v", false, "verbose output")
	failOnFindings := flags.Bool("fail-on-findings", false, "exit with status 1 when matches are found")
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}

	scan := scanState{
		config:     DefaultConfig(),
		verbose:    *verbose,
		stdout:     stdout,
		stderr:     stderr,
		directives: make(map[string]bool),
		aliases:    make(map[string][]PathAlias),
	}
	if err := scan.walk(*path); err != nil {
		fmt.Fprintf(stderr, "Error: %v\n", err)
		return 1
	}
	if *failOnFindings && scan.found {
		return 1
	}
	return 0
}

type scanState struct {
	config     *Config
	verbose    bool
	stdout     io.Writer
	stderr     io.Writer
	found      bool
	directives map[string]bool
	aliases    map[string][]PathAlias
}

func (s *scanState) walk(root string) error {
	// filepath.Walk does not follow a symlinked root without a trailing separator.
	if info, err := os.Stat(root); err == nil && info.IsDir() {
		root = directoryPath(root)
	}
	return filepath.Walk(root, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if info.IsDir() {
			if path == root {
				return nil
			}
			switch info.Name() {
			case "node_modules", ".git", "dist", "build":
				return filepath.SkipDir
			}
			return nil
		}
		// Do not open directories through symlinks, pipes or devices.
		if !isSupportedFile(path, s.config.SearchExtensions) {
			return nil
		}
		if !info.Mode().IsRegular() && (info.Mode()&os.ModeSymlink == 0 || !fileExists(path)) {
			return nil
		}
		content, err := os.ReadFile(path)
		if err != nil {
			if s.verbose {
				fmt.Fprintf(s.stderr, "Warning: failed to scan %s: %v\n", path, err)
			}
			return nil
		}
		return s.scanFile(path, string(content))
	})
}

func isSupportedFile(path string, extensions []string) bool {
	ext := filepath.Ext(path)
	for _, e := range extensions {
		if ext == e {
			return true
		}
	}
	return false
}

func (s *scanState) scanFile(filePath, source string) error {
	if !strings.Contains(source, "import") {
		return nil
	}
	// Keep token positions and displayed lines on the same newline convention.
	if strings.Contains(source, "\r") {
		source = strings.ReplaceAll(source, "\r\n", "\n")
		source = strings.ReplaceAll(source, "\r", "\n")
	}
	tokens := lex(source)
	imports := importsFromTokens(tokens)
	if len(imports) == 0 {
		return nil
	}

	baseDir := filepath.Dir(filePath)
	aliases, seen := s.aliases[baseDir]
	if !seen {
		var err error
		aliases, err = loadPathAliases(baseDir)
		if err != nil && s.verbose {
			fmt.Fprintf(s.stderr, "Warning: failed to load aliases for %s: %v\n", filePath, err)
		}
		s.aliases[baseDir] = aliases
	}

	components := make(map[string]bool)
	for _, imp := range imports {
		if len(imp.Specifiers) == 0 {
			continue
		}
		paths := resolveImportPath(baseDir, imp.Source, aliases, s.config)
		if len(paths) == 0 {
			continue
		}
		path := paths[0]
		hasDirective, seen := s.directives[path]
		if !seen {
			hasDirective = fileHasDirective(path, s.config)
			s.directives[path] = hasDirective
		}
		if hasDirective {
			for _, binding := range imp.Specifiers {
				components[binding] = true
			}
		}
	}

	if len(components) == 0 {
		return nil
	}
	lines := strings.Split(source, "\n")
	lastLine := 0
	for i, tok := range tokens {
		if tok.text != "<" || tok.line == lastLine {
			continue
		}
		tag, namespace := jsxTag(tokens[i+1:], source)
		if tag == "" || !(components[tag] || namespace != "" && components[namespace+".*"]) {
			continue
		}
		line := lines[tok.line-1]
		if _, err := fmt.Fprintf(s.stdout, "%s:%d:%s\n", filePath, tok.line, line); err != nil {
			return fmt.Errorf("write findings: %w", err)
		}
		lastLine = tok.line
		s.found = true
	}
	return nil
}
