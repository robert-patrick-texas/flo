package main

import (
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"time"

	"github.com/robert-patrick-texas/flo/internal/model"
)

const (
	settingsFile = "settings.json"
	asFile       = "as-data.csv" // the copy of the AS data beside the copy of the settings
)

// published follows the settings that flo-api and flo-worker publish. It keeps a copy of the last good ones, so that
// flod starts with them when the published file is gone or damaged.
type published struct {
	file, directory string
	log             *slog.Logger
	current         atomic.Pointer[model.Settings]
	seen            time.Time // of the file that was read last
	size            int64

	mu    sync.Mutex
	fault string
}

// openPublished reads the newest settings that there are. Without any, flod starts all the same: every sender then waits
// for an admin.
func openPublished(from, directory string, log *slog.Logger) *published {
	p := &published{file: filepath.Join(from, settingsFile), directory: directory, log: log}
	best := &model.Settings{Format: model.SettingsFormat}
	for _, path := range []string{filepath.Join(directory, settingsFile), p.file} {
		s, err := model.ReadSettings(path)
		switch {
		case err == nil && s.Version >= best.Version:
			best = s
		case err != nil && !missing(path):
			log.Error("settings cannot be used", "error", err)
		}
	}
	p.current.Store(best)
	if best.Version == 0 {
		log.Warn("no settings are published yet, so no router is accepted", "file", p.file)
	}
	return p
}

func missing(path string) bool {
	_, err := os.Stat(path)
	return os.IsNotExist(err)
}

// Current gives the settings in force.
func (p *published) Current() *model.Settings { return p.current.Load() }

// look takes newer settings, when there are some and use accepts them.
func (p *published) look(use func(*model.Settings) error) {
	info, err := os.Stat(p.file)
	if err != nil || (info.ModTime().Equal(p.seen) && info.Size() == p.size) {
		return
	}
	p.seen, p.size = info.ModTime(), info.Size()
	s, err := model.ReadSettings(p.file)
	if err == nil && s.Version <= p.Current().Version {
		return
	}
	if err == nil {
		err = use(s)
	}
	if err != nil {
		p.report(fmt.Sprintf("the newest settings cannot be used, and version %d stays: %v", p.Current().Version, err))
		return
	}
	p.current.Store(s)
	p.report("")
	p.log.Info("new settings are in force", "version", s.Version)
	if err := p.keep(s); err != nil {
		p.log.Error("the copy of the settings cannot be saved", "error", err)
	}
}

func (p *published) report(text string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.fault = text; text != "" {
		p.log.Error(text)
	}
}

// keep saves a copy with its AS data. The data goes first, so that the copy never names a file that is not there.
func (p *published) keep(s *model.Settings) error {
	own := *s
	if s.ASFile != "" {
		data, err := os.ReadFile(s.ASFile)
		if err != nil {
			return err
		}
		if err := model.WriteFile(filepath.Join(p.directory, asFile), data, 0o640); err != nil {
			return err
		}
		own.ASFile = asFile
	}
	return model.WriteSettings(filepath.Join(p.directory, settingsFile), &own)
}

func (p *published) faults() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.fault == "" {
		return nil
	}
	return []string{p.fault}
}
