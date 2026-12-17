package videoingest

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestCaptionWordWrappingInBrowser(t *testing.T) {
	browser := os.Getenv("AGENTFACTORY_TEST_CHROMIUM")
	if browser == "" {
		t.Skip("set AGENTFACTORY_TEST_CHROMIUM to run the actual browser layout")
	}
	captions := []EditingCaption{
		{StartFrame: 1, EndFrame: 10, Text: "试想如果你现在刚刚好还剩下两个苹果"},
		{StartFrame: 11, EndFrame: 20, Text: "这个计划打算在二季度试行"},
		{StartFrame: 21, EndFrame: 30, Text: "展出的藏品总价值940亿美元，增长13%"},
		{StartFrame: 31, EndFrame: 40, Text: "设备的额定转速每分钟900转，&<不得超速"},
	}
	p := EditingPlan{SchemaVersion: EditingPlanSchema, SourceSHA256: strings.Repeat("a", 64), SourceDurationMS: 3000, Frames: 90, FPS: 30, Width: 720, Height: 1280, Layout: "full", Captions: captions}
	page, err := CompileHyperFrames(p)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "index.html")
	if err := os.WriteFile(path, []byte(page), 0600); err != nil {
		t.Fatal(err)
	}
	out, err := exec.Command(browser, "--headless", "--no-sandbox", "--disable-gpu", "--no-first-run", "--user-data-dir="+filepath.Join(dir, "profile"), "--dump-dom", "file://"+path).Output()
	if err != nil {
		t.Fatal(err)
	}
	dom := string(out)
	for _, term := range []string{"两个", "二季度", "价值", "940亿美元", "13%", "900转"} {
		if !strings.Contains(dom, `<span class="caption-atomic">`+term+`</span>`) {
			t.Fatalf("%q can still break mid-word", term)
		}
	}
	if !strings.Contains(dom, `id="caption-0004" class="clip caption" data-start="1.033333" data-duration="0.300000"`) ||
		!strings.Contains(dom, "&amp;&lt;") {
		t.Fatal("caption timing or special text changed")
	}
}
