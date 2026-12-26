# Stage 2 independent disproof

Pinned commit `9fbddf18d7bf267889b4008f64be7d1cd231eb65`

Survived: 5 / Disproved: 0 / Vetoed: 1

Reviewed all six Stage 1 artifacts. F1 through F4 are the audit findings. P1 and C1 are separate leads included in the totals. Repeated audit.json's isolated page.tsx cases with -fail-on-findings on Go 1.27.3 linux/amd64. All had empty stderr. The pinned go test -count=1 ./... passed.

## F1 (survived) Alias target loses its trailing slash

paths.go:185-192,80-103

With box mapped to ./ui/, the CLI returned 0 with no output. Changing only the import to ./ui/ reported <B /> on line 2 and returned 1. TypeScript 5.9.3 resolveModuleName in bundler mode selected ui/index.tsx for box. parseAliases cleans the relative target with filepath.Join before resolveImportPath substitutes captures. expandPath then tries ui.tsx first. TestModuleResolutionFindings covers a slash supplied by the wildcard capture after cleaning, leaving the literal target untested. Preserve sibling precedence for targets without a slash.

## F2 (survived) Regex literal produces a finding

syntax.go:34-91, main.go:164-171

The regex /<B>/ triggered line 2 and exit 1. Quoting the same text as a string produced silence and exit 0. TypeScript found no JSX element in the regex. lex exposes the angle bracket and identifier to jsxTag, which accepts the following >. TestCLIImportsAndFindings excludes comments and strings but lacks this literal. This is a false CI failure even within the README's lightweight matching caveat. Treating every slash as a regex would risk division and JSX closing tags.

## F3 (survived) URL text masks a JSX child

syntax.go:52-54

The URL example returned 0 with no finding. Removing only https:// restored line 2 and exit 1. TypeScript parsed the child as a self-closing JSX element. lex sends // in JSX text to lineEnd, so scanFile never receives the child tokens. TestCLIImportsAndFindings requires real JavaScript comments to stay ignored. The README scope caveat limits completeness but the missing direct use is observable.

## F4 (survived) CR-only input merges output lines

syntax.go:47-50, main.go:162-174

A lone CR yielded exit 1 and a single line 1 record containing the import, raw CR and tag. CRLF yielded only the tag on line 2. TypeScript places the CR-separated tag on logical line 2. Although grep counts LF records, the reported source location misdirects editors. lineEnd already stops at CR, while lex counts LF and scanFile splits on LF. TestCLIImportsAndFindings covers CRLF only. Preserve CRLF as one break and deduplication per source line.

## P1 (survived) Skip lexing files without literal import

.theo-slop/10wh.md, main.go:120

Every token text is a source slice and importsFromTokens requires exact import. Without that substring scanFile already returns before alias loading, warnings or output. Leave hasDirective alone since imported clients need no imports. TestStaticImports covers multiline and commented forms. An external Go build overlay applied just the proposed guard. Both test suites passed. Repeating the 10wh.md workload with one warmup per binary and 12 alternating AB/BA pairs gave a median paired speedup of 44.01x and third smallest of 37.70x. Every run exited 0 with identical five-line stdout and empty stderr. This result covers dense generated modules without imports only. Files containing import still incur the extra search.

## C1 (vetoed) Enable setup-go caching

.theo-slop/ci-wins.md, .github/workflows/ci.yml

The job disables caching and runs distinct formatting, vet, race and build checks. No go.sum exists. A reused local GOCACHE can save compilation but the single local comparison excludes transfer, archive and cache misses. No verified hosted job speedup meets the threshold. Retain all checks and the existing timeout.

## Compatibility and veto checks

go doc -all . matches the snapshot for Config, DefaultConfig, ImportInfo, PathAlias and TSConfig including fields and JSON tags. Preserve all declarations, -path, -v, -fail-on-findings, exit codes, stderr diagnostics and path:line:content output for CLI, editor and CI consumers. TestDefaultCLIOutput and TestCLIStatuses enforce these contracts. No test removals or speculative refactors. No fixed sleeps or timeout/cancellation victims were found. No source, test or workflow changes.

WORKFLOW_ACTIONS_LOCK_NEEDED: no
