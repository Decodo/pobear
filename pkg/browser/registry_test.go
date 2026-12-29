package browser_test

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
	"testing/fstest"

	"github.com/Decodo/pobear/browsers"
	"github.com/Decodo/pobear/pkg/browser"
)

func TestLoadMergedDiskOverridesEmbedded(t *testing.T) {
	embedded := fstest.MapFS{
		"chrome.yaml": {Data: []byte("name: chrome\n")},
		"edge.yaml":   {Data: []byte("name: edge\nexecutable: /opt/edge\n")},
	}
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "chrome.yaml"), "name: chrome\nexecutable: /opt/chromium\n")
	writeFile(t, filepath.Join(dir, "scripted.yml"), "name: scripted\ncommand: [python3, adapter.py]\n")
	writeFile(t, filepath.Join(dir, "notes.txt"), "not a manifest")

	got, err := browser.LoadMerged(embedded, dir)

	if err != nil {
		t.Fatalf("LoadMerged: %v", err)
	}
	var names []string
	for _, m := range got {
		names = append(names, m.Name)
	}
	if want := []string{"chrome", "edge", "scripted"}; !slices.Equal(names, want) {
		t.Fatalf("names %v, want %v", names, want)
	}
	if got[0].Executable != "/opt/chromium" {
		t.Error("chrome from disk should override the embedded one")
	}
	if got[0].Dir != dir || got[2].Dir != dir || got[1].Dir != "" {
		t.Errorf("dirs %q %q %q, want disk manifests in %q and embedded ones without a dir", got[0].Dir, got[1].Dir, got[2].Dir, dir)
	}
}

func TestLoadMergedWithoutBrowsersDir(t *testing.T) {
	got, err := browser.LoadMerged(browsers.FS, filepath.Join(t.TempDir(), "missing"))

	if err != nil {
		t.Fatalf("LoadMerged: %v", err)
	}
	if len(got) != 1 || got[0].Name != "chrome" || got[0].Scripted() || got[0].UserAgentReplace == nil {
		t.Fatalf("got %+v, want only the shipped chrome", got)
	}
}

func TestLoadMergedRejectsDuplicateNamesOnDisk(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "a.yaml"), "name: scripted\ncommand: [a]\n")
	writeFile(t, filepath.Join(dir, "b.yaml"), "name: scripted\ncommand: [b]\n")

	_, err := browser.LoadMerged(fstest.MapFS{}, dir)

	if want := `b.yaml: name: browser name "scripted" is already used in a.yaml`; err == nil || err.Error() != want {
		t.Fatalf("err %v, want %q", err, want)
	}
}

func writeFile(t *testing.T, path, data string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
}
