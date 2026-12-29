package core

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strings"

	"github.com/Decodo/pobear/browsers"
	"github.com/Decodo/pobear/pkg/browser"
	"github.com/Decodo/pobear/pkg/jobspec"
	"github.com/Decodo/pobear/services/core/internal/fetch/tiers"
)

func (e *liveExecutor) startBrowser(ctx context.Context, cfg jobspec.Fetch) (*tiers.Browser, error) {
	manifests, err := browser.LoadMerged(browsers.FS, e.paths.Browsers)
	if err != nil {
		return nil, fmt.Errorf("load browser manifests: %v", err)
	}
	m, verr := findBrowser(manifests, cfg.Browser)
	if verr != nil {
		return nil, verr
	}
	driver := newDriver(m, cfg)
	if err := driver.Start(ctx); err != nil {
		_ = driver.Close()
		return nil, browserStartError(m, err)
	}
	return tiers.NewBrowser(driver, m.Concurrency), nil
}

func findBrowser(manifests []*browser.Manifest, name string) (*browser.Manifest, *jobspec.ValidationError) {
	names := make([]string, 0, len(manifests))
	for _, m := range manifests {
		if m.Name == name {
			return m, nil
		}
		names = append(names, "`"+m.Name+"`")
	}
	return nil, &jobspec.ValidationError{
		Field:   "fetch.browser",
		Message: fmt.Sprintf("`fetch.browser` must be one of %s, got %q", strings.Join(names, ", "), name),
	}
}

func newDriver(m *browser.Manifest, cfg jobspec.Fetch) tiers.Driver {
	if m.Scripted() {
		return &tiers.ExecDriver{Command: m.Command, Env: m.Env, Settings: m.Settings, Dir: m.Dir, Proxy: cfg.Proxy}
	}
	return &tiers.CDPDriver{Executable: m.Executable, Args: m.Args, Env: m.Env, UserAgentReplace: m.UserAgentReplace, Proxy: cfg.Proxy}
}

func browserStartError(m *browser.Manifest, err error) error {
	if !m.Scripted() && m.Executable == "" && errors.Is(err, exec.ErrNotFound) {
		return fmt.Errorf("browser %q needs Chrome or Chromium, and neither was found; install one and try again", m.Name)
	}
	return fmt.Errorf("browser %q didn't start: %w", m.Name, err)
}
