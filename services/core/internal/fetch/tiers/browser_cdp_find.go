package tiers

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
)

func (d *CDPDriver) Check(ctx context.Context) error {
	if d.Proxy != "" {
		if _, _, err := chromeProxy(d.Proxy); err != nil {
			return err
		}
	}
	if d.Executable == "" {
		_, err := findChrome()
		return err
	}
	if _, err := exec.LookPath(d.Executable); err != nil {
		return err
	}
	return rejectFirefox(ctx, d.Executable)
}

func findChrome() (string, error) {
	for _, candidate := range chromeLocations(runtime.GOOS) {
		if path, err := exec.LookPath(candidate); err == nil {
			return path, nil
		}
	}
	return "", fmt.Errorf("tiers: find Chrome or Chromium: %w", exec.ErrNotFound)
}

func chromeLocations(goos string) []string {
	switch goos {
	case "darwin":
		return []string{
			"/Applications/Chromium.app/Contents/MacOS/Chromium",
			"/Applications/Google Chrome.app/Contents/MacOS/Google Chrome",
		}
	case "windows":
		profile := os.Getenv("USERPROFILE")
		return []string{
			"chrome",
			"chrome.exe",
			`C:\Program Files (x86)\Google\Chrome\Application\chrome.exe`,
			`C:\Program Files\Google\Chrome\Application\chrome.exe`,
			filepath.Join(profile, `AppData\Local\Google\Chrome\Application\chrome.exe`),
			filepath.Join(profile, `AppData\Local\Chromium\Application\chrome.exe`),
			"msedge",
			"msedge.exe",
			`C:\Program Files (x86)\Microsoft\Edge\Application\msedge.exe`,
			`C:\Program Files\Microsoft\Edge\Application\msedge.exe`,
		}
	default:
		return []string{
			"headless_shell",
			"headless-shell",
			"chromium",
			"chromium-browser",
			"google-chrome",
			"google-chrome-stable",
			"google-chrome-beta",
			"google-chrome-unstable",
			"/usr/bin/google-chrome",
			"/usr/local/bin/chrome",
			"/snap/bin/chromium",
			"chrome",
		}
	}
}
