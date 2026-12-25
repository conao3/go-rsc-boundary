<p align="center"><img src="docs/assets/banner.png" alt="rsc-boundary: Finds React Server Component boundary mistakes and prints them in grep format" width="880"></p>

<p align="center"><strong>Finds React Server Component boundary mistakes and prints them in grep format</strong></p>

<p align="center"><a href="LICENSE"><img src="https://img.shields.io/github/license/conao3/go-rsc-boundary" alt="License"></a> <a href="https://github.com/conao3/go-rsc-boundary/stargazers"><img src="https://img.shields.io/github/stars/conao3/go-rsc-boundary?style=flat" alt="GitHub stars"></a></p>

<p align="center"><a href="#installation">Installation</a> | <a href="#usage">Usage</a> | <a href="#license">License</a></p>

<h1>rsc-boundary</h1>

A command-line tool that locates JSX uses of components imported directly from modules marked with `'use client'`. It reports those boundary locations in grep-compatible format.

Inspired by [boundary.nvim](https://github.com/Kenzo-Wada/boundary.nvim).

## Overview

A Server Component can legitimately render a Client Component, so a finding is a boundary location, not necessarily a React error. Use the results to inspect boundaries in an editor or enforce your project's own policy in CI.

## Features

- Detects `'use client'` in a module's leading directives, after comments or other directives
- Finds JSX usages of client components
- Outputs grep-compatible format (`filename:line:content`)
- Handles default, named, renamed, and namespace imports; ignores type-only bindings
- Resolves directory imports to index files, and `.js` or `.jsx` specifiers to their TypeScript sources
- Supports path aliases from tsconfig.json and jsconfig.json

## Installation

Install with Go:

```bash
go install github.com/conao3/go-rsc-boundary@latest
```

Build from source:

```bash
git clone https://github.com/conao3/go-rsc-boundary.git
cd go-rsc-boundary
go build
```

Try it without installing (requires Nix):

```bash
nix shell github:conao3/go-rsc-boundary
```

## Usage

Scan the current directory:

```bash
go-rsc-boundary
```

Scan a specific path:

```bash
go-rsc-boundary -path ./src
```

Enable verbose output:

```bash
go-rsc-boundary -v
```

Make findings fail a CI check without changing the output:

```bash
go-rsc-boundary -path ./src -fail-on-findings
```

Findings alone do not change the default exit status of 0. With `-fail-on-findings`, the command exits 1 if it reports any findings and 0 otherwise. Walk and output errors exit 1 regardless of the flag, and invalid flags exit 2. Individual unreadable source files are skipped; use `-v` for warnings.

## Output Format

Results are printed once per matching line in grep format for easy integration with editors and tools:

```
path/to/file.tsx:15:      <Button />
path/to/file.tsx:20:      <Widget />
```

## Example

Given a client component:

```tsx
// components/Button.tsx
"use client"

export default function Button() {
  return <button>Click me</button>;
}
```

And a page that uses it:

```tsx
// app/page.tsx
import Button from '../components/Button';

export default function Page() {
  return (
    <div>
      <Button />
    </div>
  );
}
```

Running `go-rsc-boundary` outputs:

```
app/page.tsx:7:      <Button />
```

If a client module exports a named `Button`, `import * as UI from './ui'` lets the scanner report `<UI.Button />`.

## Path Aliases

The tool looks for the nearest ancestor configuration, checking `tsconfig.json`, `jsconfig.json`, and `tsconfig.base.json` in that order within each directory. It accepts JSON comments and trailing commas. Aliases use `baseUrl`, or the configuration's directory when `baseUrl` is omitted. Exact aliases win over wildcard aliases; the longest matching wildcard prefix wins, with alphabetical order breaking ties. An explicit `baseUrl` also resolves bare specifiers that match no alias. Targets for a matching alias are tried in the order listed, and the first resolved file wins.

Example configuration:

```json
{
  "compilerOptions": {
    "baseUrl": ".",
    "paths": {
      "@/*": ["./*"],
      "@components/*": ["./components/*"]
    }
  }
}
```

## Scope

The scanner uses lightweight syntax matching rather than running the TypeScript
compiler. It does not follow re-exports, load packages, resolve configuration
`extends`, or analyze the whole server/client dependency graph. Some constructs
(such as JSX inside template interpolations or JSX-like TypeScript expressions)
may be missed or reported imprecisely.

## Configuration Defaults

| Setting | Default Value |
|---------|---------------|
| Directives | `'use client'`, `"use client"` |
| Extensions | .tsx, .ts, .jsx, .js |
| Bytes checked for a directive in each imported file | 4096 |

## Skipped Directories

The following directories are ignored during scans, unless one is the `-path` argument itself:

- node_modules
- .git
- dist
- build

## Development

Run the offline test suite with `go test ./...` (or `make test`).

## License

MIT
