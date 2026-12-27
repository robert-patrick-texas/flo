package main

import (
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"

	"github.com/robert-patrick-texas/flo/internal/model"
)

const asFile = "as-data.csv" // the copy of the AS data beside the copy of the settings

// published follows the settings that flo-api and flo-worker publish. It keeps a copy of the last good ones, so that
// flod starts with them when the published file is gone or damaged.
type published struct {
	file, directory string
	log             *slog.Logger
	current         atomic.Pointer[model.Settings]
	seen            os.FileInfo // of the file that was read last

	mu    sync.Mutex
	fault string
}

// openPublished reads the newest settings that there are. Without any, flod starts all the same: every sender then waits
// for an admin.
func openPublished(from, directory string, log *slog.Logger) *published {
	p := &published{file: filepath.Join(from, model.SettingsFile), directory: directory, log: log}
	best := &model.Settings{Format: model.SettingsFormat}
	for _, path := range []string{filepath.Join(directory, model.SettingsFile), p.file} {
		s, err := model.ReadSettings(path)
		switch {
		case err == nil && s.Version >= best.Version:
			if best = s; path == p.file {
				p.save(s) // else an older copy, or none, would be in force once this file is damaged
			}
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

// look takes newer settings, when there are some and use accepts them. What fails is tried again each time: the cause can
// be gone, such as AS data that was not there yet.
func (p *published) look(use func(*model.Settings) error) {
	info, err := os.Stat(p.file)
	if err != nil || (p.seen != nil && os.SameFile(p.seen, info) && info.ModTime().Equal(p.seen.ModTime()) && info.Size() == p.seen.Size()) {
		return
	}
	s, err := model.ReadSettings(p.file)
	if now := p.Current().Version; err == nil && s.Version <= now {
		p.seen = info
		text := ""
		if s.Version < now { // such as after a copy of the settings database that was put back by hand
			text = fmt.Sprintf("the published settings have version %d, and flod keeps its newer version %d. So no change reaches flod before version %d: put the copy of the settings database back with flo restore, which raises the number", s.Version, now, now+1)
		}
		p.report(text)
		return
	}
	if err == nil {
		err = use(s)
	}
	if err != nil {
		p.report(fmt.Sprintf("the newest settings cannot be used, and version %d stays: %v", p.Current().Version, err))
		return
	}
	p.seen = info
	p.current.Store(s)
	p.report("")
	p.log.Info("new settings are in force", "version", s.Version)
	p.save(s)
}

// save keeps a copy, and reports when it cannot.
func (p *published) save(s *model.Settings) {
	if err := p.keep(s); err != nil {
		p.log.Error("the copy of the settings cannot be saved, so flod cannot start without the published file", "error", err)
	}
}

func (p *published) report(text string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if text != "" && text != p.fault { // once, and not at each try
		p.log.Error(text)
	}
	p.fault = text
}

// keep saves a copy with its AS data. The data goes first, so that the copy never names a file that is not there. Without
// the data the routers still need the copy.
func (p *published) keep(s *model.Settings) error {
	own := *s
	if s.ASFile != "" {
		own.ASFile = asFile
		data, err := os.ReadFile(s.ASFile)
		if err == nil {
			err = model.WriteFile(filepath.Join(p.directory, asFile), data, 0o640)
		}
		if err != nil {
			own.ASFile = ""
			p.log.Warn("the copy of the settings has no AS data", "error", err)
		}
	}
	return model.WriteSettings(filepath.Join(p.directory, model.SettingsFile), &own)
}

func (p *published) faults() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.fault == "" {
		return nil
	}
	return []string{p.fault}
}
