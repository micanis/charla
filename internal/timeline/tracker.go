// Package timeline keeps one agent's conversation in step with the daemon:
// history first, then the live timeline subscription, with seq / epoch
// checks so that nothing is shown twice or silently skipped.
package timeline

// Verdict is what to do with a timeline event.
type Verdict int

const (
	// Apply the event and advance the cursor.
	Apply Verdict = iota
	// Duplicate: already seen, drop it.
	Duplicate
	// Gap: events between the cursor and this one are missing.
	Gap
	// Reset: the epoch changed; the timeline must be reloaded.
	Reset
)

func (v Verdict) String() string {
	return [...]string{"apply", "duplicate", "gap", "reset"}[v]
}

// Tracker remembers the last applied (epoch, seq) of one agent's timeline.
type Tracker struct {
	Epoch string
	Seq   int64
}

// Check classifies a timeline event without changing the tracker.
// Events without a seq (turn_started etc.) are always applied.
func (t *Tracker) Check(epoch string, seq *int64) Verdict {
	if seq == nil {
		return Apply
	}
	switch {
	case t.Epoch == "":
		// Nothing loaded yet: accept whatever comes first.
		return Apply
	case epoch != "" && epoch != t.Epoch:
		return Reset
	case *seq <= t.Seq:
		return Duplicate
	case *seq == t.Seq+1:
		return Apply
	default:
		return Gap
	}
}

// Advance records that the event at (epoch, seq) was applied.
func (t *Tracker) Advance(epoch string, seq int64) {
	if epoch != "" {
		t.Epoch = epoch
	}
	if seq > t.Seq {
		t.Seq = seq
	}
}

// Set moves the tracker to a cursor, e.g. after loading history.
func (t *Tracker) Set(epoch string, seq int64) {
	t.Epoch = epoch
	t.Seq = seq
}
