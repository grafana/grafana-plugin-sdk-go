package migrate

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestRunnerTarget(t *testing.T) {
	for _, tc := range []struct {
		name, pkg string
		taken     []string
		want      string
	}{
		{name: "apiTestJob", pkg: "appsdktest", want: "api-test-job"},
		{name: "APITestJob", pkg: "appsdktest", want: "api-test-job"},
		{name: "natsWatcher", pkg: "appsdktest", want: "nats-watcher"},
		{name: "Runner", pkg: "report", want: "report"},
		{name: "Runner", pkg: "jokegenerator", want: "jokegenerator"},
		{name: "CleanupRunner", pkg: "jokegenerator", want: "cleanup"},
		{name: "S3SyncRunnable", pkg: "sync", want: "s3-sync"},
		{name: "dashboardSnapshotCleaner", pkg: "jobs", want: "dashboard"},
		{name: "reconcileEverything", pkg: "jobs", want: "reconcile"},
		{name: "Runner", pkg: "all", want: "runner"},
		{name: "jobs", pkg: "wiring", taken: []string{"jobs"}, want: "jobs-2"},
		{name: "longerNameHere", pkg: "x", taken: []string{"longer-name"}, want: "longer-name-2"},
		{name: "Runner", pkg: "abcdefghijklmnopq", want: "abcdefghijklmno"},
		{name: "Runner", pkg: "abcdefghijklmno", taken: []string{"abcdefghijklmno"}, want: "abcdefghijklm-2"},
	} {
		taken := make(map[string]bool)
		for _, n := range tc.taken {
			taken[n] = true
		}
		got := runnerTarget(tc.name, tc.pkg, taken)
		require.Equal(t, tc.want, got, "%s in %s", tc.name, tc.pkg)
		require.LessOrEqual(t, len(got), 15)
	}
}
