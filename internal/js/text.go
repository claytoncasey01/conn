package js

import (
	"math"
	"math/big"
	"slices"
	"strings"
	"unicode"
	"unicode/utf16"
	"unicode/utf8"
)

const (
	asciiEnd        = 0x80
	minContinuation = 0x80
	maxContinuation = 0xbf
	minLeadTwo      = 0xc2
	maxLeadTwo      = 0xdf
	minLeadThree    = 0xe0
	maxLeadThree    = 0xef
	minLeadFour     = 0xf0
	maxLeadFour     = 0xf4

	minAfterE0 = 0xa0
	afterEDMax = 0x9f
	minAfterF0 = 0x90
	maxAfterF4 = 0x8f
	leadE0     = 0xe0
	leadED     = 0xed
	leadF0     = 0xf0
	leadF4     = 0xf4

	leadTwoBits      = 0x1f
	leadThreeBits    = 0x0f
	leadFourBits     = 0x07
	continuationBits = 0x3f
	continuationSize = 6

	fixedLimit = 1e21
)

type utf8State struct {
	codePoint rune
	needed    int
	seen      int
	lower     byte
	upper     byte
}

func newUTF8State() utf8State {
	return utf8State{
		codePoint: 0, needed: 0, seen: 0, lower: minContinuation, upper: maxContinuation,
	}
}

// DecodeUTF8 decodes bytes as UTF-8 the way TextDecoder does.
func DecodeUTF8(data []byte, stripBOM bool) string {
	if stripBOM {
		data = trimBOM(data)
	}

	if utf8.Valid(data) {
		return string(data)
	}

	var builder strings.Builder

	builder.Grow(len(data))

	state := newUTF8State()

	for index := 0; index < len(data); {
		char, advance := state.step(data[index])
		if char >= 0 {
			builder.WriteRune(char)
		}

		if advance {
			index++
		}
	}

	if state.needed != 0 {
		builder.WriteRune(utf8.RuneError)
	}

	return builder.String()
}

func trimBOM(data []byte) []byte {
	bom := []byte{0xef, 0xbb, 0xbf}
	if len(data) < len(bom) {
		return data
	}

	if slices.Equal(data[:len(bom)], bom) {
		return data[len(bom):]
	}

	return data
}

func (s *utf8State) step(current byte) (rune, bool) {
	if s.needed == 0 {
		return s.lead(current), true
	}

	if !within(current, s.lower, s.upper) {
		*s = newUTF8State()

		return utf8.RuneError, false
	}

	s.lower, s.upper = minContinuation, maxContinuation
	s.codePoint = s.codePoint<<continuationSize | rune(current&continuationBits)
	s.seen++

	if s.seen < s.needed {
		return -1, true
	}

	char := s.codePoint
	*s = newUTF8State()

	return char, true
}

func (s *utf8State) lead(current byte) rune {
	switch {
	case current < asciiEnd:
		return rune(current)
	case within(current, minLeadTwo, maxLeadTwo):
		s.needed, s.codePoint = 1, rune(current&leadTwoBits)
	case within(current, minLeadThree, maxLeadThree):
		s.needed, s.codePoint = 2, rune(current&leadThreeBits)
		s.narrow(current)
	case within(current, minLeadFour, maxLeadFour):
		s.needed, s.codePoint = 3, rune(current&leadFourBits)
		s.narrow(current)
	default:
		return utf8.RuneError
	}

	return -1
}

func within(current, lowest, highest byte) bool {
	if current < lowest {
		return false
	}

	return current <= highest
}

func (s *utf8State) narrow(lead byte) {
	switch lead {
	case leadE0:
		s.lower = minAfterE0
	case leadED:
		s.upper = afterEDMax
	case leadF0:
		s.lower = minAfterF0
	case leadF4:
		s.upper = maxAfterF4
	}
}

// QuoteClip is text cut to units UTF-16 code units, ended with "..." and quoted as JSON.
func QuoteClip(text string, units int) string {
	encoded := utf16.Encode([]rune(text))
	if len(encoded) <= units {
		return Stringify(text)
	}

	cut := encoded[:units]
	if !isHighSurrogate(cut[len(cut)-1]) {
		return Stringify(string(utf16.Decode(cut)) + "...")
	}

	quoted := Stringify(string(utf16.Decode(cut[:len(cut)-1])) + "...")
	lone := `\u` + hex4(cut[len(cut)-1])

	return quoted[:len(quoted)-len(`..."`)] + lone + `..."`
}

func hex4(unit uint16) string {
	const (
		nibbles   = 4
		nibbleBit = 4
	)

	out := make([]byte, nibbles)
	for index := range nibbles {
		shift := (nibbles - 1 - index) * nibbleBit
		out[index] = hexDigits[(unit>>shift)&0xf]
	}

	return string(out)
}

// CompareUTF16 orders two strings by their UTF-16 code units.
func CompareUTF16(left, right string) int {
	return slices.Compare(utf16.Encode([]rune(left)), utf16.Encode([]rune(right)))
}

// Fixed is value.toFixed(digits) for digits from 0 to 20.
func Fixed(value float64, digits int) string {
	if math.IsNaN(value) {
		return "NaN"
	}

	if math.Abs(value) >= fixedLimit {
		return Number(value)
	}

	sign := ""
	if value < 0 {
		sign = "-"
		value = -value
	}

	const decimalBase = 10

	half := big.NewRat(1, baseBinary)
	scale := new(big.Int).Exp(big.NewInt(decimalBase), big.NewInt(int64(digits)), nil)
	exact := new(big.Rat).SetFloat64(value)
	exact.Mul(exact, new(big.Rat).SetInt(scale))
	exact.Add(exact, half)

	rounded := new(big.Int).Quo(exact.Num(), exact.Denom())

	text := rounded.String()
	if digits == 0 {
		return sign + text
	}

	if len(text) <= digits {
		text = strings.Repeat("0", digits-len(text)+1) + text
	}

	return sign + text[:len(text)-digits] + "." + text[len(text)-digits:]
}

// Lower is String.prototype.toLowerCase.
func Lower(text string) string {
	runes := []rune(text)

	var builder strings.Builder

	for index, char := range runes {
		switch char {
		case capitalIWithDot:
			builder.WriteString("i̇")
		case capitalSigma:
			if finalSigma(runes, index) {
				builder.WriteRune(finalSmallSigma)
			} else {
				builder.WriteRune(smallSigma)
			}
		default:
			builder.WriteRune(unicode.ToLower(char))
		}
	}

	return builder.String()
}

const (
	capitalIWithDot = 'İ'
	capitalSigma    = 'Σ'
	smallSigma      = 'σ'
	finalSmallSigma = 'ς'
)

func finalSigma(runes []rune, index int) bool {
	before := false

	for at := index - 1; at >= 0; at-- {
		if caseIgnorable(runes[at]) {
			continue
		}

		before = cased(runes[at])

		break
	}

	if !before {
		return false
	}

	for at := index + 1; at < len(runes); at++ {
		if caseIgnorable(runes[at]) {
			continue
		}

		return !cased(runes[at])
	}

	return true
}

func cased(char rune) bool {
	if unicode.IsUpper(char) {
		return true
	}

	if unicode.IsLower(char) {
		return true
	}

	return unicode.IsTitle(char)
}

func caseIgnorable(char rune) bool {
	if unicode.In(char, unicode.Mn, unicode.Me, unicode.Cf, unicode.Lm, unicode.Sk) {
		return true
	}

	return strings.ContainsRune("'.:^`·‘’․‧", char)
}
