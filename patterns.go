package crawlerdetect

import (
	"fmt"
	"regexp"
	"regexp/syntax"
	"strings"
)

// defaultMaxExclusionMatchRunes bounds the maximum match length of any custom
// exclusion pattern so repeated exclusion stripping remains linear in input length.
const defaultMaxExclusionMatchRunes = 256

// exclusionWhitespace is what PCRE's \s matches in PHP's exclusion pattern: the
// bytes trim() removes, plus form feed.
const exclusionWhitespace = `[\t\n\x0B\f\r ]`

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

// preparePattern parses pattern with Go's regexp/syntax parser and rewrites
// the AST for ASCII-only case-insensitive matching against ASCII-lowercased
// input. Non-ASCII literals and class members are preserved verbatim, and
// explicit inline (?i) / (?-i) flag directives are rejected.
func preparePattern(pattern string) (string, error) {
	re, err := syntax.Parse(pattern, syntax.Perl)
	if err != nil {
		return "", ErrInvalidPattern
	}
	if hasExplicitInlineIFlag(pattern) {
		return "", ErrInvalidPattern
	}
	if err := rewriteASCIIFoldAST(re); err != nil {
		return "", err
	}
	return re.String(), nil
}

// hasExplicitInlineIFlag scans a validated Go Perl RE2 pattern for explicit
// inline (?...i...) or (?...-i...) flag directives outside character classes
// and \Q...\E literal quotes.
func hasExplicitInlineIFlag(pattern string) bool {
	inClass := false
	classFirst := false
	for i := 0; i < len(pattern); {
		if inClass {
			switch pattern[i] {
			case '\\':
				i += 2
				classFirst = false
			case '[':
				if end, ok := posixClassEnd(pattern, i); ok {
					i = end
					classFirst = false
				} else {
					i++
					classFirst = false
				}
			case ']':
				if !classFirst {
					inClass = false
				} else {
					classFirst = false
				}
				i++
			default:
				i++
				classFirst = false
			}
			continue
		}

		switch pattern[i] {
		case '\\':
			if i+1 < len(pattern) && pattern[i+1] == 'Q' {
				if end := strings.Index(pattern[i+2:], `\E`); end >= 0 {
					i += 2 + end + 2
				} else {
					return false
				}
			} else {
				i += 2
			}
		case '[':
			inClass = true
			classFirst = true
			i++
			if i < len(pattern) && pattern[i] == '^' {
				i++
			}
		case '(':
			if i+1 < len(pattern) && pattern[i+1] == '?' {
				j := i + 2
				if strings.HasPrefix(pattern[j:], "P<") || strings.HasPrefix(pattern[j:], "<") {
					if end := strings.IndexByte(pattern[j:], '>'); end >= 0 {
						i = j + end + 1
						continue
					}
					return false
				}
				for j < len(pattern) && pattern[j] != ':' && pattern[j] != ')' {
					if pattern[j] == 'i' {
						return true
					}
					j++
				}
				i = j + 1
				continue
			}
			i++
		default:
			i++
		}
	}
	return false
}

// posixClassEnd reports whether pattern[i:] starts with a Go RE2 POSIX class
// ([:name:] or [:^name:]) and returns the index immediately after ":".
func posixClassEnd(pattern string, i int) (int, bool) {
	if !strings.HasPrefix(pattern[i:], "[:") {
		return 0, false
	}
	rest := pattern[i+2:]
	end := strings.Index(rest, ":]")
	if end <= 0 {
		return 0, false
	}
	name := rest[:end]
	name = strings.TrimPrefix(name, "^")
	switch name {
	case "alnum", "alpha", "ascii", "blank", "cntrl", "digit", "graph",
		"lower", "print", "punct", "space", "upper", "word", "xdigit":
		return i + 2 + end + 2, true
	default:
		return 0, false
	}
}

func rewriteASCIIFoldAST(node *syntax.Regexp) error {
	if node == nil {
		return nil
	}
	node.Flags &^= syntax.FoldCase
	switch node.Op {
	case syntax.OpLiteral:
		for i, r := range node.Rune {
			if r >= 'A' && r <= 'Z' {
				node.Rune[i] = r + ('a' - 'A')
			}
		}
		return nil
	case syntax.OpCharClass:
		negated := strings.HasPrefix(node.String(), "[^")
		runes := foldASCIIClass(node.Rune, negated)
		if len(runes) == 0 {
			return ErrInvalidPattern
		}
		node.Rune = runes
		return nil
	}
	for _, sub := range node.Sub {
		if err := rewriteASCIIFoldAST(sub); err != nil {
			return err
		}
	}
	return nil
}

// foldASCIIClass rewrites only the ASCII portion [0x00..0x7F] of an
// OpCharClass for ASCII case-insensitive matching against ASCII-lowercased
// input, leaving all non-ASCII runes [0x80..MaxRune] untouched.
func foldASCIIClass(pairs []rune, negated bool) []rune {
	var ascii [128]bool
	for i := 0; i+1 < len(pairs); i += 2 {
		lo, hi := pairs[i], pairs[i+1]
		if lo > 0x7f {
			break
		}
		if hi > 0x7f {
			hi = 0x7f
		}
		for r := lo; r <= hi; r++ {
			ascii[r] = true
		}
	}

	var folded [128]bool
	for r := 0; r < 128; r++ {
		if r >= 'A' && r <= 'Z' {
			continue
		}
		if r >= 'a' && r <= 'z' {
			upper := r - ('a' - 'A')
			if negated {
				folded[r] = ascii[r] && ascii[upper]
			} else {
				folded[r] = ascii[r] || ascii[upper]
			}
		} else {
			folded[r] = ascii[r]
		}
	}

	out := make([]rune, 0, len(pairs)+4)
	for r := 0; r < 128; {
		if !folded[r] {
			r++
			continue
		}
		start := r
		for r+1 < 128 && folded[r+1] {
			r++
		}
		out = appendMergedRange(out, rune(start), rune(r))
		r++
	}
	for i := 0; i+1 < len(pairs); i += 2 {
		lo, hi := pairs[i], pairs[i+1]
		if hi < 0x80 {
			continue
		}
		if lo < 0x80 {
			lo = 0x80
		}
		out = appendMergedRange(out, lo, hi)
	}
	return out
}

func appendMergedRange(pairs []rune, lo, hi rune) []rune {
	if n := len(pairs); n >= 2 && pairs[n-1]+1 >= lo {
		if hi > pairs[n-1] {
			pairs[n-1] = hi
		}
		return pairs
	}
	return append(pairs, lo, hi)
}

// validateCustomExclusion ensures a custom exclusion pattern cannot match the
// empty string and has a bounded maximum match length so repeated exclusion
// stripping runs in linear time in the input size.
func validateCustomExclusion(pattern string) error {
	re, err := syntax.Parse(pattern, syntax.Perl)
	if err != nil {
		return ErrInvalidPattern
	}
	if canMatchEmpty(re) {
		return ErrInvalidPattern
	}
	maxRunes, bounded := maxMatchRunes(re, defaultMaxExclusionMatchRunes)
	if !bounded || maxRunes <= 0 || maxRunes > defaultMaxExclusionMatchRunes {
		return ErrInvalidPattern
	}
	return nil
}

func canMatchEmpty(re *syntax.Regexp) bool {
	if re == nil {
		return true
	}
	switch re.Op {
	case syntax.OpNoMatch:
		return false
	case syntax.OpEmptyMatch,
		syntax.OpBeginLine, syntax.OpEndLine,
		syntax.OpBeginText, syntax.OpEndText,
		syntax.OpWordBoundary, syntax.OpNoWordBoundary:
		return true
	case syntax.OpLiteral:
		return len(re.Rune) == 0
	case syntax.OpCharClass, syntax.OpAnyCharNotNL, syntax.OpAnyChar:
		return false
	case syntax.OpCapture:
		return len(re.Sub) == 0 || canMatchEmpty(re.Sub[0])
	case syntax.OpStar, syntax.OpQuest:
		return true
	case syntax.OpPlus:
		return len(re.Sub) == 0 || canMatchEmpty(re.Sub[0])
	case syntax.OpRepeat:
		return re.Min == 0 || len(re.Sub) == 0 || canMatchEmpty(re.Sub[0])
	case syntax.OpConcat:
		for _, sub := range re.Sub {
			if !canMatchEmpty(sub) {
				return false
			}
		}
		return true
	case syntax.OpAlternate:
		for _, sub := range re.Sub {
			if canMatchEmpty(sub) {
				return true
			}
		}
		return false
	default:
		return true
	}
}

func maxMatchRunes(re *syntax.Regexp, limit int) (int, bool) {
	if re == nil {
		return 0, true
	}
	switch re.Op {
	case syntax.OpNoMatch, syntax.OpEmptyMatch,
		syntax.OpBeginLine, syntax.OpEndLine,
		syntax.OpBeginText, syntax.OpEndText,
		syntax.OpWordBoundary, syntax.OpNoWordBoundary:
		return 0, true
	case syntax.OpLiteral:
		return len(re.Rune), len(re.Rune) <= limit
	case syntax.OpCharClass, syntax.OpAnyCharNotNL, syntax.OpAnyChar:
		return 1, 1 <= limit
	case syntax.OpCapture:
		if len(re.Sub) == 0 {
			return 0, true
		}
		return maxMatchRunes(re.Sub[0], limit)
	case syntax.OpQuest:
		if len(re.Sub) == 0 {
			return 0, true
		}
		return maxMatchRunes(re.Sub[0], limit)
	case syntax.OpStar, syntax.OpPlus:
		return 0, false
	case syntax.OpRepeat:
		if re.Max < 0 || len(re.Sub) == 0 {
			return 0, false
		}
		if re.Max == 0 {
			return 0, true
		}
		child, ok := maxMatchRunes(re.Sub[0], limit)
		if !ok {
			return 0, false
		}
		if child > 0 && re.Max > limit/child {
			return 0, false
		}
		return child * re.Max, true
	case syntax.OpConcat:
		total := 0
		for _, sub := range re.Sub {
			n, ok := maxMatchRunes(sub, limit-total)
			if !ok || n > limit-total {
				return 0, false
			}
			total += n
		}
		return total, true
	case syntax.OpAlternate:
		best := 0
		for _, sub := range re.Sub {
			n, ok := maxMatchRunes(sub, limit)
			if !ok {
				return 0, false
			}
			if n > best {
				best = n
			}
		}
		return best, true
	default:
		return 0, false
	}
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
	patterns, ok, err := joinPatterns(bundled, custom)
	if !ok || err != nil {
		return nil, err
	}
	return compilePattern(patterns)
}

// compileExclusionPattern builds PHP's exclusion pattern, `(?:\s*<exclusions>)+\s*`:
// a run of exclusions together with the whitespace around it.
func compileExclusionPattern(bundled, custom []string) (*regexp.Regexp, error) {
	patterns, ok, err := joinPatterns(bundled, custom)
	if !ok || err != nil {
		return nil, err
	}
	return compilePattern("(?:" + exclusionWhitespace + "*" + patterns + ")+" + exclusionWhitespace + "*")
}

// joinPatterns folds each pattern and wraps it in its own group, so a pattern's
// inline flags cannot affect other alternatives. ok is false without patterns.
func joinPatterns(bundled, custom []string) (patterns string, ok bool, err error) {
	if len(bundled)+len(custom) == 0 {
		return "", false, nil
	}
	groups := make([]string, 0, len(bundled)+len(custom))
	for _, list := range [][]string{bundled, custom} {
		for _, pattern := range list {
			folded, err := preparePattern(pattern)
			if err != nil {
				return "", false, err
			}
			groups = append(groups, "(?:"+folded+")")
		}
	}
	return CompileRegex(groups), true, nil
}

func compilePattern(pattern string) (*regexp.Regexp, error) {
	re, err := regexp.Compile(pattern)
	if err != nil {
		return nil, fmt.Errorf("%w: cannot compile pattern group", ErrInvalidPattern)
	}
	return re, nil
}

// stripExclusions replaces each run of exclusions and the whitespace around it
// with one space, as PHP's CrawlerDetect::isCrawler() does. The space keeps
// neighbouring tokens apart and leaves ^ and $ anchors where they were.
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
		stripped.WriteByte(' ')
		start = match[1]
	}
	stripped.WriteString(input[start:])
	return stripped.String()
}
