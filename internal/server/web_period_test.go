package server

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestBrowserTemporalPeriodParisAndValidation(t *testing.T) {
	_, b, _ := graphFixture(t)
	cookie := &http.Cookie{Name: graphSessionCookie, Value: strings.Repeat("p", 43)}
	b.sessions[cookie.Value] = graphSession{expires: time.Now().Add(time.Hour)}
	if got := graphRequest(b, "GET", "/graph/api/period?from=2024"); got.Code != 401 {
		t.Fatal("anonymous period", got.Code)
	}
	for _, tc := range []struct{ query, start, end string }{
		{"from=2024-03-31", "2024-03-30T23:00:00Z", "2024-03-31T22:00:00Z"},
		{"from=2024-09&to=2024-09", "2024-08-31T22:00:00Z", "2024-09-30T22:00:00Z"},
		{"from=2024", "2023-12-31T23:00:00Z", "2024-12-31T23:00:00Z"},
		{"from=1865-05-20", "1865-05-19T23:50:39Z", "1865-05-20T23:50:39Z"},
		{"from=1845&to=1897", "1844-12-31T23:50:39Z", "1897-12-31T23:50:39Z"},
		{"from=0001", "0000-12-31T23:50:39Z", "0001-12-31T23:50:39Z"},
	} {
		out := graphRequest(b, "GET", "/graph/api/period?"+tc.query, cookie)
		var result map[string]string
		if err := json.Unmarshal(out.Body.Bytes(), &result); err != nil || out.Code != 200 || result["start"] != tc.start || result["end"] != tc.end {
			t.Fatal(tc.query, out.Code, out.Body, err)
		}
	}
	for _, q := range []string{"", "from=yesterday", "from=2024-02-30", "from=0000", "from=1800-02-29", "from=2201", "from=1897&to=1845", "from=2025&to=2024", "from=2024&from=2025", "from=2024&extra=1"} {
		if out := graphRequest(b, "GET", "/graph/api/period?"+q, cookie); out.Code != 400 {
			t.Fatal("invalid period accepted", q, out.Code)
		}
	}
}
