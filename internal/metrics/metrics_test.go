package metrics_test

import (
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/pontiki-ab/gha-status-exporter/internal/metrics"
	"github.com/stretchr/testify/require"
)

func scrape(t *testing.T, m *metrics.Metrics) string {
	t.Helper()
	rec := httptest.NewRecorder()
	m.Handler().ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/metrics", nil))
	b, err := io.ReadAll(rec.Body)
	require.NoError(t, err)
	return string(b)
}

func TestStartState(t *testing.T) {
	t.Parallel()

	out := scrape(t, metrics.New("v1.2.3", "yama6a"))

	require.Contains(t, out, `gha_exporter_build_info{owner="yama6a",version="v1.2.3"} 1`)
	require.Contains(t, out, "go_build_info{")
	require.Contains(t, out, `gha_exporter_scan_success{owner="yama6a"} 0`)
	require.Contains(t, out, `gha_exporter_repos{owner="yama6a"} 0`)
	require.Contains(t, out, `gha_exporter_rate_limit_remaining{owner="yama6a"} 0`)
	require.Contains(t, out, `gha_exporter_job_last_success_timestamp_seconds{owner="yama6a",task="scan"} 0`)
	require.Contains(t, out, `gha_exporter_job_runs_total{owner="yama6a",result="error",task="scan"} 0`)
}

func TestScanDone(t *testing.T) {
	t.Parallel()

	m := metrics.New("dev", "yama6a")

	m.ScanDone(time.Now(), errors.New("boom"))
	out := scrape(t, m)
	require.Contains(t, out, `gha_exporter_scan_success{owner="yama6a"} 0`)
	require.Contains(t, out, `gha_exporter_job_runs_total{owner="yama6a",result="error",task="scan"} 1`)
	require.Contains(t, out, `gha_exporter_job_last_success_timestamp_seconds{owner="yama6a",task="scan"} 0`)

	m.ScanDone(time.Now(), nil)
	out = scrape(t, m)
	require.Contains(t, out, `gha_exporter_scan_success{owner="yama6a"} 1`)
	require.Contains(t, out, `gha_exporter_job_runs_total{owner="yama6a",result="success",task="scan"} 1`)
	require.Contains(t, out, `gha_exporter_job_duration_seconds_count{owner="yama6a",task="scan"} 2`)
	require.NotContains(t, out, `gha_exporter_job_last_success_timestamp_seconds{owner="yama6a",task="scan"} 0`)
}

func TestEveryExporterSeriesNamesItsOwner(t *testing.T) {
	t.Parallel()

	m := metrics.New("dev", "yama6a")
	m.ScanDone(time.Now(), nil)
	m.SetWorkflows([]metrics.Workflow{{Owner: "yama6a", Repo: "a", Branch: "main", Workflow: "ci.yaml", Name: "CI"}})

	for l := range strings.SplitSeq(scrape(t, m), "\n") {
		if strings.HasPrefix(l, "gha_") {
			require.Contains(t, l, `owner="yama6a"`, l)
		}
	}
}
