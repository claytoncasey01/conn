package js

import (
	"math"
	"strings"
	"time"
	"unicode/utf16"
)

const maxTime = 8.64e15

const (
	yearDigits      = 4
	yearDigitsLong  = 6
	fieldDigits     = 2
	fractionDigits  = 3
	maxMonth        = 12
	maxDay          = 31
	maxHour         = 24
	maxMinute       = 59
	maxSecond       = 59
	msPerSecond     = 1000
	maxOffsetMinute = 59
	minutesPerHour  = 60
	digitBase       = 10
)

const replacement = '�'

// DateParse is Date.parse(text) in the local time zone.
func DateParse(text string) float64 {
	return DateParseIn(text, time.Now().Location())
}

// DateParseIn is Date.parse(text) with local times read in loc.
func DateParseIn(text string, loc *time.Location) float64 {
	reader := dateReader{text: text, at: 0}

	parts, valid := reader.date()
	if !valid {
		return math.NaN()
	}

	if reader.done() {
		return utcMs(parts)
	}

	timed, zoned, valid := reader.clock(parts)
	if !valid {
		return math.NaN()
	}

	if !reader.done() {
		return math.NaN()
	}

	if zoned {
		offset := float64(timed.offsetMinutes) * float64(time.Minute/time.Millisecond)

		return inRange(utcMs(timed) - offset)
	}

	local := time.Date(timed.year, time.Month(timed.month), timed.day, timed.hour, timed.minute,
		timed.second, timed.ms*int(time.Millisecond), loc)

	return inRange(float64(local.UnixMilli()))
}

// Cut is the first units UTF-16 code units of text (all of it when shorter).
func Cut(text string, units int) string {
	if units <= 0 {
		return ""
	}

	encoded := utf16.Encode([]rune(text))
	if units >= len(encoded) {
		return text
	}

	if isHighSurrogate(encoded[units-1]) {
		return string(utf16.Decode(encoded[:units-1])) + string(replacement)
	}

	return string(utf16.Decode(encoded[:units]))
}

// Clip is text on one line, cut to units UTF-16 code units and ended with an ellipsis.
func Clip(text string, units int) string {
	one := Trim(CollapseSpace(text))
	if Len(one) <= units {
		return one
	}

	return Cut(one, units-1) + "…"
}

// Num is a number that goes into JSON as JSON.stringify writes it: NaN and the infinities as null.
type Num float64

// MarshalJSON writes the number as JavaScript prints it.
func (n Num) MarshalJSON() ([]byte, error) { return []byte(Number(float64(n))), nil }

type dateParts struct {
	year, month, day, hour, minute, second, ms int
	offsetMinutes                              int
}

type dateReader struct {
	text string
	at   int
}

func (r *dateReader) done() bool { return r.at == len(r.text) }

func (r *dateReader) peek() byte {
	if r.done() {
		return 0
	}

	return r.text[r.at]
}

func (r *dateReader) digits(count int) (int, bool) {
	if r.at+count > len(r.text) {
		return 0, false
	}

	value := 0

	for _, char := range []byte(r.text[r.at : r.at+count]) {
		if !isDigit(char) {
			return 0, false
		}

		value = value*digitBase + int(char-'0')
	}

	r.at += count

	return value, true
}

func (r *dateReader) field(separator byte, lowest, highest int) (int, bool) {
	if r.peek() != separator {
		return 0, false
	}

	r.at++

	value, valid := r.digits(fieldDigits)
	if !valid {
		return 0, false
	}

	if value < lowest {
		return 0, false
	}

	return value, value <= highest
}

func (r *dateReader) year() (int, bool) {
	sign := r.peek()
	if sign != '+' {
		if sign != '-' {
			return r.digits(yearDigits)
		}
	}

	r.at++

	value, valid := r.digits(yearDigitsLong)
	if sign == '-' {
		value = -value
	}

	return value, valid
}

func (r *dateReader) date() (dateParts, bool) {
	parts := dateParts{
		year: 0, month: 1, day: 1, hour: 0, minute: 0, second: 0, ms: 0,
		offsetMinutes: 0,
	}

	year, valid := r.year()
	if !valid {
		return parts, false
	}

	parts.year = year

	if r.peek() != '-' {
		return parts, true
	}

	parts.month, valid = r.field('-', 1, maxMonth)
	if !valid {
		return parts, false
	}

	if r.peek() != '-' {
		return parts, true
	}

	parts.day, valid = r.field('-', 1, maxDay)

	return parts, valid
}

func (r *dateReader) clock(parts dateParts) (dateParts, bool, bool) {
	switch r.peek() {
	case 'T', 't', ' ':
		r.at++
	default:
		return parts, false, false
	}

	hour, valid := r.digits(fieldDigits)
	if !valid {
		return parts, false, false
	}

	parts.hour = hour

	parts.minute, valid = r.field(':', 0, maxMinute)
	if !valid {
		return parts, false, false
	}

	if r.peek() == ':' {
		parts.second, valid = r.field(':', 0, maxSecond)
		if !valid {
			return parts, false, false
		}

		parts.ms = r.fraction()
	}

	if !validHour(parts) {
		return parts, false, false
	}

	return r.zone(parts)
}

func validHour(parts dateParts) bool {
	if parts.hour < maxHour {
		return true
	}

	if parts.hour > maxHour {
		return false
	}

	return parts.minute+parts.second+parts.ms == 0
}

func (r *dateReader) fraction() int {
	if r.peek() != '.' {
		return 0
	}

	start := r.at + 1
	end := start

	for end < len(r.text) {
		if !isDigit(r.text[end]) {
			break
		}

		end++
	}

	if end == start {
		return 0
	}

	r.at = end

	kept := r.text[start:min(end, start+fractionDigits)]
	kept += strings.Repeat("0", fractionDigits-len(kept))

	value := 0
	for _, char := range []byte(kept) {
		value = value*digitBase + int(char-'0')
	}

	return value
}

func (r *dateReader) zone(parts dateParts) (dateParts, bool, bool) {
	sign := r.peek()

	switch sign {
	case 'Z', 'z':
		r.at++

		return parts, true, true
	case '+', '-':
		r.at++
	default:
		return parts, false, true
	}

	hours, valid := r.digits(fieldDigits)
	if !valid {
		return parts, false, false
	}

	if r.peek() == ':' {
		r.at++
	}

	minutes, valid := r.digits(fieldDigits)
	if !valid {
		return parts, false, false
	}

	if hours >= maxHour {
		return parts, false, false
	}

	if minutes > maxOffsetMinute {
		return parts, false, false
	}

	parts.offsetMinutes = hours*minutesPerHour + minutes
	if sign == '-' {
		parts.offsetMinutes = -parts.offsetMinutes
	}

	return parts, true, true
}

func utcMs(parts dateParts) float64 {
	moment := time.Date(parts.year, time.Month(parts.month), parts.day, parts.hour, parts.minute,
		parts.second, parts.ms*int(time.Millisecond), time.UTC)

	return inRange(float64(moment.UnixMilli()))
}

func inRange(ms float64) float64 {
	if math.Abs(ms) > maxTime {
		return math.NaN()
	}

	return ms
}

// CutFrom is text.slice(start) for start >= 0, in UTF-16 units.
func CutFrom(text string, start int) string {
	encoded := utf16.Encode([]rune(text))
	if start >= len(encoded) {
		return ""
	}

	if start <= 0 {
		return text
	}

	if encoded[start] >= surrogateLowFirst {
		if encoded[start] < surrogateLowFirst+surrogateLowFirst-surrogateHighFirst {
			return string(replacement) + string(utf16.Decode(encoded[start+1:]))
		}
	}

	return string(utf16.Decode(encoded[start:]))
}
