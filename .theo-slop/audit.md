# Stage 1 audit

Full review covers main.go, paths.go, syntax.go, main_test.go, all five TSX fixtures, testdata/tsconfig.json, Makefile and flake.nix. Each of the ten top-level tests checks observable behavior. The fixture helper creates directories and files, and the failing writer exercises output error propagation.

No findings for tests that cannot fail, redundant wrappers, comments repeating code, dead legacy paths, duplicated logic, fixed sleeps. No test purge is proposed.

## CLI reproductions

Run the baseline binary with -fail-on-findings -path page.tsx in an isolated directory for each case. The default page starts with import B from './B'; followed by LF and the specified line. B.tsx contains 'use client'; export default function B() { return null }. F1 uses tsconfig.json and the indicated replacement import and client path. All four runs have empty stderr. F2 and F3 are limitations of lightweight syntax matching. F4 concerns logical source lines in CR-only files.

### F1 Alias target loses its trailing slash

`paths.go:185-192,80-103`

Set compilerOptions.paths to {"box":["./ui/"]}. Put the client in ui/index.tsx and export default 0 in ui.tsx. Import B from 'box' and render `<B />` on line 2. Expected line 2 and status 1, observed silence and status 0. filepath.Join strips the target separator, so the sibling file wins before directory lookup.

### F2 Regex literal produces a finding

`syntax.go:34-91, main.go:164-171`

Use `const re = /<B>/;` on line 2. Expected silence and status 0, observed line 2 and status 1. The lexer passes regex contents to jsxTag as punctuation and identifiers.

### F3 URL text masks a JSX child

`syntax.go:52-54`

Use `const el = <div>https://example.org <B /></div>;` on line 2. Expected line 2 and status 1, observed silence and status 0. The lexer consumes the URL slashes and remaining JSX as a line comment.

### F4 CR-only input merges output lines

`syntax.go:47-50, main.go:162-174`

Separate the import and `<B />` with a single carriage return. Expected line 2 containing only `<B />`. Observed line 1 containing both statements and the raw carriage return, status 1. Both line counting and output splitting use LF only.
