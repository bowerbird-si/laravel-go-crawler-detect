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
// input. Inline case-folding flags (?i) and (?-i) are rejected so callers
// cannot silently re-enable Unicode case folding or disable ASCII folding.
func preparePattern(pattern string) (string, error) {
	rePlain, err := syntax.Parse(pattern, syntax.Perl)
	if err != nil {
		return "", ErrInvalidPattern
	}
	if hasInlineFoldFlag(rePlain, true) {
		return "", ErrInvalidPattern
	}
	reFold, err := syntax.Parse(pattern, syntax.Perl|syntax.FoldCase)
	if err != nil {
		return "", ErrInvalidPattern
	}
	if hasInlineFoldFlag(reFold, false) {
		return "", ErrInvalidPattern
	}
	if err := rewriteASCIIFoldAST(reFold, rePlain); err != nil {
		return "", err
	}
	return reFold.String(), nil
}

// hasInlineFoldFlag reports whether re contains a node whose FoldCase flag
// differs from the parser's initial mode (detecting explicit (?i) or (?-i)).
func hasInlineFoldFlag(re *syntax.Regexp, wantFlag bool) bool {
	if re == nil {
		return false
	}
	switch re.Op {
	case syntax.OpLiteral, syntax.OpCharClass:
		has := re.Flags&syntax.FoldCase != 0
		if has == wantFlag {
			// For OpCharClass, syntax.Parse clears FoldCase after expanding
			// the class, so only check FoldCase when wantFlag is true.
			if re.Op == syntax.OpLiteral || wantFlag {
				return true
			}
		}
	}
	for _, sub := range re.Sub {
		if hasInlineFoldFlag(sub, wantFlag) {
			return true
		}
	}
	return false
}

// nonASCIIFoldPartners are the only two non-ASCII Unicode code points that
// simple-fold to ASCII letters: U+017F (long s -> s/S) and U+212A (Kelvin -> k/K).
var nonASCIIFoldPartners = [...]rune{'\u017f', '\u212a'}

func rewriteASCIIFoldAST(fold, plain *syntax.Regexp) error {
	if fold == nil {
		return nil
	}
	fold.Flags &^= syntax.FoldCase
	switch fold.Op {
	case syntax.OpLiteral:
		for i, r := range fold.Rune {
			if r >= 'A' && r <= 'Z' {
				fold.Rune[i] = r + ('a' - 'A')
			}
		}
		return nil
	case syntax.OpCharClass:
		runes := fold.Rune
		for c := rune('a'); c <= 'z'; c++ {
			if runeClassContains(runes, c) != runeClassContains(runes, c-('a'-'A')) {
				// Asymmetric ASCII letter membership under FoldCase means (?-i) was used.
				return ErrInvalidPattern
			}
		}
		for _, partner := range nonASCIIFoldPartners {
			if plain != nil && (plain.Op == syntax.OpCharClass || plain.Op == syntax.OpLiteral) {
				if plainNodeContains(plain, partner) {
					// If plain already gained partner only because of inline (?i),
					// detect that by checking whether plain had symmetric ASCII folding
					// for its partner letter ('s' or 'k') while partner is isolated.
					hasPrev := runeClassContains(plain.Rune, partner-1)
					hasNext := runeClassContains(plain.Rune, partner+1)
					if plain.Op == syntax.OpCharClass && !hasPrev && !hasNext &&
						((partner == '\u017f' && runeClassContains(plain.Rune, 's') && runeClassContains(plain.Rune, 'S')) ||
							(partner == '\u212a' && runeClassContains(plain.Rune, 'k') && runeClassContains(plain.Rune, 'K'))) {
						return ErrInvalidPattern
					}
					runes = addRuneToClass(runes, partner)
				} else {
					runes = removeRuneFromClass(runes, partner)
				}
			} else {
				// Fallback when syntax.Parse simplified plain and fold differently:
				// a negated class covers the neighbors of partner, whereas a positive
				// class that gained partner only via FoldCase has partner isolated.
				hasPrev := runeClassContains(runes, partner-1)
				hasNext := runeClassContains(runes, partner+1)
				if hasPrev && hasNext {
					runes = addRuneToClass(runes, partner)
				} else if !hasPrev && !hasNext {
					runes = removeRuneFromClass(runes, partner)
				}
			}
		}
		runes = removeRangeFromClass(runes, 'A', 'Z')
		if len(runes) == 0 {
			return ErrInvalidPattern
		}
		fold.Rune = runes
		return nil
	}

	var plainSubs []*syntax.Regexp
	if plain != nil && plain.Op == fold.Op && len(plain.Sub) == len(fold.Sub) {
		plainSubs = plain.Sub
	}
	for i, sub := range fold.Sub {
		var pSub *syntax.Regexp
		if plainSubs != nil {
			pSub = plainSubs[i]
		}
		if err := rewriteASCIIFoldAST(sub, pSub); err != nil {
			return err
		}
	}
	return nil
}

func plainNodeContains(node *syntax.Regexp, target rune) bool {
	switch node.Op {
	case syntax.OpLiteral:
		return len(node.Rune) == 1 && node.Rune[0] == target
	case syntax.OpCharClass:
		return runeClassContains(node.Rune, target)
	default:
		return false
	}
}

func runeClassContains(pairs []rune, target rune) bool {
	for i := 0; i+1 < len(pairs); i += 2 {
		if target >= pairs[i] && target <= pairs[i+1] {
			return true
		}
	}
	return false
}

func removeRuneFromClass(pairs []rune, target rune) []rune {
	return removeRangeFromClass(pairs, target, target)
}

func removeRangeFromClass(pairs []rune, lo, hi rune) []rune {
	out := make([]rune, 0, len(pairs)+2)
	for i := 0; i+1 < len(pairs); i += 2 {
		a, b := pairs[i], pairs[i+1]
		if b < lo || a > hi {
			out = append(out, a, b)
			continue
		}
		if a < lo {
			out = append(out, a, lo-1)
		}
		if b > hi {
			out = append(out, hi+1, b)
		}
	}
	return out
}

func addRuneToClass(pairs []rune, target rune) []rune {
	if runeClassContains(pairs, target) {
		return pairs
	}
	out := make([]rune, 0, len(pairs)+2)
	inserted := false
	for i := 0; i+1 < len(pairs); i += 2 {
		a, b := pairs[i], pairs[i+1]
		if !inserted && target < a {
			out = appendMergedRange(out, target, target)
			inserted = true
		}
		out = appendMergedRange(out, a, b)
	}
	if !inserted {
		out = appendMergedRange(out, target, target)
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
