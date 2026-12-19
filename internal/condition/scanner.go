package condition

import (
	"encoding/json"
	"fmt"
	"strings"
	"unicode"
)

// Span is a half-open byte range within one input string, including quotes.
type Span struct{ Start, End int }

// Error identifies the one-based Parse argument (1 for a standalone Scanner).
type Error struct {
	Line int
	Span
	Message string
}

func (e *Error) Error() string {
	if e.Line == 0 {
		return e.Message
	}
	return fmt.Sprintf("condition %d: %s", e.Line, e.Message)
}

type TokenKind string

const (
	TokenEOF      TokenKind = "eof"
	TokenField    TokenKind = "field"
	TokenOperator TokenKind = "operator"
	TokenValue    TokenKind = "value"
	TokenKeyword  TokenKind = "keyword"
	TokenOpen     TokenKind = "("
	TokenClose    TokenKind = ")"
)

type Token struct {
	Kind TokenKind
	Span
	Text   string // decoded for quoted values, otherwise the original spelling
	Quoted bool
}

// Scanner consumes one condition. After a comparison, keywords and embedded
// operators belong to the value (for example, a URL with query parameters).
type Scanner struct {
	source string
	line   int
	offset int
	value  bool
}

func NewScanner(source string) *Scanner { return &Scanner{source: source, line: 1} }

// Next returns TokenEOF at the insertion point. A malformed value still
// returns its token and range so editors can replace incomplete input.
func (s *Scanner) Next() (Token, error) {
	rest := strings.TrimLeftFunc(s.source[s.offset:], unicode.IsSpace)
	start := len(s.source) - len(rest)
	s.offset = start
	if rest == "" {
		return Token{Kind: TokenEOF, Span: Span{start, start}}, nil
	}
	end := len(strings.TrimRightFunc(rest, unicode.IsSpace))
	kind := TokenField
	var decoded, problem string
	quoted := false
	switch rest[0] {
	case '(':
		kind, end = TokenOpen, 1
	case ')':
		kind, end = TokenClose, 1
	case ':', '=', '<', '>':
		kind, end = TokenOperator, 1
		if strings.HasPrefix(rest, ">=") || strings.HasPrefix(rest, "<=") {
			end++
		}
	default:
		if s.value {
			kind = TokenValue
			quoted = rest[0] == '"'
			if quoted {
				d := json.NewDecoder(strings.NewReader(rest))
				if d.Decode(&decoded) != nil {
					problem = "invalid quoted value"
					end = len(rest)
				} else {
					end = int(d.InputOffset())
				}
			} else {
				if i := strings.IndexAny(rest[:end], " \t\r\n()"); i >= 0 {
					end = i
				}
				if strings.ContainsRune(rest[:end], '"') {
					problem = "invalid quote"
				}
			}
		} else {
			if i := strings.IndexAny(rest[:end], " \t\r\n:=<>()"); i >= 0 {
				end = i
			}
			if end == len(rest) || strings.ContainsRune(" \t\r\n()", rune(rest[end])) {
				switch strings.ToUpper(rest[:end]) {
				case "AND", "OR", "NOT":
					kind = TokenKeyword
				}
			}
		}
	}
	s.offset += end
	s.value = kind == TokenOperator
	t := Token{Kind: kind, Span: Span{start, s.offset}, Text: rest[:end], Quoted: quoted}
	if problem != "" {
		return t, &Error{Line: s.line, Span: t.Span, Message: problem}
	}
	if quoted {
		t.Text = decoded
	}
	return t, nil
}
