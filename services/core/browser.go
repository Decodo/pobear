package core

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"sync"

	"github.com/Decodo/pobear/browsers"
	"github.com/Decodo/pobear/pkg/browser"
	"github.com/Decodo/pobear/pkg/jobspec"
	"github.com/Decodo/pobear/pkg/utils"
	"github.com/Decodo/pobear/services/core/internal/fetch/tiers"
)

type stepBrowsers map[string]*tiers.Browser

func (e *liveExecutor) openBrowsers(ctx context.Context, cfg jobspec.Fetch, counter *usageCounter) (stepBrowsers, error) {
	opened := stepBrowsers{}
	var manifests []*browser.Manifest
	for i, step := range cfg.Steps() {
		if step.Browser == "" {
			continue
		}
		if manifests == nil {
			var err error
			if manifests, err = browser.LoadMerged(browsers.FS, e.paths.Browsers); err != nil {
				return nil, fmt.Errorf("load browser manifests: %v", err)
			}
		}
		m, names := findBrowser(manifests, step.Browser)
		if m == nil {
			opened.close()
			return nil, unknownBrowserError(cfg, i, step, names)
		}

		if len(cfg.Ladder.Steps) > 0 && step.Route == "proxy" {
			if _, err := tiers.ParseProxyURL(cfg.Proxy); err != nil {
				opened.close()
				return nil, err
			}
		}

		driver := newDriver(m, cfg.ForStep(step))
		b := tiers.NewBrowser(driver, m.Concurrency)
		b.WrapStartError = func(err error) error {
			counter.browserDidNotStart()
			return browserStartError(m, err)
		}
		opened[step.String()] = b

		ready := driver.Check
		if len(cfg.Ladder.Steps) == 0 {
			ready = driver.Start
		}
		if err := ready(ctx); err != nil {
			opened.close()
			if ctx.Err() == nil {
				counter.browserDidNotStart()
			}
			return nil, browserStartError(m, err)
		}
	}
	return opened, nil
}

func (s stepBrowsers) close() {
	var wg sync.WaitGroup
	for _, b := range s {
		wg.Go(func() { _ = b.Close() })
	}
	wg.Wait()
}

func findBrowser(manifests []*browser.Manifest, name string) (found *browser.Manifest, names []string) {
	for _, m := range manifests {
		if m.Name == name {
			return m, nil
		}
		names = append(names, m.Name)
	}
	return nil, names
}

func unknownBrowserError(cfg jobspec.Fetch, i int, step jobspec.Step, names []string) *jobspec.ValidationError {
	if len(cfg.Ladder.Steps) > 0 {
		return jobspec.StepErrorf(i, "the browser in step %q must be one of %s", step, utils.BacktickList(names))
	}
	return utils.Errorf("fetch.browser", "`fetch.browser` must be one of %s, got %q", utils.BacktickList(names), step.Browser)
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
