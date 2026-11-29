package db

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode"
)

// TimeFormat is a fixed-width UTC timestamp layout. Every value is exactly 30
// ASCII characters, so SQLite's lexicographic TEXT ordering matches
// chronological ordering down to the nanosecond.
const TimeFormat = "2006-01-02T15:04:05.000000000Z"

// timeLayouts are accepted when reading timestamps written by this package,
// by SQLite's strftime defaults, by modernc.org/sqlite's default time.Time
// binding (time.Time.String), or by external tools using common formats.
var timeLayouts = []string{
	TimeFormat,
	time.RFC3339Nano,
	time.RFC3339,
	"2006-01-02 15:04:05.999999999-07:00",
	"2006-01-02 15:04:05.999999999 -0700 MST",
	"2006-01-02 15:04:05 -0700 MST",
	"2006-01-02 15:04:05",
	"2006-01-02",
}

// FormatTime renders t as a fixed-width UTC timestamp.
func FormatTime(t time.Time) string {
	return t.UTC().Format(TimeFormat)
}

// FormatNullTime renders t for SQL, returning nil for a nil timestamp.
func FormatNullTime(t *time.Time) any {
	if t == nil {
		return nil
	}
	return FormatTime(*t)
}

// Now returns the current time in TimeFormat.
func Now() string {
	return FormatTime(time.Now().UTC())
}

// ParseTime parses any timestamp layout Edition stores or accepts. The result
// is always UTC.
func ParseTime(raw string) (time.Time, error) {
	for _, layout := range timeLayouts {
		if t, err := time.Parse(layout, raw); err == nil {
			return t.UTC(), nil
		}
	}
	return time.Time{}, fmt.Errorf("parse time %q: unrecognized timestamp format", raw)
}

// ScanTime scans a timestamp column into dst. NULL scans as the zero time.
func ScanTime(dst *time.Time) sql.Scanner {
	return timeScanner{dst: dst}
}

type timeScanner struct {
	dst *time.Time
}

func (s timeScanner) Scan(src any) error {
	if s.dst == nil {
		return errors.New("scan time: nil destination")
	}
	switch v := src.(type) {
	case nil:
		*s.dst = time.Time{}
		return nil
	case time.Time:
		*s.dst = v.UTC()
		return nil
	case string:
		t, err := ParseTime(v)
		if err != nil {
			return err
		}
		*s.dst = t
		return nil
	case []byte:
		t, err := ParseTime(string(v))
		if err != nil {
			return err
		}
		*s.dst = t
		return nil
	default:
		return fmt.Errorf("scan time: unsupported type %T", src)
	}
}

// ScanNullTime scans a nullable timestamp column into dst. NULL or an empty
// string stores nil.
func ScanNullTime(dst **time.Time) sql.Scanner {
	return nullTimeScanner{dst: dst}
}

type nullTimeScanner struct {
	dst **time.Time
}

func (s nullTimeScanner) Scan(src any) error {
	if s.dst == nil {
		return errors.New("scan null time: nil destination")
	}
	switch v := src.(type) {
	case nil:
		*s.dst = nil
		return nil
	case time.Time:
		t := v.UTC()
		*s.dst = &t
		return nil
	case string:
		if v == "" {
			*s.dst = nil
			return nil
		}
		t, err := ParseTime(v)
		if err != nil {
			return err
		}
		*s.dst = &t
		return nil
	case []byte:
		if len(v) == 0 {
			*s.dst = nil
			return nil
		}
		t, err := ParseTime(string(v))
		if err != nil {
			return err
		}
		*s.dst = &t
		return nil
	default:
		return fmt.Errorf("scan null time: unsupported type %T", src)
	}
}

// JSONInt64s renders ids as a JSON array for storage in TEXT columns.
func JSONInt64s(ids []int64) string {
	if len(ids) == 0 {
		return "[]"
	}
	raw, err := json.Marshal(ids)
	if err != nil {
		return "[]"
	}
	return string(raw)
}

// JSONStrings renders vals as a JSON array for storage in TEXT columns.
func JSONStrings(vals []string) string {
	if len(vals) == 0 {
		return "[]"
	}
	raw, err := json.Marshal(vals)
	if err != nil {
		return "[]"
	}
	return string(raw)
}

// ScanInt64Slice scans a JSON array column into dst. NULL and empty arrays
// always produce a non-nil empty slice.
func ScanInt64Slice(dst *[]int64) sql.Scanner {
	return int64SliceScanner{dst: dst}
}

type int64SliceScanner struct {
	dst *[]int64
}

func (s int64SliceScanner) Scan(src any) error {
	if s.dst == nil {
		return errors.New("scan int64 slice: nil destination")
	}
	switch v := src.(type) {
	case nil:
		*s.dst = []int64{}
		return nil
	case string:
		return scanInt64SliceString(s.dst, v)
	case []byte:
		return scanInt64SliceString(s.dst, string(v))
	default:
		return fmt.Errorf("scan int64 slice: unsupported type %T", src)
	}
}

func scanInt64SliceString(dst *[]int64, raw string) error {
	if strings.TrimSpace(raw) == "" || strings.TrimSpace(raw) == "[]" {
		*dst = []int64{}
		return nil
	}
	out := []int64{}
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		return fmt.Errorf("scan int64 slice: %w", err)
	}
	if out == nil {
		out = []int64{}
	}
	*dst = out
	return nil
}

// ScanStringSlice scans a JSON array column into dst. NULL and empty arrays
// always produce a non-nil empty slice.
func ScanStringSlice(dst *[]string) sql.Scanner {
	return stringSliceScanner{dst: dst}
}

type stringSliceScanner struct {
	dst *[]string
}

func (s stringSliceScanner) Scan(src any) error {
	if s.dst == nil {
		return errors.New("scan string slice: nil destination")
	}
	switch v := src.(type) {
	case nil:
		*s.dst = []string{}
		return nil
	case string:
		return scanStringSliceString(s.dst, v)
	case []byte:
		return scanStringSliceString(s.dst, string(v))
	default:
		return fmt.Errorf("scan string slice: unsupported type %T", src)
	}
}

func scanStringSliceString(dst *[]string, raw string) error {
	if strings.TrimSpace(raw) == "" || strings.TrimSpace(raw) == "[]" {
		*dst = []string{}
		return nil
	}
	out := []string{}
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		return fmt.Errorf("scan string slice: %w", err)
	}
	if out == nil {
		out = []string{}
	}
	*dst = out
	return nil
}

// FormatFTSQuery converts arbitrary user search input into FTS5 MATCH syntax
// that cannot produce a syntax error. Terms are double-quoted; balanced
// "quoted phrases" keep their phrase semantics; a leading - marks an excluded
// term, emitted as NOT "term" only when at least one positive term exists.
//
// It returns "" when the input has no searchable letters or digits. Callers
// must omit the MATCH clause in that case: SQLite FTS5 rejects an empty MATCH
// pattern (MATCH with a zero-length string).
func FormatFTSQuery(raw string) string {
	tokens := parseFTSTokens(raw)

	positives := make([]string, 0, len(tokens))
	negatives := make([]string, 0, len(tokens))
	for _, token := range tokens {
		if !hasSearchableRune(token.text) {
			continue
		}
		quoted := `"` + strings.ReplaceAll(token.text, `"`, `""`) + `"`
		if token.negated {
			negatives = append(negatives, quoted)
		} else {
			positives = append(positives, quoted)
		}
	}

	// FTS5 has no unary NOT. If the user only supplied exclusions, search for
	// those terms instead of returning a query FTS5 would reject.
	if len(positives) == 0 {
		if len(negatives) == 0 {
			return ""
		}
		positives, negatives = negatives, nil
	}

	parts := make([]string, 0, len(positives)+len(negatives))
	parts = append(parts, positives...)
	for _, negative := range negatives {
		parts = append(parts, "NOT "+negative)
	}
	return strings.Join(parts, " ")
}

type ftsToken struct {
	text    string
	negated bool
}

// parseFTSTokens splits input into plain terms and quoted phrases. Unmatched
// quotes consume the remainder of the input, which keeps the output valid.
func parseFTSTokens(raw string) []ftsToken {
	runes := []rune(raw)
	tokens := make([]ftsToken, 0, 8)

	for i := 0; i < len(runes); {
		for i < len(runes) && unicode.IsSpace(runes[i]) {
			i++
		}
		if i >= len(runes) {
			break
		}

		negated := false
		if runes[i] == '-' {
			negated = true
			i++
			if i >= len(runes) {
				break
			}
		}

		var text []rune
		if runes[i] == '"' {
			i++
			for i < len(runes) && runes[i] != '"' {
				text = append(text, runes[i])
				i++
			}
			if i < len(runes) {
				i++ // closing quote
			}
			tokens = append(tokens, ftsToken{text: string(text), negated: negated})
			continue
		}

		for i < len(runes) && !unicode.IsSpace(runes[i]) && runes[i] != '"' {
			text = append(text, runes[i])
			i++
		}
		tokens = append(tokens, ftsToken{text: string(text), negated: negated})
		// A quote in the middle of a term starts a phrase on the next pass.
	}
	return tokens
}

// hasSearchableRune reports whether text contains at least one letter or
// digit. FTS5 rejects quoted strings that tokenize to nothing, so such terms
// are dropped.
func hasSearchableRune(text string) bool {
	for _, r := range text {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			return true
		}
	}
	return false
}
