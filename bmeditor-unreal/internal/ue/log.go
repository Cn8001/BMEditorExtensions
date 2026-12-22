package ue

import (
	"io"
	"os"
	"path/filepath"
	"strings"
)

// Log follows Saved/Logs/<Project>.log. Each start of the editor or the
// game renames the last one and writes a new one.
type Log struct {
	Path string
	info os.FileInfo
	at   int64
	rest string // the start of a line not ended yet
}

// LogPath is the log of the project whose .uproject is file.
func LogPath(file string) string {
	name := strings.TrimSuffix(filepath.Base(file), filepath.Ext(file))
	return filepath.Join(filepath.Dir(file), "Saved", "Logs", name+".log")
}

const (
	tail  = 512 << 10 // of a log that is there already
	chunk = 1 << 20   // at most, each time
)

// Poll reads what was written since the last one. fresh says it is another
// log than before.
func (l *Log) Poll() (lines []string, fresh bool, err error) {
	f, err := os.Open(l.Path)
	if err != nil {
		return nil, false, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return nil, false, err
	}
	skip := false
	if l.info == nil || !os.SameFile(l.info, info) || info.Size() < l.at {
		fresh = true
		l.at, l.rest = max(0, info.Size()-tail), ""
		skip = l.at > 0 // the middle of a line
	}
	l.info = info
	raw, err := io.ReadAll(io.NewSectionReader(f, l.at, chunk))
	if err != nil {
		return nil, fresh, err
	}
	first := l.at == 0
	l.at += int64(len(raw))
	text := l.rest + string(raw)
	if first {
		text = strings.TrimPrefix(text, "\ufeff")
	}
	parts := strings.Split(text, "\n")
	l.rest = parts[len(parts)-1]
	parts = parts[:len(parts)-1]
	if skip && len(parts) > 0 {
		parts = parts[1:]
	}
	for _, s := range parts {
		lines = append(lines, strings.TrimRight(s, "\r"))
	}
	return lines, fresh, nil
}
