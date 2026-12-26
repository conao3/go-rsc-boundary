package main

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

type ImportInfo struct {
	Source     string
	Specifiers []string
}

const backtick = '\x60'

type tokenKind uint8

const (
	punctuation tokenKind = iota
	identifier
	stringLiteral
	templateLiteral
)

type token struct {
	text       string
	kind       tokenKind
	start, end int
	line       int
}

// lex recognizes the tokens needed for static imports and JSX names.
// It does not attempt to parse all JavaScript, TypeScript or JSX grammar.
func lex(source string) []token {
	var tokens []token
	pos, line := 0, 1
	pos += len(source) - len(strings.TrimPrefix(source, "\ufeff"))
	if strings.HasPrefix(source[pos:], "#!") {
		pos = lineEnd(source, pos)
	}
	for pos < len(source) {
		start := pos
		kind := punctuation
		ch, size := utf8.DecodeRuneInString(source[pos:])
		switch {
		case unicode.IsSpace(ch) || ch == '\ufeff':
			pos += size
			if ch == '\n' {
				line++
			}
			continue
		case strings.HasPrefix(source[pos:], "//"):
			if jsxURL(tokens, pos) {
				pos += 2
				continue
			}
			pos = lineEnd(source, pos)
			continue
		case strings.HasPrefix(source[pos:], "/*"):
			end := strings.Index(source[pos+2:], "*/")
			if end < 0 {
				return tokens
			}
			pos += end + 4
			line += strings.Count(source[start:pos], "\n")
			continue
		case ch == '"' || ch == '\'' || ch == backtick:
			end, closed := quotedEnd(source, pos)
			if closed || ch == backtick {
				pos = end
				if ch == backtick {
					kind = templateLiteral
				} else {
					kind = stringLiteral
				}
			} else {
				pos += size
			}
		case ch == '/' && canStartRegexp(tokens):
			pos = regexpEnd(source, pos)
		case isIdentifierStart(ch):
			kind = identifier
			pos += size
			for pos < len(source) {
				next, n := utf8.DecodeRuneInString(source[pos:])
				if !isIdentifierPart(next) {
					break
				}
				pos += n
			}
		default:
			pos += size
		}
		tokens = append(tokens, token{text: source[start:pos], kind: kind, start: start, end: pos, line: line})
		line += strings.Count(source[start:pos], "\n")
	}
	return tokens
}

// A scheme followed by :// in JSX text is not a JavaScript comment.
func jsxURL(tokens []token, pos int) bool {
	n := len(tokens)
	if n < 3 || tokens[n-1].text != ":" || tokens[n-1].end != pos ||
		tokens[n-2].kind != identifier || tokens[n-2].end != pos-1 {
		return false
	}
	for i := n - 3; i >= 0; i-- {
		switch tokens[i].text {
		case ">":
			return true
		case "<", "{", ";", "?":
			return false
		}
	}
	return false
}

// Only accept a regexp where an expression can begin, avoiding division
// and the slash in a JSX closing tag.
func canStartRegexp(tokens []token) bool {
	n := len(tokens)
	if n == 0 {
		return true
	}
	switch tokens[n-1].text {
	case "=", "(", "[", "{", ",", ":", ";", "!", "?", "&", "|", "return", "throw", "case":
		return true
	case ">":
		return n >= 2 && tokens[n-2].text == "=" && tokens[n-2].end == tokens[n-1].start
	}
	return false
}

func regexpEnd(source string, start int) int {
	inClass := false
	for i := start + 1; i < len(source); i++ {
		switch source[i] {
		case '\r', '\n':
			return start + 1
		case '\\':
			if i+1 < len(source) && source[i+1] != '\r' && source[i+1] != '\n' {
				i++
			}
		case '[':
			inClass = true
		case ']':
			inClass = false
		case '/':
			if !inClass {
				return i + 1
			}
		}
	}
	return start + 1
}

func lineEnd(source string, start int) int {
	if n := strings.IndexAny(source[start:], "\r\n"); n >= 0 {
		return start + n
	}
	return len(source)
}

func quotedEnd(source string, start int) (int, bool) {
	quote := source[start]
	for i := start + 1; i < len(source); i++ {
		switch source[i] {
		case quote:
			return i + 1, true
		case '\\':
			i++
			if i+1 < len(source) && source[i] == '\r' && source[i+1] == '\n' {
				i++
			}
		case '\r', '\n':
			if quote != backtick {
				return i, false
			}
		}
	}
	return len(source), false
}

func isIdentifierStart(ch rune) bool {
	return ch == '_' || ch == '$' || unicode.IsLetter(ch) || unicode.Is(unicode.Nl, ch)
}

func isIdentifierPart(ch rune) bool {
	return isIdentifierStart(ch) || unicode.IsDigit(ch) || unicode.In(ch, unicode.Mn, unicode.Mc, unicode.Pc) ||
		ch == '\u200c' || ch == '\u200d'
}

func importsFromTokens(tokens []token) []ImportInfo {
	var imports []ImportInfo
	for i, tok := range tokens {
		if tok.text != "import" || i > 0 && tokens[i-1].text == "." {
			continue
		}
		if imp, ok := staticImport(tokens[i+1:]); ok {
			imports = append(imports, imp)
		}
	}
	return imports
}

func staticImport(tokens []token) (ImportInfo, bool) {
	at := func(i int) token {
		if i >= len(tokens) {
			return token{}
		}
		return tokens[i]
	}
	asSource := func(tok token) string {
		if tok.kind != stringLiteral || len(tok.text) < 3 {
			return ""
		}
		return tok.text[1 : len(tok.text)-1]
	}

	if source := asSource(at(0)); source != "" {
		return ImportInfo{Source: source}, true
	}
	// A default value import can itself be named "type".
	if at(0).text == "type" && at(1).text != "from" && at(1).text != "," {
		return ImportInfo{}, false
	}

	var specifiers []string
	i := 0
	if at(i).kind == identifier {
		specifiers = append(specifiers, at(i).text)
		i++
		if at(i).text != "," {
			source := asSource(at(i + 1))
			return ImportInfo{Source: source, Specifiers: specifiers}, at(i).text == "from" && source != ""
		}
		i++
	}

	switch at(i).text {
	case "*":
		if at(i+1).text != "as" || at(i+2).kind != identifier {
			return ImportInfo{}, false
		}
		specifiers = append(specifiers, at(i+2).text+".*")
		i += 3
	case "{":
		i++
		for at(i).text != "}" {
			name := at(i)
			typeOnly := name.text == "type" && (at(i+1).kind == stringLiteral ||
				at(i+1).kind == identifier && (at(i+1).text != "as" || at(i+2).text == "as" && at(i+3).kind == identifier))
			if typeOnly {
				i++
				name = at(i)
			}
			if name.kind != identifier && name.kind != stringLiteral {
				return ImportInfo{}, false
			}
			i++
			if at(i).text == "as" && at(i+1).kind == identifier {
				name = at(i + 1)
				i += 2
			} else if name.kind == stringLiteral {
				return ImportInfo{}, false
			}
			if !typeOnly {
				specifiers = append(specifiers, name.text)
			}
			if at(i).text == "," {
				i++
			} else if at(i).text != "}" {
				return ImportInfo{}, false
			}
		}
		i++
	default:
		return ImportInfo{}, false
	}
	source := asSource(at(i + 1))
	return ImportInfo{Source: source, Specifiers: specifiers}, at(i).text == "from" && source != ""
}

// jsxTag returns the full opening name and, for member tags, its leftmost
// identifier. Do not let a simple binding match a custom tag or member name.
func jsxTag(tokens []token, source string) (name, namespace string) {
	if len(tokens) == 0 || tokens[0].kind != identifier {
		return "", ""
	}
	first := tokens[0]
	last := first
	i := 1
	for i+1 < len(tokens) && tokens[i].text == "." && tokens[i].start == last.end &&
		tokens[i+1].kind == identifier && tokens[i+1].start == tokens[i].end {
		namespace = first.text
		last = tokens[i+1]
		i += 2
	}
	if last.end < len(source) {
		ch, _ := utf8.DecodeRuneInString(source[last.end:])
		if ch != '/' && ch != '>' && ch != '<' && !unicode.IsSpace(ch) {
			return "", ""
		}
	}
	return source[first.start:last.end], namespace
}

func hasDirective(source string, directives []string, truncated bool) bool {
	tokens := lex(source)
	for i := 0; i < len(tokens); {
		current := tokens[i]
		if current.kind != stringLiteral {
			return false
		}
		i++
		if i < len(tokens) && tokens[i].text == ";" {
			i++
		} else if i == len(tokens) {
			if truncated {
				return false
			}
		} else {
			next := tokens[i]
			if !strings.ContainsAny(source[current.end:next.start], "\r\n") || continuesExpression(next, source) {
				return false
			}
		}
		for _, directive := range directives {
			if current.text == directive {
				return true
			}
		}
	}
	return false
}

func continuesExpression(next token, source string) bool {
	if next.kind == templateLiteral {
		return true
	}
	switch next.text {
	case "!", "+", "-":
		tail := source[next.start:]
		return !strings.HasPrefix(tail, "++") && !strings.HasPrefix(tail, "--") &&
			(next.text != "!" || strings.HasPrefix(tail, "!="))
	case "(", "[", ".", "?", "*", "/", "%", "<", ">", "=", "&", "|", "^", ",", "in", "instanceof":
		return true
	default:
		return false
	}
}
