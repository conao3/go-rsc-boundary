package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

type PathAlias struct {
	Alias  string
	Target string
}

type TSConfig struct {
	CompilerOptions struct {
		BaseURL string              `json:"baseUrl"`
		Paths   map[string][]string `json:"paths"`
	} `json:"compilerOptions"`
}

func resolveImportPath(baseDir, source string, aliases []PathAlias, config *Config) []string {
	if source == "." || source == ".." || strings.HasPrefix(source, "./") || strings.HasPrefix(source, "../") {
		path := filepath.Join(baseDir, filepath.FromSlash(source))
		if last := source[strings.LastIndex(source, "/")+1:]; last == "" || last == "." || last == ".." {
			path = directoryPath(path)
		}
		return expandPath(path, config)
	}

	var pattern, capture string
	bestPrefix := -1
	for _, alias := range aliases {
		prefix, suffix, wildcard := strings.Cut(alias.Alias, "*")
		if !wildcard {
			if prefix == source {
				pattern, capture, bestPrefix = alias.Alias, "", len(source)
				break
			}
			continue
		}
		if len(prefix) > bestPrefix && len(source) >= len(prefix)+len(suffix) &&
			strings.HasPrefix(source, prefix) && strings.HasSuffix(source, suffix) {
			pattern, capture, bestPrefix = alias.Alias, source[len(prefix):len(source)-len(suffix)], len(prefix)
		}
	}

	if bestPrefix == -1 {
		return nil
	}
	for _, alias := range aliases {
		if alias.Alias == pattern {
			target := filepath.FromSlash(strings.ReplaceAll(alias.Target, "*", capture))
			if paths := expandPath(target, config); len(paths) > 0 {
				return paths
			}
		}
	}
	return nil
}

// directoryPath marks a path as naming a directory, never a file.
func directoryPath(path string) string {
	if os.IsPathSeparator(path[len(path)-1]) {
		return path
	}
	return path + string(filepath.Separator)
}

// sourceExtensions maps an output extension in an import specifier to the
// TypeScript extensions that can produce it.
var sourceExtensions = map[string][]string{
	".js":  {".ts", ".tsx"},
	".jsx": {".tsx", ".ts"},
}

func expandPath(basePath string, config *Config) []string {
	if !os.IsPathSeparator(basePath[len(basePath)-1]) {
		if fileExists(basePath) {
			return []string{basePath}
		}
		for _, ext := range config.SearchExtensions {
			if path := basePath + ext; fileExists(path) {
				return []string{path}
			}
		}
		outputExt := filepath.Ext(basePath)
		for _, ext := range sourceExtensions[outputExt] {
			if path := strings.TrimSuffix(basePath, outputExt) + ext; fileExists(path) {
				return []string{path}
			}
		}
	}

	for _, ext := range config.SearchExtensions {
		if path := filepath.Join(basePath, "index"+ext); fileExists(path) {
			return []string{path}
		}
	}
	return nil
}

func fileExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular()
}

func fileHasDirective(path string, config *Config) bool {
	file, err := os.Open(path)
	if err != nil {
		return false
	}
	defer file.Close()

	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() {
		return false
	}
	data, err := io.ReadAll(io.LimitReader(file, config.MaxReadBytes))
	if err != nil {
		return false
	}
	return hasDirective(string(data), config.Directives, info.Size() > int64(len(data)))
}

func loadPathAliases(baseDir string) ([]PathAlias, error) {
	baseDir, err := filepath.Abs(baseDir)
	if err != nil {
		return nil, err
	}
	for dir := baseDir; ; dir = filepath.Dir(dir) {
		for _, name := range []string{"tsconfig.json", "jsconfig.json", "tsconfig.base.json"} {
			path := filepath.Join(dir, name)
			if fileExists(path) {
				aliases, err := parseAliases(path)
				if err != nil {
					return nil, fmt.Errorf("%s: %w", path, err)
				}
				return aliases, nil
			}
		}
		if filepath.Dir(dir) == dir {
			break
		}
	}
	return nil, nil
}

func parseAliases(configPath string) ([]PathAlias, error) {
	data, err := os.ReadFile(configPath)
	if err != nil {
		return nil, err
	}
	jsonc, err := normalizeJSONC(string(data))
	if err != nil {
		return nil, err
	}
	var config TSConfig
	if err := json.Unmarshal(jsonc, &config); err != nil {
		return nil, err
	}

	options := config.CompilerOptions
	baseURL := options.BaseURL
	if !filepath.IsAbs(baseURL) {
		baseURL = filepath.Join(filepath.Dir(configPath), baseURL)
	}

	patterns := make([]string, 0, len(options.Paths))
	for pattern := range options.Paths {
		if pattern != "" && strings.Count(pattern, "*") <= 1 {
			patterns = append(patterns, pattern)
		}
	}
	// Resolution selects exact matches, then the longest wildcard prefix.
	// Sorting gives equal-prefix patterns a stable tie-breaker.
	sort.Strings(patterns)
	var aliases []PathAlias
	for _, pattern := range patterns {
		for _, target := range options.Paths[pattern] {
			if target == "" || strings.Count(target, "*") > strings.Count(pattern, "*") {
				continue
			}
			path := filepath.FromSlash(target)
			if !filepath.IsAbs(path) {
				path = filepath.Join(baseURL, path)
				if os.IsPathSeparator(target[len(target)-1]) {
					path = directoryPath(path)
				}
			}
			aliases = append(aliases, PathAlias{Alias: pattern, Target: path})
		}
	}
	// An explicit baseUrl also resolves bare specifiers that match no pattern.
	if _, ok := options.Paths["*"]; options.BaseURL != "" && !ok {
		aliases = append(aliases, PathAlias{Alias: "*", Target: filepath.Join(baseURL, "*")})
	}
	return aliases, nil
}

func normalizeJSONC(source string) ([]byte, error) {
	source = strings.TrimPrefix(source, "\ufeff")
	data := []byte(source)
	for i := 0; i < len(data); {
		if data[i] == '"' {
			end, closed := quotedEnd(source, i)
			if !closed {
				return nil, errors.New("unterminated JSON string")
			}
			i = end
			continue
		}
		start := i
		switch {
		case strings.HasPrefix(source[i:], "//"):
			i = lineEnd(source, i)
		case strings.HasPrefix(source[i:], "/*"):
			n := strings.Index(source[i+2:], "*/")
			if n < 0 {
				return nil, errors.New("unterminated JSON block comment")
			}
			i += n + 4
		default:
			i++
			continue
		}
		for j := start; j < i; j++ {
			if data[j] != '\n' && data[j] != '\r' {
				data[j] = ' '
			}
		}
	}

	previous := byte(0)
	for i := 0; i < len(data); i++ {
		switch data[i] {
		case '"':
			end, _ := quotedEnd(source, i)
			i = end - 1
		case ',':
			for j := i + 1; j < len(data); j++ {
				if isJSONSpace(data[j]) {
					continue
				}
				if (data[j] == '}' || data[j] == ']') && previous != ',' &&
					previous != '{' && previous != '[' && previous != ':' {
					data[i] = ' '
				}
				break
			}
		default:
			if isJSONSpace(data[i]) {
				continue
			}
		}
		previous = data[i]
	}
	return data, nil
}

func isJSONSpace(b byte) bool {
	return b == ' ' || b == '\t' || b == '\r' || b == '\n'
}
