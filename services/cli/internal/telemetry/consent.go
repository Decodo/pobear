package telemetry

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/google/uuid"
)

const (
	EnvVar     = "POBEAR_TELEMETRY"
	DoNotTrack = "DO_NOT_TRACK"

	noticeVersion = 1
	firstRuns     = 5
)

type settings struct {
	Enabled       bool   `json:"enabled"`
	NoticeVersion int    `json:"noticeVersion"`
	InstallID     string `json:"installId,omitempty"`
}

type State struct {
	Enabled bool
	Reason  string
	ask     bool
}

type Consent struct {
	Path   string
	Getenv func(string) string
}

func NewConsent(path string) *Consent {
	return &Consent{Path: path, Getenv: os.Getenv}
}

func DefaultPath() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".pobear", "telemetry.json"), nil
}

func (c *Consent) State() State {
	if isSet(c.Getenv(DoNotTrack)) {
		return State{Reason: DoNotTrack + " is set"}
	}
	if v := c.Getenv(EnvVar); v != "" {
		switch {
		case isOn(v):
			return State{Enabled: true, Reason: fmt.Sprintf("%s=%s", EnvVar, v)}
		case isOff(v):
			return State{Reason: fmt.Sprintf("%s=%s", EnvVar, v)}
		default:
			return State{Reason: fmt.Sprintf("%s=%q is not on or off", EnvVar, v)}
		}
	}

	saved, err := c.load()
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return State{Reason: "never turned on", ask: true}
	case err != nil:
		return State{Reason: err.Error()}
	case saved.Enabled && saved.NoticeVersion < noticeVersion:
		return State{Reason: "what pobear collects has changed since you turned it on", ask: true}
	default:
		return State{Enabled: saved.Enabled, Reason: "saved in " + c.Path}
	}
}

func (c *Consent) load() (settings, error) {
	data, err := os.ReadFile(c.Path)
	if err != nil {
		return settings{}, err
	}
	var s settings
	if err := json.Unmarshal(data, &s); err != nil {
		return settings{}, fmt.Errorf("can't read %s: %w", c.Path, err)
	}
	return s, nil
}

func (c *Consent) Save(enabled bool) error {
	next := settings{Enabled: enabled, NoticeVersion: noticeVersion}
	if saved, err := c.load(); err == nil && saved.Enabled && enabled {
		next.InstallID = saved.InstallID
	}
	restart := next.InstallID == ""
	if enabled && restart {
		next.InstallID = uuid.NewString()
	}
	data, err := json.Marshal(next)
	if err != nil {
		return err
	}
	if err := writeFile(c.Path, data); err != nil {
		return err
	}
	if restart {
		_ = os.Remove(c.runsPath())
	}
	return nil
}

func (c *Consent) InstallID() (id string, ok bool) {
	saved, err := c.load()
	if err != nil || !saved.Enabled || saved.NoticeVersion < noticeVersion || saved.InstallID == "" {
		return "", false
	}
	return saved.InstallID, true
}

func (c *Consent) countRun() (n int, ok bool) {
	data, err := os.ReadFile(c.runsPath())
	if err == nil {
		n, err = strconv.Atoi(strings.TrimSpace(string(data)))
	} else if errors.Is(err, fs.ErrNotExist) {
		err = nil
	}
	if err != nil || n < 0 || n >= firstRuns {
		return 0, false
	}
	n++
	if err := writeFile(c.runsPath(), []byte(strconv.Itoa(n))); err != nil {
		return 0, false
	}
	return n, true
}

func (c *Consent) runsPath() string {
	return filepath.Join(filepath.Dir(c.Path), "telemetry-runs")
}

func writeFile(path string, data []byte) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".telemetry-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	_, writeErr := tmp.Write(append(data, '\n'))
	if err := errors.Join(writeErr, tmp.Close()); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}

func isSet(v string) bool { return v != "" && !isOff(v) }

func isOn(v string) bool {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "1", "true", "on", "yes":
		return true
	}
	return false
}

func isOff(v string) bool {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "0", "false", "off", "no":
		return true
	}
	return false
}
