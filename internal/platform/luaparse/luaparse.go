// Package luaparse parses the literal Lua data tables used by the official
// client (`return { ... }` files) into JSON-compatible Go values.
package luaparse

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
)

// Parse parses one Lua data file. The file may contain comments, `local`
// aliases and one `return <value>` expression (the `return` is optional).
func Parse(src []byte) (any, error) {
	return ParseWithRequire(src, nil)
}

// ParseWithRequire is Parse with support for `require("a.b.c")` calls. The
// loader receives the module path and returns the parsed value (and its own
// parse error, if any).
func ParseWithRequire(src []byte, loader func(path string) (any, error)) (any, error) {
	p := &parser{src: string(src), loader: loader, locals: map[string]any{}}
	return p.parseChunk()
}

type parser struct {
	src    string
	pos    int
	loader func(path string) (any, error)
	locals map[string]any
}

func (p *parser) parseChunk() (any, error) {
	for {
		p.skipSpace()
		switch {
		case p.matchKeyword("local"):
			p.skipSpace()
			name := p.consumeIdent()
			if name == "" {
				return nil, p.errorf("expected name after local")
			}
			p.skipSpace()
			if p.peek() != '=' {
				return nil, p.errorf("local %q without initializer is not supported", name)
			}
			p.pos++
			p.skipSpace()
			value, err := p.parseValue()
			if err != nil {
				return nil, err
			}
			p.locals[name] = value
		case p.matchKeyword("return"):
			p.skipSpace()
			value, err := p.parseValue()
			if err != nil {
				return nil, err
			}
			p.skipSpace()
			if p.pos < len(p.src) {
				return nil, p.errorf("unexpected trailing input")
			}
			return value, nil
		default:
			value, err := p.parseValue()
			if err != nil {
				return nil, err
			}
			p.skipSpace()
			if p.pos < len(p.src) {
				return nil, p.errorf("unexpected trailing input")
			}
			return value, nil
		}
	}
}

func (p *parser) errorf(format string, args ...any) error {
	line := 1 + strings.Count(p.src[:p.pos], "\n")
	return fmt.Errorf("luaparse: line %d: %s", line, fmt.Sprintf(format, args...))
}

func (p *parser) skipSpace() {
	for p.pos < len(p.src) {
		ch := p.src[p.pos]
		switch {
		case ch == ' ' || ch == '\t' || ch == '\r' || ch == '\n' || ch == '\f' || ch == '\v':
			p.pos++
		case strings.HasPrefix(p.src[p.pos:], "--"):
			p.pos += 2
			if end, ok := p.tryLongBracket(); ok {
				p.pos = end
				continue
			}
			for p.pos < len(p.src) && p.src[p.pos] != '\n' {
				p.pos++
			}
		default:
			return
		}
	}
}

// tryLongBracket consumes an optional `[=*[ ... ]=*]` block at p.pos and
// returns the position after the closing bracket.
func (p *parser) tryLongBracket() (int, bool) {
	saved := p.pos
	if p.pos >= len(p.src) || p.src[p.pos] != '[' {
		return saved, false
	}
	i := p.pos + 1
	level := 0
	for i < len(p.src) && p.src[i] == '=' {
		level++
		i++
	}
	if i >= len(p.src) || p.src[i] != '[' {
		return saved, false
	}
	i++
	if i < len(p.src) && p.src[i] == '\n' {
		i++
	}
	closer := "]" + strings.Repeat("=", level) + "]"
	idx := strings.Index(p.src[i:], closer)
	if idx < 0 {
		return saved, false
	}
	return i + idx + len(closer), true
}

func (p *parser) matchKeyword(word string) bool {
	if !strings.HasPrefix(p.src[p.pos:], word) {
		return false
	}
	end := p.pos + len(word)
	if end < len(p.src) && (isIdentRune(p.src[end]) || p.src[end] == '_') {
		return false
	}
	p.pos = end
	return true
}

func (p *parser) peek() byte {
	if p.pos >= len(p.src) {
		return 0
	}
	return p.src[p.pos]
}

func (p *parser) parseValue() (any, error) {
	p.skipSpace()
	ch := p.peek()
	switch {
	case ch == '{':
		return p.parseTable()
	case ch == '"' || ch == '\'':
		return p.parseQuotedString()
	case ch == '[':
		return p.parseLongString()
	case ch == '-' || (ch >= '0' && ch <= '9') || ch == '.':
		return p.parseNumber()
	case ch == 'n':
		if p.matchKeyword("nil") {
			return nil, nil
		}
	case ch == 't':
		if p.matchKeyword("true") {
			return true, nil
		}
	case ch == 'f':
		if p.matchKeyword("false") {
			return false, nil
		}
		if p.matchKeyword("function") {
			if err := p.skipFunction(); err != nil {
				return nil, err
			}
			return nil, nil
		}
	case isIdentStart(ch):
		start := p.pos
		name := p.consumeIdent()
		if name == "require" {
			p.skipSpace()
			parenthesized := p.peek() == '('
			if parenthesized {
				p.pos++
				p.skipSpace()
			}
			path, err := p.parseQuotedString()
			if err != nil {
				return nil, err
			}
			if parenthesized {
				p.skipSpace()
				if p.peek() != ')' {
					return nil, p.errorf("expected ')' after require path")
				}
				p.pos++
			}
			if p.loader == nil {
				return nil, p.errorf("require(%q) is not available in this context", path)
			}
			value, err := p.loader(path)
			if err != nil {
				return nil, err
			}
			return p.consumePostfix(value)
		}
		if value, ok := p.locals[name]; ok {
			return p.consumePostfix(value)
		}
		return nil, p.errorf("unsupported identifier expression %q", p.src[start:p.pos])
	}
	return nil, p.errorf("unexpected character %q", ch)
}

func (p *parser) consumePostfix(value any) (any, error) {
	for {
		p.skipSpace()
		switch ch := p.peek(); {
		case ch == '[' && !p.isLongStringStart():
			p.pos++
			p.skipSpace()
			key, err := p.parseValue()
			if err != nil {
				return nil, err
			}
			p.skipSpace()
			if p.peek() != ']' {
				return nil, p.errorf("expected ']' after index")
			}
			p.pos++
			value, err = indexValue(value, key)
			if err != nil {
				return nil, err
			}
		case ch == '.':
			p.pos++
			p.skipSpace()
			name := p.consumeIdent()
			if name == "" {
				return nil, p.errorf("expected field name after '.'")
			}
			table, ok := value.(map[string]any)
			if !ok {
				return nil, p.errorf("cannot index %T with %q", value, name)
			}
			value = table[name]
		default:
			return value, nil
		}
	}
}

func indexValue(value any, key any) (any, error) {
	switch typed := key.(type) {
	case string:
		table, ok := value.(map[string]any)
		if !ok {
			return nil, fmt.Errorf("cannot index %T with %q", value, typed)
		}
		return table[typed], nil
	case int64:
		items, ok := value.([]any)
		if ok && typed >= 1 && int(typed) <= len(items) {
			return items[typed-1], nil
		}
		table, ok := value.(map[string]any)
		if !ok {
			return nil, fmt.Errorf("cannot index %T with %d", value, typed)
		}
		return table[strconv.FormatInt(typed, 10)], nil
	default:
		return nil, fmt.Errorf("unsupported index key %T", key)
	}
}

func (p *parser) skipFunction() error {
	p.skipSpace()
	if p.peek() == '(' {
		depth := 0
		for p.pos < len(p.src) {
			ch := p.src[p.pos]
			p.pos++
			if ch == '(' {
				depth++
			} else if ch == ')' {
				depth--
				if depth == 0 {
					break
				}
			}
		}
	}
	depth := 1
	for depth > 0 {
		p.skipSpace()
		if p.pos >= len(p.src) {
			return p.errorf("unterminated function")
		}
		ch := p.peek()
		switch {
		case ch == '"' || ch == '\'':
			if _, err := p.parseQuotedString(); err != nil {
				return err
			}
		case ch == '[' && p.isLongStringStart():
			if _, err := p.parseLongString(); err != nil {
				return err
			}
		case isIdentStart(ch):
			switch p.consumeIdent() {
			case "function", "if", "for", "while":
				depth++
			case "end":
				depth--
			}
		default:
			p.pos++
		}
	}
	return nil
}

func (p *parser) isLongStringStart() bool {
	if p.pos+1 >= len(p.src) {
		return false
	}
	return p.src[p.pos+1] == '[' || p.src[p.pos+1] == '='
}

func (p *parser) parseLongString() (string, error) {
	start := p.pos
	if p.pos >= len(p.src) || p.src[p.pos] != '[' {
		return "", p.errorf("expected long string")
	}
	i := p.pos + 1
	level := 0
	for i < len(p.src) && p.src[i] == '=' {
		level++
		i++
	}
	if i >= len(p.src) || p.src[i] != '[' {
		return "", p.errorf("invalid long string bracket")
	}
	i++
	if i < len(p.src) && p.src[i] == '\n' {
		i++
	}
	closer := "]" + strings.Repeat("=", level) + "]"
	idx := strings.Index(p.src[i:], closer)
	if idx < 0 {
		return "", p.errorf("unterminated long string starting at %d", start)
	}
	content := p.src[i : i+idx]
	p.pos = i + idx + len(closer)
	return content, nil
}

func (p *parser) parseQuotedString() (string, error) {
	quote := p.src[p.pos]
	p.pos++
	var out strings.Builder
	for p.pos < len(p.src) {
		ch := p.src[p.pos]
		if ch == quote {
			p.pos++
			return out.String(), nil
		}
		if ch != '\\' {
			out.WriteByte(ch)
			p.pos++
			continue
		}
		p.pos++
		if p.pos >= len(p.src) {
			return "", p.errorf("unterminated escape")
		}
		esc := p.src[p.pos]
		p.pos++
		switch esc {
		case 'n':
			out.WriteByte('\n')
		case 'r':
			out.WriteByte('\r')
		case 't':
			out.WriteByte('\t')
		case 'a':
			out.WriteByte('\a')
		case 'b':
			out.WriteByte('\b')
		case 'f':
			out.WriteByte('\f')
		case 'v':
			out.WriteByte('\v')
		case '\\', '"', '\'':
			out.WriteByte(esc)
		case '\n':
			out.WriteByte('\n')
		case 'z':
			for p.pos < len(p.src) {
				ch := p.src[p.pos]
				if ch != ' ' && ch != '\t' && ch != '\r' && ch != '\n' && ch != '\f' && ch != '\v' {
					break
				}
				p.pos++
			}
		case 'x':
			if p.pos+2 > len(p.src) {
				return "", p.errorf("short \\x escape")
			}
			value, err := strconv.ParseUint(p.src[p.pos:p.pos+2], 16, 8)
			if err != nil {
				return "", p.errorf("invalid \\x escape: %v", err)
			}
			out.WriteByte(byte(value))
			p.pos += 2
		case 'u':
			if p.pos >= len(p.src) || p.src[p.pos] != '{' {
				return "", p.errorf("invalid \\u escape")
			}
			end := strings.IndexByte(p.src[p.pos:], '}')
			if end < 0 {
				return "", p.errorf("unterminated \\u escape")
			}
			value, err := strconv.ParseUint(p.src[p.pos+1:p.pos+end], 16, 32)
			if err != nil {
				return "", p.errorf("invalid \\u escape: %v", err)
			}
			out.WriteRune(rune(value))
			p.pos += end + 1
		default:
			if esc >= '0' && esc <= '9' {
				digits := string(esc)
				for len(digits) < 3 && p.pos < len(p.src) && p.src[p.pos] >= '0' && p.src[p.pos] <= '9' {
					digits += string(p.src[p.pos])
					p.pos++
				}
				value, err := strconv.ParseUint(digits, 10, 8)
				if err != nil {
					return "", p.errorf("invalid decimal escape %q", digits)
				}
				out.WriteByte(byte(value))
			} else {
				out.WriteByte(esc)
			}
		}
	}
	return "", p.errorf("unterminated string")
}

func (p *parser) parseNumber() (any, error) {
	start := p.pos
	if p.peek() == '-' {
		p.pos++
	}
	if strings.HasPrefix(p.src[p.pos:], "0x") || strings.HasPrefix(p.src[p.pos:], "0X") {
		p.pos += 2
		hexStart := p.pos
		for p.pos < len(p.src) && strings.ContainsRune("0123456789abcdefABCDEF.", rune(p.src[p.pos])) {
			p.pos++
		}
		text := p.src[hexStart:p.pos]
		if strings.Contains(text, ".") {
			value, err := strconv.ParseFloat("0x"+text, 64)
			if err != nil {
				return nil, p.errorf("invalid hex number %q", p.src[start:p.pos])
			}
			return value, nil
		}
		value, err := strconv.ParseInt(p.src[start:p.pos], 0, 64)
		if err != nil {
			return nil, p.errorf("invalid hex number %q", p.src[start:p.pos])
		}
		return value, nil
	}
	isFloat := false
	for p.pos < len(p.src) {
		ch := p.src[p.pos]
		if ch >= '0' && ch <= '9' {
			p.pos++
			continue
		}
		if ch == '.' || ch == 'e' || ch == 'E' {
			isFloat = true
			p.pos++
			if (ch == 'e' || ch == 'E') && p.pos < len(p.src) && (p.src[p.pos] == '+' || p.src[p.pos] == '-') {
				p.pos++
			}
			continue
		}
		break
	}
	text := p.src[start:p.pos]
	if !isFloat {
		if value, err := strconv.ParseInt(text, 10, 64); err == nil {
			return value, nil
		}
	}
	value, err := strconv.ParseFloat(text, 64)
	if err != nil {
		return nil, p.errorf("invalid number %q", text)
	}
	return value, nil
}

func (p *parser) parseTable() (any, error) {
	p.pos++ // '{'
	array := make([]any, 0)
	object := make(map[string]any)
	nextIndex := int64(1)
	useObject := false
	flushArray := func() {
		for i, item := range array {
			object[strconv.FormatInt(int64(i+1), 10)] = item
		}
		array = array[:0]
		useObject = true
	}
	for {
		p.skipSpace()
		ch := p.peek()
		if ch == '}' {
			p.pos++
			break
		}
		if ch == 0 {
			return nil, p.errorf("unterminated table")
		}
		if ch == '[' && !p.isLongStringStart() {
			saved := p.pos
			p.pos++
			p.skipSpace()
			keyValue, err := p.parseValue()
			if err != nil {
				return nil, err
			}
			p.skipSpace()
			if p.peek() != ']' {
				return nil, p.errorf("expected ']' in table key")
			}
			p.pos++
			p.skipSpace()
			if p.peek() != '=' {
				p.pos = saved
				return nil, p.errorf("expected '=' after table key")
			}
			p.pos++
			value, err := p.parseValue()
			if err != nil {
				return nil, err
			}
			key, err := tableKey(keyValue)
			if err != nil {
				return nil, p.errorf("%v", err)
			}
			_, numericLiteral := keyValue.(int64)
			if !useObject && numericLiteral {
				if numericKey, isNum := parseArrayIndex(key); isNum && numericKey == nextIndex {
					array = append(array, value)
					nextIndex++
				} else {
					flushArray()
					object[key] = value
				}
			} else {
				if !useObject {
					flushArray()
				}
				object[key] = value
			}
		} else if isIdentStart(ch) {
			saved := p.pos
			name := p.consumeIdent()
			p.skipSpace()
			if p.peek() != '=' {
				p.pos = saved
				value, err := p.parseValue()
				if err != nil {
					return nil, err
				}
				if !useObject {
					array = append(array, value)
				} else {
					object[name] = value
				}
			} else {
				p.pos++
				value, err := p.parseValue()
				if err != nil {
					return nil, err
				}
				if !useObject {
					flushArray()
				}
				object[name] = value
			}
		} else {
			value, err := p.parseValue()
			if err != nil {
				return nil, err
			}
			if !useObject {
				array = append(array, value)
			} else {
				object[strconv.FormatInt(nextIndex, 10)] = value
				nextIndex++
			}
		}
		p.skipSpace()
		if p.peek() == ',' || p.peek() == ';' {
			p.pos++
		}
	}
	if useObject {
		return object, nil
	}
	return array, nil
}

func tableKey(value any) (string, error) {
	switch key := value.(type) {
	case string:
		return key, nil
	case int64:
		return strconv.FormatInt(key, 10), nil
	case float64:
		if key == float64(int64(key)) {
			return strconv.FormatInt(int64(key), 10), nil
		}
		return strconv.FormatFloat(key, 'g', -1, 64), nil
	default:
		return "", fmt.Errorf("unsupported table key type %T", value)
	}
}

func parseArrayIndex(key string) (int64, bool) {
	n, err := strconv.ParseInt(key, 10, 64)
	return n, err == nil
}

func (p *parser) consumeIdent() string {
	start := p.pos
	for p.pos < len(p.src) && (isIdentRune(p.src[p.pos]) || p.src[p.pos] == '_') {
		p.pos++
	}
	return p.src[start:p.pos]
}

func isIdentStart(ch byte) bool {
	return (ch >= 'a' && ch <= 'z') || (ch >= 'A' && ch <= 'Z') || ch == '_'
}

func isIdentRune(ch byte) bool {
	return isIdentStart(ch) || (ch >= '0' && ch <= '9')
}

// ToJSON marshals a parsed value.
func ToJSON(value any) ([]byte, error) {
	return json.Marshal(value)
}
