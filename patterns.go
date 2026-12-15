package crawlerdetect

import (
	"fmt"
	"regexp"
	"regexp/syntax"
	"strconv"
	"strings"
)

func lowerByte(b byte) byte {
	if b >= 'A' && b <= 'Z' {
		return b + ('a' - 'A')
	}
	return b
}

func lowerASCII(s string) string { return foldMatchInput(s, false) }

// The bundled patterns use only ASCII literals and classes. On this path,
// represent each high byte by one invalid UTF-8 byte so RE2's wildcard consumes
// it individually, as in PCRE without /u. Match indices remain byte offsets
// into the original input. Custom regular expressions use RE2's rune semantics.
func foldMatchInput(s string, byteMode bool) string {
	for i := 0; i < len(s); i++ {
		b := s[i]
		if b != foldMatchByte(b, byteMode) {
			buf := []byte(s)
			for j := i; j < len(buf); j++ {
				buf[j] = foldMatchByte(buf[j], byteMode)
			}
			return string(buf)
		}
	}
	return s
}

func foldMatchByte(b byte, byteMode bool) byte {
	if byteMode && b >= 0x80 {
		return 0x80
	}
	return lowerByte(b)
}

// preparePattern folds ASCII literals without applying RE2's Unicode case
// folding. Read regex syntax first so folding cannot turn invalid syntax into
// a valid expression (for example, \P{Z} must retain its meaning).
func preparePattern(pattern string) (string, error) {
	if _, err := syntax.Parse(pattern, syntax.Perl); err != nil {
		return "", ErrInvalidPattern
	}
	var folded strings.Builder
	folded.Grow(len(pattern))
	inClass := false
	classStart := 0
	for i := 0; i < len(pattern); {
		switch {
		case pattern[i] == '\\':
			escape, size := foldEscape(pattern[i:])
			folded.WriteString(escape)
			i += size
		case inClass && strings.HasPrefix(pattern[i:], "[:") && strings.Contains(pattern[i:], ":]"):
			end := i + strings.Index(pattern[i:], ":]") + 2
			class := pattern[i:end]
			class = strings.Replace(class, "upper:]", "lower:]", 1)
			folded.WriteString(class)
			i = end
		case !inClass && pattern[i] == '[':
			inClass = true
			classStart = i + 1
			if pattern[classStart] == '^' {
				classStart++
			}
			folded.WriteByte('[')
			i++
		case inClass && pattern[i] == ']' && i > classStart:
			inClass = false
			folded.WriteByte(']')
			i++
		case !inClass && strings.HasPrefix(pattern[i:], "(?"):
			end := i + groupPrefixLength(pattern[i:])
			prefix := pattern[i:end]
			if !strings.HasSuffix(prefix, ">") && strings.Contains(prefix, "i") {
				return "", ErrInvalidPattern
			}
			folded.WriteString(prefix)
			i = end
		default:
			folded.WriteByte(lowerByte(pattern[i]))
			i++
		}
	}
	return folded.String(), nil
}

// groupPrefixLength skips a validated RE2 group's name or flag directive.
func groupPrefixLength(pattern string) int {
	if strings.HasPrefix(pattern, "(?<") || strings.HasPrefix(pattern, "(?P<") {
		return strings.IndexByte(pattern, '>') + 1
	}
	return strings.IndexAny(pattern, ":)") + 1
}

func foldEscape(pattern string) (string, int) {
	switch pattern[1] {
	case 'Q':
		literal, _, closed := strings.Cut(pattern[2:], `\E`)
		size := len(literal) + 2
		if closed {
			size += 2
		}
		return `\Q` + lowerASCII(literal) + `\E`, size
	case 'p', 'P':
		if pattern[2] == '{' {
			size := strings.IndexByte(pattern, '}') + 1
			return pattern[:size], size
		}
		return pattern[:3], 3
	case 'x':
		size := 4
		digits := pattern[2:]
		if pattern[2] == '{' {
			size = strings.IndexByte(pattern, '}') + 1
			digits = pattern[3 : size-1]
		} else {
			digits = digits[:2]
		}
		return foldNumericEscape(pattern[:size], digits, 16)
	case '0', '1', '2', '3', '4', '5', '6', '7':
		size := 2
		for size < len(pattern) && size < 4 && pattern[size] >= '0' && pattern[size] <= '7' {
			size++
		}
		return foldNumericEscape(pattern[:size], pattern[1:size], 8)
	default:
		return pattern[:2], 2
	}
}

func foldNumericEscape(escape, digits string, base int) (string, int) {
	value, err := strconv.ParseUint(digits, base, 32)
	if err == nil && value >= 'A' && value <= 'Z' {
		return `\x` + strconv.FormatUint(value+('a'-'A'), 16), len(escape)
	}
	return escape, len(escape)
}

type matchSegment struct {
	regex  *regexp.Regexp
	prefix string
	suffix string
}

func (s matchSegment) find(input string) []int {
	if s.regex != nil {
		return s.regex.FindStringIndex(input)
	}
	for offset := 0; ; {
		index := strings.Index(input[offset:], s.prefix)
		if index == -1 {
			return nil
		}
		start := offset + index
		end := start + len(s.prefix)
		if !strings.HasPrefix(input[end:], s.suffix) {
			return []int{start, end}
		}
		// Advance one byte to allow overlapping literal prefixes.
		offset = start + 1
	}
}

// literalLookahead recognizes the one lookaround form supported for bundled
// crawler patterns. Custom expressions always go through the RE2 validator.
func literalLookahead(pattern string) (matchSegment, bool) {
	prefix, suffix, found := strings.Cut(pattern, "(?!")
	suffix, closed := strings.CutSuffix(suffix, ")")
	if !found || !closed {
		return matchSegment{}, false
	}
	before, ok := asciiLiteral(prefix)
	after, okSuffix := asciiLiteral(suffix)
	if !ok || !okSuffix {
		return matchSegment{}, false
	}
	return matchSegment{prefix: before, suffix: after}, true
}

func asciiLiteral(pattern string) (string, bool) {
	re, err := syntax.Parse(pattern, syntax.Perl)
	if err != nil || re.Op != syntax.OpLiteral || re.Flags&syntax.FoldCase != 0 {
		return "", false
	}
	for _, r := range re.Rune {
		if r >= 0x80 {
			return "", false
		}
	}
	return lowerASCII(string(re.Rune)), true
}

func compileSegments(bundled, custom []string) ([]matchSegment, error) {
	var segments []matchSegment
	start := 0
	for i, pattern := range bundled {
		if literal, ok := literalLookahead(pattern); ok {
			re, err := compilePatternGroup(bundled[start:i], nil)
			if err != nil {
				return nil, err
			}
			if re != nil {
				segments = append(segments, matchSegment{regex: re})
			}
			segments = append(segments, literal)
			start = i + 1
		}
	}
	re, err := compilePatternGroup(bundled[start:], custom)
	if err != nil {
		return nil, err
	}
	if re != nil {
		segments = append(segments, matchSegment{regex: re})
	}
	return segments, nil
}

func compilePatternGroup(bundled, custom []string) (*regexp.Regexp, error) {
	if len(bundled)+len(custom) == 0 {
		return nil, nil
	}
	patterns := make([]string, 0, len(bundled)+len(custom))
	for _, list := range [][]string{bundled, custom} {
		for _, pattern := range list {
			folded, err := preparePattern(pattern)
			if err != nil {
				return nil, err
			}
			// A pattern's inline flags cannot affect other alternatives.
			patterns = append(patterns, "(?:"+folded+")")
		}
	}
	re, err := regexp.Compile(CompileRegex(patterns))
	if err != nil {
		return nil, fmt.Errorf("%w: cannot compile pattern group", ErrInvalidPattern)
	}
	return re, nil
}

func (d *Detector) stripExclusions(input string) string {
	if d.exclusions == nil {
		return input
	}
	matches := d.exclusions.FindAllStringIndex(foldMatchInput(input, d.byteExclusions), -1)
	if len(matches) == 0 {
		return input
	}
	var stripped strings.Builder
	stripped.Grow(len(input))
	start := 0
	for _, match := range matches {
		stripped.WriteString(input[start:match[0]])
		start = match[1]
	}
	stripped.WriteString(input[start:])
	return stripped.String()
}
