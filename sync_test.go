package crawlerdetect

import (
	"os"
	"os/exec"
	"testing"
)

func TestSyncUpstreamCheck(t *testing.T) {
	source := os.Getenv("CRAWLER_DETECT_SOURCE_DIR")
	if source == "" {
		t.Skip("set CRAWLER_DETECT_SOURCE_DIR to run the offline upstream sync check")
	}
	cmd := exec.Command("python3", "scripts/sync-upstream.py", "--source-dir", source, "--check")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("sync --check: %v\n%s", err, out)
	}
}
