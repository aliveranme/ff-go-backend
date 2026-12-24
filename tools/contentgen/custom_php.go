package main

import (
	"fmt"
	"strconv"
	"strings"
)

func init() {
	customGenerators["mapshop/assets/wish_rewards.json"] = genMapshopWishRewards
}

func genMapshopWishRewards(files map[string][]byte, _ *luaLoader) (any, error) {
	raw, ok := files["php/WishConfig.php"]
	if !ok {
		return nil, fmt.Errorf("missing official PHP source php/WishConfig.php")
	}
	value, err := parsePHPProperty(string(raw), "reward_conf")
	if err != nil {
		return nil, fmt.Errorf("WishConfig::$reward_conf: %w", err)
	}
	table, ok := value.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("WishConfig::$reward_conf is %T, want associative array", value)
	}
	return table, nil
}

// parsePHPProperty extracts a static array property literal (`static public
// $name = array(...);`) without executing PHP.
func parsePHPProperty(src, name string) (any, error) {
	marker := "$" + name
	searchFrom := 0
	for {
		idx := strings.Index(src[searchFrom:], marker)
		if idx < 0 {
			return nil, fmt.Errorf("property %s not found", marker)
		}
		idx += searchFrom
		rest := src[idx+len(marker):]
		trimmed := strings.TrimLeft(rest, " \t\r\n")
		if strings.HasPrefix(trimmed, "=") {
			start := idx + len(marker) + (len(rest) - len(trimmed)) + 1
			parser := &phpParser{src: src, pos: start}
			value, err := parser.parseValue()
			if err != nil {
				return nil, err
			}
			return value, nil
		}
		searchFrom = idx + len(marker)
	}
}

type phpParser struct {
	src string
	pos int
}

func (p *phpParser) skipSpace() {
	for p.pos < len(p.src) {
		ch := p.src[p.pos]
		switch {
		case ch == ' ' || ch == '\t' || ch == '\r' || ch == '\n':
			p.pos++
		case strings.HasPrefix(p.src[p.pos:], "//"), ch == '#':
			for p.pos < len(p.src) && p.src[p.pos] != '\n' {
				p.pos++
			}
		case strings.HasPrefix(p.src[p.pos:], "/*"):
			end := strings.Index(p.src[p.pos+2:], "*/")
			if end < 0 {
				p.pos = len(p.src)
			} else {
				p.pos += 2 + end + 2
			}
		default:
			return
		}
	}
}

func (p *phpParser) peek() byte {
	if p.pos >= len(p.src) {
		return 0
	}
	return p.src[p.pos]
}

func (p *phpParser) parseValue() (any, error) {
	p.skipSpace()
	if p.pos >= len(p.src) {
		return nil, fmt.Errorf("unexpected end of PHP literal")
	}
	ch := p.peek()
	switch {
	case ch == '\'' || ch == '"':
		return p.parseString()
	case ch == '[':
		return p.parseArray(']')
	case ch == '-' || (ch >= '0' && ch <= '9'):
		return p.parseNumber()
	case isPHPIdentStart(ch):
		word := p.consumeIdent()
		switch strings.ToLower(word) {
		case "array":
			p.skipSpace()
			if p.peek() != '(' {
				return nil, fmt.Errorf("expected '(' after array")
			}
			return p.parseArray(')')
		case "null":
			return nil, nil
		case "true":
			return true, nil
		case "false":
			return false, nil
		default:
			return nil, fmt.Errorf("unsupported PHP token %q", word)
		}
	default:
		return nil, fmt.Errorf("unexpected PHP character %q", ch)
	}
}

func (p *phpParser) parseArray(close byte) (any, error) {
	if p.peek() == '[' || p.peek() == '(' {
		p.pos++
	}
	object := map[string]any{}
	list := make([]any, 0)
	assoc := false
	for {
		p.skipSpace()
		if p.pos >= len(p.src) {
			return nil, fmt.Errorf("unterminated PHP array")
		}
		if p.peek() == close {
			p.pos++
			break
		}
		key, err := p.parseValue()
		if err != nil {
			return nil, err
		}
		p.skipSpace()
		if strings.HasPrefix(p.src[p.pos:], "=>") {
			p.pos += 2
			value, err := p.parseValue()
			if err != nil {
				return nil, err
			}
			assoc = true
			keyText := phpKeyString(key)
			object[keyText] = value
		} else {
			list = append(list, key)
		}
		p.skipSpace()
		if p.peek() == ',' {
			p.pos++
			continue
		}
	}
	if assoc {
		return object, nil
	}
	if len(list) == 0 {
		return object, nil
	}
	return list, nil
}

func phpKeyString(value any) string {
	switch typed := value.(type) {
	case string:
		return typed
	case int64:
		return strconv.FormatInt(typed, 10)
	case float64:
		return strconv.FormatFloat(typed, 'g', -1, 64)
	default:
		return fmt.Sprint(typed)
	}
}

func (p *phpParser) parseString() (string, error) {
	quote := p.peek()
	p.pos++
	var out strings.Builder
	for p.pos < len(p.src) {
		ch := p.src[p.pos]
		p.pos++
		if ch == quote {
			return out.String(), nil
		}
		if ch != '\\' {
			out.WriteByte(ch)
			continue
		}
		if p.pos >= len(p.src) {
			return "", fmt.Errorf("unterminated PHP string escape")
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
		case '\\', '\'', '"':
			out.WriteByte(esc)
		default:
			out.WriteByte(esc)
		}
	}
	return "", fmt.Errorf("unterminated PHP string")
}

func (p *phpParser) parseNumber() (any, error) {
	start := p.pos
	if p.peek() == '-' {
		p.pos++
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
		return nil, fmt.Errorf("invalid PHP number %q", text)
	}
	return value, nil
}

func (p *phpParser) consumeIdent() string {
	start := p.pos
	for p.pos < len(p.src) && isPHPIdentPart(p.src[p.pos]) {
		p.pos++
	}
	return p.src[start:p.pos]
}

func isPHPIdentStart(ch byte) bool {
	return ch == '_' || ch == '\\' || ch >= 'A' && ch <= 'Z' || ch >= 'a' && ch <= 'z'
}

func isPHPIdentPart(ch byte) bool {
	return isPHPIdentStart(ch) || ch >= '0' && ch <= '9'
}
