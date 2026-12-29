package jobspec

import (
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/andybalholm/cascadia"

	"github.com/Decodo/pobear/pkg/utils"
)

func parseFetch(root map[string]any) (Fetch, *ValidationError) {
	raw, ok := root["fetch"]
	if !ok {
		return Fetch{}, utils.Errorf("fetch", "`fetch` is required")
	}
	m, err := utils.AsMapping(raw, "fetch", "use", "name", "template", "proxy", "browser", "profile", "options", "timeout", "noRedirects", "headers", "ladder", "providers", "expect")
	if err != nil {
		return Fetch{}, err
	}

	var fetch Fetch
	if steps, ok := m["ladder"].([]any); ok {
		err = parseFetchSteps(m, steps, &fetch)
	} else {
		err = parseFetchTiers(m, &fetch)
	}
	if err != nil {
		return Fetch{}, err
	}

	timeout := utils.GetString(m, "timeout", "30s")
	d, perr := time.ParseDuration(timeout)
	if perr != nil {
		return Fetch{}, utils.Errorf("fetch.timeout", "`fetch.timeout` is not a valid duration: %q", timeout)
	}
	if d <= 0 {
		return Fetch{}, utils.Errorf("fetch.timeout", "`fetch.timeout` must be > 0, got %q", timeout)
	}
	fetch.Timeout = timeout

	fetch.NoRedirects, err = utils.GetBool(m, "noRedirects", "fetch.noRedirects", false)
	if err != nil {
		return Fetch{}, err
	}
	if fetch.Browser != "" && fetch.NoRedirects {
		return Fetch{}, utils.Errorf("fetch.noRedirects", "`fetch.noRedirects: true` can't be combined with `fetch.browser`; a browser always follows redirects")
	}

	if fetch.Ladder.hasBrowser() && fetch.NoRedirects {
		return Fetch{}, utils.Errorf("fetch.noRedirects", "`fetch.noRedirects: true` can't be combined with a browser step in `fetch.ladder`; a browser always follows redirects")
	}

	if err := parseFetchHeaders(m, &fetch); err != nil {
		return Fetch{}, err
	}
	if err := parseFetchExpect(m, &fetch); err != nil {
		return Fetch{}, err
	}

	return fetch, nil
}

func parseFetchTiers(m map[string]any, fetch *Fetch) *ValidationError {
	useRaw, hasUse := m["use"]
	if !hasUse {
		return utils.Errorf("fetch.use", "`fetch.use` is required")
	}
	use, _ := useRaw.(string)
	if err := utils.EnumField("fetch.use", use, "local", "proxy", "provider"); err != nil {
		return err
	}

	ladder, err := parseLadderSwitch(m)
	if err != nil {
		return err
	}

	if _, ok := m["providers"]; ok {
		return utils.Errorf("fetch.providers", "`fetch.providers` needs a list of steps in `fetch.ladder`; for one provider use `fetch.name`, `fetch.template` and `fetch.options`")
	}
	fetch.Use, fetch.Ladder.Climb = use, ladder

	if fetch.Name, err = tierScopedString(m, "name", "fetch.name", use, "provider", ladder); err != nil {
		return err
	}
	if fetch.Template, err = tierScopedString(m, "template", "fetch.template", use, "provider", ladder); err != nil {
		return err
	}
	if fetch.Proxy, err = tierScopedString(m, "proxy", "fetch.proxy", use, "proxy", ladder); err != nil {
		return err
	}

	if err := parseFetchBrowser(m, use, ladder, fetch); err != nil {
		return err
	}
	if err := parseFetchProfile(m, use, fetch); err != nil {
		return err
	}
	if err := parseFetchOptions(m, use, ladder, fetch); err != nil {
		return err
	}

	if ladder && use == "provider" {
		return utils.Errorf("fetch.ladder", "`fetch.ladder: true` is meaningless with `fetch.use: provider` -- there is no tier above it to climb to")
	}
	return nil
}

func parseFetchBrowser(m map[string]any, use string, ladder bool, fetch *Fetch) *ValidationError {
	v, ok := m["browser"]
	if !ok {
		return nil
	}
	name, ok := v.(string)
	if !ok {
		return utils.Errorf("fetch.browser", "`fetch.browser` must be a string; quote the value")
	}
	if name == "" {
		return utils.Errorf("fetch.browser", "`fetch.browser` must not be empty")
	}
	if err := requireTier(true, "fetch.browser", use, "local", "proxy"); err != nil {
		return err
	}
	if ladder {
		return utils.Errorf("fetch.browser", "`fetch.browser` can't be combined with `fetch.ladder: true`; list the steps instead, e.g. `[local, local+chrome]`")
	}
	if _, set := m["profile"]; set {
		return utils.Errorf("fetch.profile", "`fetch.profile` can't be combined with `fetch.browser`; the browser uses its own TLS and headers")
	}
	fetch.Browser = name
	return nil
}

func parseFetchProfile(m map[string]any, use string, fetch *Fetch) *ValidationError {
	_, present := m["profile"]
	if err := requireTier(present, "fetch.profile", use, "local", "proxy"); err != nil {
		return err
	}
	switch {
	case present:
		profile := utils.GetString(m, "profile", "")
		if err := utils.EnumField("fetch.profile", profile, "chrome", "firefox", "safari"); err != nil {
			return err
		}
		fetch.Profile = profile
	case fetch.Browser == "" && (use == "local" || use == "proxy"):
		fetch.Profile = "chrome"
	}
	return nil
}

func parseFetchOptions(m map[string]any, use string, ladder bool, fetch *Fetch) *ValidationError {
	_, present := m["options"]
	if err := requireTierAtOrAbove(present, "fetch.options", use, "provider", ladder); err != nil {
		return err
	}
	switch {
	case present:
		optMap, ok := m["options"].(map[string]any)
		if !ok {
			return utils.Errorf("fetch.options", "`fetch.options` must be a mapping")
		}
		fetch.Options = optMap
	case use == "provider":
		fetch.Options = map[string]any{}
	}
	return nil
}

func parseFetchHeaders(m map[string]any, fetch *Fetch) *ValidationError {
	fetch.Headers = map[string]string{}
	v, ok := m["headers"]
	if !ok {
		return nil
	}
	hdrMap, ok := v.(map[string]any)
	if !ok {
		return utils.Errorf("fetch.headers", "`fetch.headers` must be a mapping")
	}
	headers := make(map[string]string, len(hdrMap))
	seen := make(map[string]string, len(hdrMap))
	for _, k := range utils.SortedKeys(hdrMap) {
		field := "fetch.headers." + k
		s, ok := hdrMap[k].(string)
		if !ok {
			return utils.Errorf(field, "`%s` must be a string; quote the value", field)
		}
		canonical := http.CanonicalHeaderKey(k)
		if first, dup := seen[canonical]; dup {
			return utils.Errorf(field, "`%s` duplicates `fetch.headers.%s`; header names are case-insensitive", field, first)
		}
		seen[canonical] = k
		headers[k] = s
	}
	fetch.Headers = headers
	return nil
}

func parseFetchExpect(m map[string]any, fetch *Fetch) *ValidationError {
	v, ok := m["expect"]
	if !ok {
		return nil
	}
	s, ok := v.(string)
	if !ok {
		return utils.Errorf("fetch.expect", "`fetch.expect` must be a string; quote the value")
	}
	if _, err := cascadia.Compile(s); err != nil {
		return utils.Errorf("fetch.expect", "`fetch.expect` is not a valid CSS selector: %v", err)
	}
	fetch.Expect = s
	return nil
}

func requireTier(present bool, field, use string, allowedTiers ...string) *ValidationError {
	if !present {
		return nil
	}
	if slices.Contains(allowedTiers, use) {
		return nil
	}
	parts := make([]string, len(allowedTiers))
	for i, t := range allowedTiers {
		parts[i] = fmt.Sprintf("`fetch.use: %s`", t)
	}
	return utils.Errorf(field, "`%s` requires %s, got %q", field, strings.Join(parts, " or "), use)
}

func tierScopedString(m map[string]any, key, field, use, ownTier string, ladder bool) (string, *ValidationError) {
	raw, present := m[key]
	if err := requireTierAtOrAbove(present, field, use, ownTier, ladder); err != nil {
		return "", err
	}
	if !present {
		return "", nil
	}
	s, _ := raw.(string)
	return s, nil
}

func requireTierAtOrAbove(present bool, field, use, ownTier string, ladder bool) *ValidationError {
	if !present {
		return nil
	}
	if !ladder {
		if use == ownTier {
			return nil
		}
		return utils.Errorf(field, "`%s` requires `fetch.use: %s`, got %q", field, ownTier, use)
	}
	if slices.Index(FetchTierOrder, ownTier) >= slices.Index(FetchTierOrder, use) {
		return nil
	}
	return utils.Errorf(field, "`%s`'s tier (%s) is below `fetch.use` (%s) -- with `fetch.ladder: true`, a configured tier must be at or above `fetch.use`", field, ownTier, use)
}
