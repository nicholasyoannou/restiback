package engine

import (
	"time"

	"github.com/nicholasyoannou/restiback/internal/store"
)

const speedOver = 2 * time.Minute // recent enough to follow changes, long enough not to jump around

// What a backup costs is partly per file and partly per byte. A folder of small files says nothing about how long
// a video takes, so time left cannot come from bytes per second alone. These are first guesses, in seconds.
const (
	guessPerFile = 1.0 / 300
	guessPerByte = 1.0 / 3e6
	guessWeight  = 60.0 // the guesses count as much as this many seconds of measuring
)

// meter works out speed, percentage and time left from progress.
type meter struct {
	samples []sample
	last    sample // end of the last stretch used for learning

	// Sums for a least-squares fit of seconds = x*files*guessPerFile + y*bytes*guessPerByte.
	ff, fb, bb, ft, bt float64
}

type sample struct {
	at           time.Time
	files, bytes int64
}

func (m *meter) add(p store.Progress, now time.Time) store.Progress {
	s := sample{now, p.FilesDone, p.BytesDone}
	if len(m.samples) == 0 {
		m.last = s
	}
	m.samples = append(m.samples, s)
	for len(m.samples) > 2 && now.Sub(m.samples[1].at) >= speedOver {
		m.samples = m.samples[1:]
	}
	first := m.samples[0]
	if t := now.Sub(first.at).Seconds(); t >= 1 {
		p.BytesPerSec = int64(float64(s.bytes-first.bytes) / t)
		p.FilesPerSec = int64(float64(s.files-first.files) / t)
	}
	if t := now.Sub(m.last.at).Seconds(); t >= 10 {
		f, b := float64(s.files-m.last.files)*guessPerFile, float64(s.bytes-m.last.bytes)*guessPerByte
		const fade = 0.995 // slowly forget, so a change of network is noticed
		// Without this weight, a short burst of data that was already in the storage would count more than hours of
		// real uploading.
		w := 1 / max(1e-3, f+b)
		m.ff, m.fb, m.bb, m.ft, m.bt = m.ff*fade+w*f*f, m.fb*fade+w*f*b, m.bb*fade+w*b*b, m.ft*fade+w*f*t, m.bt*fade+w*b*t
		m.last = s
	}
	if p.Counting || p.FilesTotal == 0 {
		return p
	}
	cost := func(files, bytes int64) float64 { return float64(files)*guessPerFile + float64(bytes)*guessPerByte }
	// With the fixed guesses, so the bar never moves backwards.
	p.Percent = min(0.99, cost(p.FilesDone, p.BytesDone)/max(1e-9, cost(p.FilesTotal, p.BytesTotal)))
	x, y := m.fit()
	p.SecondsLeft = int64(x*float64(max(0, p.FilesTotal-p.FilesDone))*guessPerFile + y*float64(max(0, p.BytesTotal-p.BytesDone))*guessPerByte)
	return p
}

// fit says how much slower or faster than guessed files and bytes go.
func (m *meter) fit() (perFile, perByte float64) {
	const w = guessWeight
	ff, bb, ft, bt := m.ff+w, m.bb+w, m.ft+w, m.bt+w
	det := ff*bb - m.fb*m.fb
	return max(0.05, (ft*bb-bt*m.fb)/det), max(0.05, (bt*ff-ft*m.fb)/det)
}
