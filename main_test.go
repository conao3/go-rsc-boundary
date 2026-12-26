package main

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func writeFixture(t *testing.T, dir, name, content string) string {
	t.Helper()
	path := filepath.Join(dir, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestDirectivePrologue(t *testing.T) {
	for _, tt := range []struct {
		name      string
		source    string
		truncated bool
		want      bool
	}{
		{name: "plain", source: "'use client'", want: true},
		{name: "BOM, CRLF, comments and directives", source: "\ufeff// license\r\n'use strict';\r\n/* begin */ \"use client\" ; /* end */\r\nexport {}", want: true},
		{name: "shebang and implicit semicolon", source: "#!/usr/bin/env node\n'use client' // comment\nexport {}", want: true},
		{name: "line break inside comment", source: "'use client' /* comment\n */ export {}", want: true},
		{name: "not inside comment", source: "/* 'use client' */\nexport {}"},
		{name: "not after import", source: "import 'other';\n'use client';"},
		{name: "not escaped", source: "'use\\x20client';"},
		{name: "not after empty statement", source: ";\n'use client';"},
		{name: "not after parenthesized string", source: "('use strict');\n'use client';"},
		{name: "not string concatenation", source: "'use client' + suffix;"},
		{name: "not multiline continuation", source: "'use client'\n  [0];"},
		{name: "not template string", source: "`use client`;"},
		{name: "not a tagged template", source: "'use client'\n`template`;"},
		{name: "truncated literal", source: "'use client", truncated: true},
		{name: "truncated boundary", source: "'use client'", truncated: true},
		{name: "terminated before limit", source: "'use client';", truncated: true, want: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if got := hasDirective(tt.source, DefaultConfig().Directives, tt.truncated); got != tt.want {
				t.Fatalf("hasDirective(%q) = %t, want %t", tt.source, got, tt.want)
			}
		})
	}
}

func TestFileDirectiveRespectsReadLimit(t *testing.T) {
	config := DefaultConfig()
	config.MaxReadBytes = int64(len("'use client'"))
	dir := t.TempDir()
	complete := writeFixture(t, dir, "complete.tsx", "'use client'")
	truncated := writeFixture(t, dir, "truncated.tsx", "'use client' + suffix")
	if !fileHasDirective(complete, config) || fileHasDirective(truncated, config) {
		t.Fatal("an exact-size file should match, but a truncated expression should not")
	}
}

func TestStaticImports(t *testing.T) {
	source := `
/* import Comment from 'not-real' */
const text = "import Text from 'not-real'"
const promise = import('not-static')
obj.import('method')
import type { Props } from './types';
import type * as Types from './types';
import { type Only } from './type-only';
import Default, {
	// "comment with quotes"
	Named,
	Value /* import comment */ as Aliased,
	type Shape as OtherShape,
	type as TypeValue,
	"non-ident" as Quoted,
}from'./mixed'; import $日本語 from './unicode'
import
	Other, * as Parts
	from "./namespace"
import './side-effect';
import type from './default-named-type'
`
	want := []ImportInfo{
		{Source: "./type-only"},
		{Source: "./mixed", Specifiers: []string{"Default", "Named", "Aliased", "TypeValue", "Quoted"}},
		{Source: "./unicode", Specifiers: []string{"$日本語"}},
		{Source: "./namespace", Specifiers: []string{"Other", "Parts.*"}},
		{Source: "./side-effect"},
		{Source: "./default-named-type", Specifiers: []string{"type"}},
	}
	if got := importsFromTokens(lex(source)); !reflect.DeepEqual(got, want) {
		t.Fatalf("imports = %#v, want %#v", got, want)
	}
}

func TestAliasResolution(t *testing.T) {
	dir := t.TempDir()
	writeFixture(t, dir, "tsconfig.json", "\ufeff"+`{
		// config supports JSONC and literal comment markers in strings
		"compilerOptions": {
			"baseUrl": "./src",
			"paths": {
				"@/" : ["exact"],
				"@/*" : ["fallback/*"],
				"@/ui/*" : ["missing/*", "preferred/*", "backup/*"],
				"@/ui/exact" : ["special/index"],
				"view-*.jsx" : ["views/*.tsx"],
				"bare" : ["target"],
				"url" : ["http://example.test/* literal */"],
				"@empty/*" : ["", "fallback/*"],
			},
		},
	}`)
	base := filepath.Join(dir, "src")
	for _, path := range []string{
		"src/fallback/ui/Panel.tsx",
		"src/fallback/ui/NoPreferred.tsx",
		"src/preferred/Panel.tsx",
		"src/preferred/Panel.js",
		"src/preferred/Directory/index.tsx",
		"src/preferred/exact.tsx",
		"src/backup/Panel.tsx",
		"src/special/index.ts",
		"src/views/Hero.tsx",
		"src/exact.ts",
		"src/target.ts",
	} {
		writeFixture(t, dir, path, "")
	}

	aliases, err := loadPathAliases(filepath.Join(base, "nested"))
	if err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct{ source, want string }{
		{"@/", "src/exact.ts"},
		{"@/ui/Panel", "src/preferred/Panel.tsx"},
		{"@/ui/Directory", "src/preferred/Directory/index.tsx"},
		{"@/ui/exact", "src/special/index.ts"},
		{"view-Hero.jsx", "src/views/Hero.tsx"},
		{"bare", "src/target.ts"},
		{"./target", "src/target.ts"},
		{"@empty/ui/Panel", "src/fallback/ui/Panel.tsx"},
		{"@/ui/NoPreferred", ""},
		{"view-Hero.ts", ""},
		{"barely", ""},
		{"@other/ui/Panel", ""},
	} {
		t.Run(tt.source, func(t *testing.T) {
			got := resolveImportPath(base, tt.source, aliases, DefaultConfig())
			if tt.want == "" {
				if len(got) != 0 {
					t.Fatalf("resolved to %v, want no match", got)
				}
			} else if want := filepath.Join(dir, filepath.FromSlash(tt.want)); len(got) != 1 || got[0] != want {
				t.Fatalf("resolved to %v, want [%s]", got, want)
			}
		})
	}
}

func TestJSONCErrorsAndStringContent(t *testing.T) {
	for _, content := range []string{
		`{"compilerOptions":{/* unfinished`,
		`{"compilerOptions":{"baseUrl":"unterminated}}`,
		`{"compilerOptions":{"baseUrl":"src"}} garbage`,
		`{"compilerOptions":{"paths":{"a":[,]}}}`,
	} {
		path := writeFixture(t, t.TempDir(), "tsconfig.json", content)
		if _, err := parseAliases(path); err == nil {
			t.Fatalf("parseAliases(%s) accepted invalid config", content)
		}
	}
	path := writeFixture(t, t.TempDir(), "tsconfig.json", `{
		"compilerOptions":{"paths":{"a":["./literal//dir/* text \"quoted\" */ file.js", // comment
		],},}
	}`)
	aliases, err := parseAliases(path)
	want := filepath.Join(filepath.Dir(path), `literal//dir/* text "quoted" */ file.js`)
	// The value contains multiple '*' and is invalid as a path mapping, but
	// JSONC normalization must preserve it before validating path mappings.
	data, normalErr := normalizeJSONC(`["./literal//dir/* text \"quoted\" */ file.js",]`)
	if normalErr != nil || string(data) != `["./literal//dir/* text \"quoted\" */ file.js" ]` {
		t.Fatalf("normalized %s (error: %v)", data, normalErr)
	}
	if err != nil || len(aliases) != 0 {
		t.Fatalf("invalid wildcard target %q produced %#v (error: %v)", want, aliases, err)
	}
}

func TestDefaultCLIOutput(t *testing.T) {
	var stdout, stderr bytes.Buffer
	if code := run([]string{"-path", "testdata"}, &stdout, &stderr); code != 0 || stderr.Len() != 0 {
		t.Fatalf("status = %d, stderr = %q", code, stderr.String())
	}
	want := []string{
		filepath.Join("testdata", "app", "dashboard.tsx") + ":10:    <Panel>",
		filepath.Join("testdata", "app", "dashboard.tsx") + ":11:      <PanelHeader>Header</PanelHeader>",
		filepath.Join("testdata", "app", "dashboard.tsx") + ":12:      <PanelBody>Body</PanelBody>",
		filepath.Join("testdata", "app", "dashboard.tsx") + ":13:      <PanelFooter>Footer</PanelFooter>",
		filepath.Join("testdata", "app", "page.tsx") + ":7:      <Button />",
		"",
	}
	if stdout.String() != strings.Join(want, "\n") {
		t.Fatalf("stdout = %q, want %q", stdout.String(), strings.Join(want, "\n"))
	}
}

func TestCLIImportsAndFindings(t *testing.T) {
	dir := t.TempDir()
	writeFixture(t, dir, "client.tsx", "\ufeff/* banner */ 'use strict';\r\n'use client'; // opts in\r\n")
	writeFixture(t, dir, "client.js", "'use client';")
	writeFixture(t, dir, "server.tsx", "export default Server")
	writeFixture(t, dir, "server.js", "'use client';") // shadowed by server.tsx
	writeFixture(t, dir, "node_modules/pkg/ignored.tsx", "import {Button} from '../../client';\n<Button />")
	page := writeFixture(t, dir, "app/page.tsx", strings.Join([]string{
		"import $Button, * as Client from '../client'; import Server from '../server';",
		"import { type TypeOnly, Button as Aliased } from '../client';",
		"import type { Other } from '../client';",
		"// <Aliased />",
		"/* <Client.Button /> */",
		"const label = '<$Button />';",
		"const tree = <$Button /><Client.Card /><Aliased />;",
		"<Client.Nested.Card />",
		"<$Button />",
		"<Aliased-other /><Clientish.Button /><TypeOnly /><Other /><Server />",
		"<Aliased.Icon /></Aliased>",
		" <Aliased>",
	}, "\r\n"))
	var stdout, stderr bytes.Buffer
	if code := run([]string{"-fail-on-findings", "-path", dir}, &stdout, &stderr); code != 1 || stderr.Len() != 0 {
		t.Fatalf("status = %d, stderr = %q", code, stderr.String())
	}
	want := page + ":7:const tree = <$Button /><Client.Card /><Aliased />;\n" +
		page + ":8:<Client.Nested.Card />\n" +
		page + ":9:<$Button />\n" +
		page + ":12: <Aliased>\n"
	if stdout.String() != want {
		t.Fatalf("stdout = %q, want %q", stdout.String(), want)
	}
}

func TestScannerLiteralsAndLines(t *testing.T) {
	dir := t.TempDir()
	writeFixture(t, dir, "B.tsx", "'use client';")
	for _, tt := range []struct {
		body string
		want bool
	}{
		{"const re = /<B>/;", false},
		{"const re = /[/]<B>\\//g;", false},
		{"const x = a / b; <div></div>; <B />", true},
		{"const el = <div>https://example.org <B /></div>;", true},
		{"const el = <div>{x ? y :// <B />\rnull}</div>;", false},
		{"<><B /><B /></>", true},
	} {
		page := writeFixture(t, dir, "page.tsx", "import B from './B';\r"+tt.body)
		var stdout, stderr bytes.Buffer
		code := run([]string{"-fail-on-findings", "-path", page}, &stdout, &stderr)
		want, status := "", 0
		if tt.want {
			want, status = page+":2:"+tt.body+"\n", 1
		}
		if code != status || stdout.String() != want || stderr.Len() != 0 {
			t.Errorf("%q: status %d, stdout %q, stderr %q, want status %d and %q", tt.body, code, stdout.String(), stderr.String(), status, want)
		}
	}
}

type failedWriter struct{}

func (failedWriter) Write([]byte) (int, error) { return 0, errors.New("output unavailable") }

func TestCLIStatuses(t *testing.T) {
	for _, tt := range []struct {
		name        string
		args        []string
		writerFails bool
		want        int
		diagnostic  string
	}{
		{name: "help", args: []string{"-h"}, diagnostic: "-fail-on-findings"},
		{name: "bad flag", args: []string{"-no-such-flag"}, want: 2, diagnostic: "flag provided but not defined"},
		{name: "missing path", args: []string{"-path", filepath.Join(t.TempDir(), "missing")}, want: 1, diagnostic: "Error:"},
		{name: "no findings", args: []string{"-fail-on-findings", "-path", "testdata/components/Widget.tsx"}},
		{name: "stdout failing", args: []string{"-path", "testdata"}, writerFails: true, want: 1, diagnostic: "output unavailable"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			got := 0
			if tt.writerFails {
				got = run(tt.args, failedWriter{}, &stderr)
			} else {
				got = run(tt.args, &stdout, &stderr)
			}
			if got != tt.want || !strings.Contains(stderr.String(), tt.diagnostic) || tt.diagnostic == "" && stderr.Len() != 0 {
				t.Fatalf("status = %d, want %d; stderr = %q, expected %q", got, tt.want, stderr.String(), tt.diagnostic)
			}
		})
	}
}

func TestModuleResolutionFindings(t *testing.T) {
	const client = "'use client';\n"
	for _, tt := range []struct {
		name   string
		files  map[string]string
		source string
		want   bool
	}{
		{name: "alias beside array extends", source: "@/b", want: true, files: map[string]string{
			"tsconfig.json": `{"extends":["./a.json","./b.json"],"compilerOptions":{"paths":{"@/*":["./*"]}}}`, "b.tsx": client,
		}},
		{name: "baseUrl without paths", source: "ui/b", want: true, files: map[string]string{
			"tsconfig.json": `{"compilerOptions":{"baseUrl":"src"}}`, "src/ui/b.tsx": client,
		}},
		{name: "matched alias does not fall back to baseUrl", source: "ui/b", files: map[string]string{
			"tsconfig.json": `{"compilerOptions":{"baseUrl":".","paths":{"ui/*":["missing/*"]}}}`, "ui/b.tsx": client,
		}},
		{name: "bare specifier without baseUrl", source: "ui/b", files: map[string]string{
			"tsconfig.json": `{"compilerOptions":{"paths":{"@/*":["./*"]}}}`, "ui/b.tsx": client,
		}},
		{name: "dot is a directory", source: "..", want: true, files: map[string]string{
			"index.tsx": client, "../root.tsx": "",
		}},
		{name: "trailing slash is a directory", source: "../ui/", want: true, files: map[string]string{
			"ui.tsx": "", "ui/index.tsx": client,
		}},
		{name: "trailing slash ignores a file", source: "../ui/", files: map[string]string{"ui.tsx": client}},
		{name: "file wins without trailing slash", source: "../ui", files: map[string]string{
			"ui.tsx": "", "ui/index.tsx": client,
		}},
		{name: "alias trailing slash is a directory", source: "@/ui/", want: true, files: map[string]string{
			"tsconfig.json": `{"compilerOptions":{"paths":{"@/*":["./*"]}}}`, "ui.tsx": "", "ui/index.tsx": client,
		}},
		{name: "literal directory alias", source: "box", want: true, files: map[string]string{
			"tsconfig.json": `{"compilerOptions":{"paths":{"box":["./ui/"]}}}`, "ui.tsx": "", "ui/index.tsx": client,
		}},
		{name: "js specifier for tsx", source: "../b.js", want: true, files: map[string]string{"b.tsx": client}},
		{name: "jsx specifier for tsx", source: "../b.jsx", want: true, files: map[string]string{"b.tsx": client}},
		{name: "existing js file wins", source: "../b.js", files: map[string]string{"b.js": "", "b.tsx": client}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			root := filepath.Join(t.TempDir(), "root")
			for name, content := range tt.files {
				writeFixture(t, root, name, content)
			}
			page := writeFixture(t, root, "app/page.tsx", "import B from '"+tt.source+"';\n<B />")
			want := ""
			if tt.want {
				want = page + ":2:<B />\n"
			}
			var stdout, stderr bytes.Buffer
			if code := run([]string{"-v", "-path", page}, &stdout, &stderr); code != 0 || stderr.Len() != 0 {
				t.Fatalf("status = %d, stderr = %q", code, stderr.String())
			}
			if stdout.String() != want {
				t.Fatalf("stdout = %q, want %q", stdout.String(), want)
			}
		})
	}
}

func TestExplicitRootIsScanned(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"build", "build/dist"} {
		writeFixture(t, dir, name+"/client.tsx", "'use client';")
		writeFixture(t, dir, name+"/page.tsx", "import B from './client';\n<B />")
	}
	link := filepath.Join(dir, "link")
	if err := os.Symlink("build", link); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	for _, root := range []string{filepath.Join(dir, "build"), link} {
		var stdout, stderr bytes.Buffer
		code := run([]string{"-fail-on-findings", "-path", root}, &stdout, &stderr)
		want := filepath.Join(root, "page.tsx") + ":2:<B />\n"
		if code != 1 || stderr.Len() != 0 || stdout.String() != want {
			t.Fatalf("status = %d, stdout = %q, want %q; stderr = %q", code, stdout.String(), want, stderr.String())
		}
	}
}
