package db_test

import (
	"context"
	"net/url"
	"os"
	"testing"
	"time"

	"tekmapayamak/internal/platform/db"
	"tekmapayamak/internal/platform/dbtest"
)

// TestTimesScanInUTC: pools from Open (and dbtest) return timestamptz
// values in UTC whatever the session TimeZone and the host's zone, with
// the instant unchanged; arrays too.
func TestTimesScanInUTC(t *testing.T) {
	test := dbtest.New(t)
	u, err := url.Parse(os.Getenv(dbtest.EnvVar))
	if err != nil {
		t.Fatal(err)
	}
	u.Path = "/" + test.Config().ConnConfig.Database
	q := u.Query()
	q.Set("pool_max_conns", "1")
	q.Set("timezone", "Asia/Tehran")
	u.RawQuery = q.Encode()
	ctx := context.Background()
	opened, err := db.Open(ctx, u.String())
	if err != nil {
		t.Fatal(err)
	}
	defer opened.Close()

	want := time.Date(2026, 12, 2, 8, 30, 0, 0, time.UTC)
	for name, pool := range map[string]db.Querier{"db.Open": opened, "dbtest.New": test} {
		var one time.Time
		var many []time.Time
		if err := pool.QueryRow(ctx, `SELECT '2026-12-02 12:00:00+03:30'::timestamptz, ARRAY['2026-12-02 12:00:00+03:30'::timestamptz]`).Scan(&one, &many); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if one.Location() != time.UTC || !one.Equal(want) || len(many) != 1 || many[0].Location() != time.UTC || !many[0].Equal(want) {
			t.Fatalf("%s scanned %v and %v, want %v in UTC", name, one, many, want)
		}
	}
}
