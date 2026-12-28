package engine

import (
	"time"

	"github.com/nicholasyoannou/restiback/internal/store"
)

const (
	speedOver   = 2 * time.Minute  // recent enough to follow changes, long enough not to jump around
	settleAfter = 10 * time.Second // restic counts files while it works; the totals are final once they stop growing
)

// meter works out speed and time left from recent progress.
type meter struct {
	samples []sample
	total   int64
	grew    time.Time
}

type sample struct {
	at    time.Time
	bytes int64
}

func (m *meter) add(p store.Progress, now time.Time) store.Progress {
	if p.BytesTotal != m.total || m.grew.IsZero() {
		m.total, m.grew = p.BytesTotal, now
	}
	m.samples = append(m.samples, sample{now, p.BytesDone})
	for len(m.samples) > 2 && now.Sub(m.samples[1].at) >= speedOver {
		m.samples = m.samples[1:]
	}
	first := m.samples[0]
	if s := now.Sub(first.at).Seconds(); s >= 1 {
		p.BytesPerSec = int64(float64(p.BytesDone-first.bytes) / s)
	}
	if now.Sub(m.grew) < settleAfter && p.Percent < 1 {
		p.Counting, p.Percent = true, 0
	} else if p.BytesPerSec > 0 {
		p.SecondsLeft = max(0, p.BytesTotal-p.BytesDone) / p.BytesPerSec
	}
	return p
}
