package db_test

import (
	"context"
	"database/sql"
	"fmt"
	"testing"
	"time"

	"github.com/obra/edition/internal/db"
)

func TestTimeFormattingParsingAndScanning(t *testing.T) {
	base := time.Date(2026, 11, 29, 4, 5, 6, 123456789, time.UTC)

	if got := db.FormatTime(base); got != "2026-11-29T04:05:06.123456789Z" {
		t.Errorf("FormatTime = %q", got)
	}
	if got := len(db.FormatTime(base)); got != 30 {
		t.Errorf("FormatTime length = %d, want 30", got)
	}
	// A non-UTC location formats to the same instant in UTC.
	loc := time.FixedZone("offset", 3600)
	if got := db.FormatTime(base.In(loc)); got != db.FormatTime(base) {
		t.Errorf("FormatTime of non-UTC time = %q, want %q", got, db.FormatTime(base))
	}

	withoutFraction := time.Date(2026, 11, 29, 4, 5, 6, 0, time.UTC)
	parses := []struct {
		raw  string
		want time.Time
	}{
		{"2026-11-29T04:05:06.123456789Z", base},
		{"2026-11-29T05:05:06.123456789+01:00", base},
		{"2026-11-29T04:05:06Z", withoutFraction},
		{"2026-11-29 04:05:06.123456789+00:00", base},
		{"2026-11-29 05:05:06.123456789+01:00", base},
		{"2026-11-29 04:05:06.123456789 +0000 UTC", base},
		{"2026-11-29 05:05:06.123456789 +0100 CET", base},
		{"2026-11-29 04:05:06 +0000 UTC", withoutFraction},
		{"2026-11-29 04:05:06", withoutFraction},
		{"2026-11-29", time.Date(2026, 11, 29, 0, 0, 0, 0, time.UTC)},
	}
	for _, tc := range parses {
		got, err := db.ParseTime(tc.raw)
		if err != nil {
			t.Errorf("ParseTime(%q): %v", tc.raw, err)
			continue
		}
		if !got.Equal(tc.want) {
			t.Errorf("ParseTime(%q) = %v, want %v", tc.raw, got, tc.want)
		}
		if got.Location() != time.UTC {
			t.Errorf("ParseTime(%q) location = %v, want UTC", tc.raw, got.Location())
		}
	}
	if _, err := db.ParseTime("not a timestamp"); err == nil {
		t.Error("ParseTime accepted garbage")
	}
	if _, err := db.ParseTime(""); err == nil {
		t.Error("ParseTime accepted an empty string")
	}

	if got := db.FormatNullTime(nil); got != nil {
		t.Errorf("FormatNullTime(nil) = %v, want nil", got)
	}
	value := base
	if got := db.FormatNullTime(&value); got != db.FormatTime(base) {
		t.Errorf("FormatNullTime(&value) = %v, want %q", got, db.FormatTime(base))
	}

	now, err := db.ParseTime(db.Now())
	if err != nil {
		t.Fatalf("ParseTime(Now()) = %v", err)
	}
	if time.Since(now).Abs() > time.Minute {
		t.Errorf("Now() parsed as %v, far from current time", now)
	}

	// Direct scanner behavior for each source type.
	var scanned time.Time
	if err := db.ScanTime(&scanned).Scan("2026-11-29T04:05:06.123456789Z"); err != nil {
		t.Fatalf("ScanTime(string): %v", err)
	}
	if !scanned.Equal(base) {
		t.Errorf("ScanTime(string) = %v, want %v", scanned, base)
	}
	if err := db.ScanTime(&scanned).Scan([]byte("2026-11-29T04:05:06.123456789Z")); err != nil {
		t.Fatalf("ScanTime([]byte): %v", err)
	}
	if !scanned.Equal(base) {
		t.Errorf("ScanTime([]byte) = %v, want %v", scanned, base)
	}
	if err := db.ScanTime(&scanned).Scan(base); err != nil {
		t.Fatalf("ScanTime(time.Time): %v", err)
	}
	if !scanned.Equal(base) {
		t.Errorf("ScanTime(time.Time) = %v, want %v", scanned, base)
	}
	if err := db.ScanTime(&scanned).Scan(nil); err != nil {
		t.Fatalf("ScanTime(nil): %v", err)
	}
	if !scanned.IsZero() {
		t.Errorf("ScanTime(nil) = %v, want zero time", scanned)
	}
	if err := db.ScanTime(&scanned).Scan(int64(5)); err == nil {
		t.Error("ScanTime accepted an unsupported int64")
	}

	var nullable *time.Time
	if err := db.ScanNullTime(&nullable).Scan(nil); err != nil {
		t.Fatalf("ScanNullTime(nil): %v", err)
	}
	if nullable != nil {
		t.Errorf("ScanNullTime(nil) = %v, want nil", *nullable)
	}
	if err := db.ScanNullTime(&nullable).Scan(""); err != nil {
		t.Fatalf("ScanNullTime(empty): %v", err)
	}
	if nullable != nil {
		t.Errorf("ScanNullTime(empty) = %v, want nil", *nullable)
	}
	if err := db.ScanNullTime(&nullable).Scan([]byte{}); err != nil {
		t.Fatalf("ScanNullTime(empty bytes): %v", err)
	}
	if nullable != nil {
		t.Errorf("ScanNullTime(empty bytes) = %v, want nil", *nullable)
	}
	if err := db.ScanNullTime(&nullable).Scan("2026-11-29T04:05:06.123456789Z"); err != nil {
		t.Fatalf("ScanNullTime(string): %v", err)
	}
	if nullable == nil || !nullable.Equal(base) {
		t.Errorf("ScanNullTime(string) = %v, want %v", nullable, base)
	}
	if err := db.ScanNullTime(&nullable).Scan([]byte("2026-11-29 04:05:06")); err != nil {
		t.Fatalf("ScanNullTime([]byte): %v", err)
	}
	if nullable == nil || !nullable.Equal(time.Date(2026, 11, 29, 4, 5, 6, 0, time.UTC)) {
		t.Errorf("ScanNullTime([]byte) = %v", nullable)
	}
	if err := db.ScanNullTime(&nullable).Scan(base); err != nil {
		t.Fatalf("ScanNullTime(time.Time): %v", err)
	}
	if nullable == nil || !nullable.Equal(base) {
		t.Errorf("ScanNullTime(time.Time) = %v, want %v", nullable, base)
	}
	if err := db.ScanNullTime(&nullable).Scan(int64(5)); err == nil {
		t.Error("ScanNullTime accepted an unsupported int64")
	}

	// The scanners work through database/sql.
	d := db.NewTestDB(t)
	feedID := insertFeed(t, ctxForHelpers(t), d, "https://example.com/feed.xml", "Example")
	articleID := insertArticle(t, ctxForHelpers(t), d, feedID, "scan", "Scan", db.FormatTime(base))

	var published time.Time
	var readAt *time.Time
	if err := d.QueryRow(ctxForHelpers(t),
		`SELECT published_at, read_at FROM articles WHERE id = ?`, articleID).
		Scan(db.ScanTime(&published), db.ScanNullTime(&readAt)); err != nil {
		t.Fatalf("scan article timestamps: %v", err)
	}
	if !published.Equal(base) {
		t.Errorf("scanned published_at = %v, want %v", published, base)
	}
	if readAt != nil {
		t.Errorf("scanned read_at = %v, want nil", *readAt)
	}
}

func TestScanTimeAcceptsDriverWrittenTimestamps(t *testing.T) {
	ctx := ctxForHelpers(t)
	d := db.NewTestDB(t)
	feedID := insertFeed(t, ctx, d, "https://example.com/feed.xml", "Example")

	// modernc.org/sqlite binds time.Time with time.Time.String(), whose layout
	// differs from TimeFormat. Values written by the driver directly must scan
	// back cleanly.
	times := []time.Time{
		time.Date(2026, 11, 29, 4, 5, 6, 123456789, time.UTC),
		time.Date(2026, 11, 29, 4, 5, 6, 0, time.UTC),
		time.Date(2026, 11, 29, 5, 5, 6, 123456789, time.FixedZone("CET", 3600)),
	}
	for i, want := range times {
		guid := fmt.Sprintf("driver-time-%d", i)
		var articleID int64
		if err := d.WriteQueryRow(ctx, `
			INSERT INTO articles (feed_id, guid, url, title, published_at)
			VALUES (?, ?, ?, ?, ?) RETURNING id`,
			feedID, guid, "https://example.com/articles/"+guid, guid, want).Scan(&articleID); err != nil {
			t.Fatalf("insert driver-written time %v: %v", want, err)
		}
		var got time.Time
		if err := d.QueryRow(ctx,
			`SELECT published_at FROM articles WHERE id = ?`, articleID).
			Scan(db.ScanTime(&got)); err != nil {
			t.Fatalf("ScanTime of driver-written time %v: %v", want, err)
		}
		if !got.Equal(want) {
			t.Errorf("scanned driver-written time = %v, want %v", got, want)
		}
		if got.Location() != time.UTC {
			t.Errorf("scanned driver-written time location = %v, want UTC", got.Location())
		}
	}

	// ParseTime accepts the raw driver format directly.
	raw := time.Date(2026, 11, 29, 4, 5, 6, 123456789, time.UTC).String()
	parsed, err := db.ParseTime(raw)
	if err != nil {
		t.Fatalf("ParseTime(%q): %v", raw, err)
	}
	if !parsed.Equal(times[0]) {
		t.Errorf("ParseTime(%q) = %v, want %v", raw, parsed, times[0])
	}
}

func TestJSONSliceHelpers(t *testing.T) {
	if got := db.JSONInt64s(nil); got != "[]" {
		t.Errorf("JSONInt64s(nil) = %q, want []", got)
	}
	if got := db.JSONInt64s([]int64{}); got != "[]" {
		t.Errorf("JSONInt64s(empty) = %q, want []", got)
	}
	if got := db.JSONInt64s([]int64{1, 2, 3}); got != "[1,2,3]" {
		t.Errorf("JSONInt64s = %q, want [1,2,3]", got)
	}
	if got := db.JSONStrings(nil); got != "[]" {
		t.Errorf("JSONStrings(nil) = %q, want []", got)
	}
	if got := db.JSONStrings([]string{"a", "b"}); got != `["a","b"]` {
		t.Errorf("JSONStrings = %q, want [\"a\",\"b\"]", got)
	}

	int64Cases := []struct {
		src  any
		want []int64
	}{
		{nil, []int64{}},
		{"", []int64{}},
		{"[]", []int64{}},
		{"  []  ", []int64{}},
		{"null", []int64{}},
		{"[1,2,3]", []int64{1, 2, 3}},
		{[]byte("[4,5]"), []int64{4, 5}},
		{[]byte{}, []int64{}},
	}
	for _, tc := range int64Cases {
		var got []int64
		if err := db.ScanInt64Slice(&got).Scan(tc.src); err != nil {
			t.Errorf("ScanInt64Slice(%v): %v", tc.src, err)
			continue
		}
		if got == nil {
			t.Errorf("ScanInt64Slice(%v) = nil, want non-nil", tc.src)
			continue
		}
		if len(got) != len(tc.want) {
			t.Errorf("ScanInt64Slice(%v) = %v, want %v", tc.src, got, tc.want)
			continue
		}
		for i := range got {
			if got[i] != tc.want[i] {
				t.Errorf("ScanInt64Slice(%v) = %v, want %v", tc.src, got, tc.want)
				break
			}
		}
	}
	var int64Dst []int64
	if err := db.ScanInt64Slice(&int64Dst).Scan("not-json"); err == nil {
		t.Error("ScanInt64Slice accepted invalid JSON")
	}
	if err := db.ScanInt64Slice(&int64Dst).Scan(int64(1)); err == nil {
		t.Error("ScanInt64Slice accepted an unsupported int64")
	}

	stringCases := []struct {
		src  any
		want []string
	}{
		{nil, []string{}},
		{"", []string{}},
		{"[]", []string{}},
		{"null", []string{}},
		{`["a","b"]`, []string{"a", "b"}},
		{[]byte(`["c"]`), []string{"c"}},
	}
	for _, tc := range stringCases {
		var got []string
		if err := db.ScanStringSlice(&got).Scan(tc.src); err != nil {
			t.Errorf("ScanStringSlice(%v): %v", tc.src, err)
			continue
		}
		if got == nil {
			t.Errorf("ScanStringSlice(%v) = nil, want non-nil", tc.src)
			continue
		}
		if len(got) != len(tc.want) {
			t.Errorf("ScanStringSlice(%v) = %v, want %v", tc.src, got, tc.want)
			continue
		}
		for i := range got {
			if got[i] != tc.want[i] {
				t.Errorf("ScanStringSlice(%v) = %v, want %v", tc.src, got, tc.want)
				break
			}
		}
	}
	var stringDst []string
	if err := db.ScanStringSlice(&stringDst).Scan("not-json"); err == nil {
		t.Error("ScanStringSlice accepted invalid JSON")
	}
	if err := db.ScanStringSlice(&stringDst).Scan(int64(1)); err == nil {
		t.Error("ScanStringSlice accepted an unsupported int64")
	}

	// Round-trip through SQLite.
	d := db.NewTestDB(t)
	var gotInts []int64
	if err := d.QueryRow(ctxForHelpers(t), `SELECT ?`, db.JSONInt64s([]int64{7, 8})).
		Scan(db.ScanInt64Slice(&gotInts)); err != nil {
		t.Fatalf("scan int64 slice from SQLite: %v", err)
	}
	if len(gotInts) != 2 || gotInts[0] != 7 || gotInts[1] != 8 {
		t.Errorf("SQLite int64 slice = %v, want [7 8]", gotInts)
	}
	var gotStrings []string
	if err := d.QueryRow(ctxForHelpers(t), `SELECT ?`, db.JSONStrings([]string{"x", "y"})).
		Scan(db.ScanStringSlice(&gotStrings)); err != nil {
		t.Fatalf("scan string slice from SQLite: %v", err)
	}
	if len(gotStrings) != 2 || gotStrings[0] != "x" || gotStrings[1] != "y" {
		t.Errorf("SQLite string slice = %v, want [x y]", gotStrings)
	}
}

func TestFormatFTSQuery(t *testing.T) {
	cases := []struct {
		raw  string
		want string
	}{
		{"", ""},
		{"   \t\n", ""},
		{"...", ""},
		{"?!.,;:", ""},
		{"()[]{}", ""},
		{"-", ""},
		{"-...", ""},
		{"hello world", `"hello" "world"`},
		{`"foo bar" baz`, `"foo bar" "baz"`},
		{"foo -bar", `"foo" NOT "bar"`},
		{`foo -"bar baz"`, `"foo" NOT "bar baz"`},
		{"-foo -bar", `"foo" "bar"`},
		{"-foo", `"foo"`},
		{"C++", `"C++"`},
		{"foo-bar", `"foo-bar"`},
		{"foo/bar", `"foo/bar"`},
		{"OR AND NOT NEAR", `"OR" "AND" "NOT" "NEAR"`},
		{`unmatched "quote`, `"unmatched" "quote"`},
		{`"unmatched phrase`, `"unmatched phrase"`},
		{"日本語 検索", `"日本語" "検索"`},
		{`foo"bar baz"`, `"foo" "bar baz"`},
		{"foo -", `"foo"`},
	}
	for _, tc := range cases {
		if got := db.FormatFTSQuery(tc.raw); got != tc.want {
			t.Errorf("FormatFTSQuery(%q) = %q, want %q", tc.raw, got, tc.want)
		}
	}

	d := db.NewTestDB(t)
	ctx := ctxForHelpers(t)
	feedID := insertFeed(t, ctx, d, "https://example.com/feed.xml", "Example")

	// Two known articles let us check phrase and exclusion semantics against
	// real FTS5 output.
	if _, err := d.Exec(ctx, `
		INSERT INTO articles (feed_id, guid, url, title, content_text, extracted_text, published_at)
		VALUES (?, 'fts-1', 'https://example.com/fts-1', 'alpha beta gamma',
		        'C++ templates and foo bar', 'unmatched phrase', ?)`,
		feedID, db.Now()); err != nil {
		t.Fatalf("insert FTS article: %v", err)
	}
	if _, err := d.Exec(ctx, `
		INSERT INTO articles (feed_id, guid, url, title, published_at)
		VALUES (?, 'fts-2', 'https://example.com/fts-2', '日本語 検索', ?)`,
		feedID, db.Now()); err != nil {
		t.Fatalf("insert Japanese FTS article: %v", err)
	}

	matchCases := []struct {
		raw  string
		want int64
	}{
		{"alpha beta", 1},
		{`"alpha beta"`, 1},
		{`"beta alpha"`, 0},
		{"alpha -beta", 0},
		{"-beta", 1},
		{"C++", 1},
		{"foo-bar", 1},
		{"日本語", 1},
		{`unmatched "phrase`, 1},
		{"-unmatched", 1},
	}
	for _, tc := range matchCases {
		formatted := db.FormatFTSQuery(tc.raw)
		if formatted == "" {
			t.Errorf("FormatFTSQuery(%q) unexpectedly empty", tc.raw)
			continue
		}
		got := queryInt64(t, ctx, d,
			`SELECT count(*) FROM articles_fts WHERE articles_fts MATCH ?`, formatted)
		if got != tc.want {
			t.Errorf("FTS match for %q (formatted %q) = %d rows, want %d",
				tc.raw, formatted, got, tc.want)
		}
	}

	// Adversarial input must never produce an FTS5 syntax error.
	adversarial := []string{
		"", " ", "...", "-", "--", `"`, `""`, `"a`, `a"`, `"a" "b`,
		`C++`, `foo-bar`, `foo/bar`, `OR`, `AND`, `NOT`, `NEAR`,
		`NEAR(foo bar)`, `foo:bar`, `*`, `?`, `(`, `)`, `[`, `]`,
		`a AND b`, `a OR b`, `-foo bar`, `-"foo bar"`, `日本語 😀`,
		`café`, `x'y`, `foo*bar`, `^foo`, `\`, `%`, `{}`, `foo - bar`,
	}
	for _, raw := range adversarial {
		formatted := db.FormatFTSQuery(raw)
		if formatted == "" {
			continue
		}
		var count int64
		if err := d.QueryRow(ctx,
			`SELECT count(*) FROM articles_fts WHERE articles_fts MATCH ?`, formatted).Scan(&count); err != nil {
			t.Errorf("FormatFTSQuery(%q) = %q produced FTS5 error: %v", raw, formatted, err)
		}
	}
}

func ctxForHelpers(t *testing.T) (ctx context.Context) {
	t.Helper()
	ctx, cancel := testContext(t)
	t.Cleanup(cancel)
	return ctx
}

func TestScannersRejectNilDestination(t *testing.T) {
	scanners := []struct {
		name    string
		scanner sql.Scanner
	}{
		{"ScanTime", db.ScanTime(nil)},
		{"ScanNullTime", db.ScanNullTime(nil)},
		{"ScanInt64Slice", db.ScanInt64Slice(nil)},
		{"ScanStringSlice", db.ScanStringSlice(nil)},
	}
	for _, tc := range scanners {
		if err := tc.scanner.Scan(nil); err == nil {
			t.Errorf("%s(nil).Scan(nil) = nil error, want an error", tc.name)
		}
	}

	// Sources that need to write through the destination must also fail
	// cleanly rather than dereferencing the nil pointer.
	if err := db.ScanTime(nil).Scan("2026-11-29T04:05:06.123456789Z"); err == nil {
		t.Error("ScanTime(nil) accepted a timestamp")
	}
	if err := db.ScanNullTime(nil).Scan("2026-11-29T04:05:06.123456789Z"); err == nil {
		t.Error("ScanNullTime(nil) accepted a timestamp")
	}
	if err := db.ScanInt64Slice(nil).Scan("[1,2]"); err == nil {
		t.Error("ScanInt64Slice(nil) accepted a JSON array")
	}
	if err := db.ScanStringSlice(nil).Scan(`["a"]`); err == nil {
		t.Error("ScanStringSlice(nil) accepted a JSON array")
	}
}
