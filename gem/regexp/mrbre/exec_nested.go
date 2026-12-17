package mrbre

const (
	nestEnter = -1
	nestLeave = -2
)

type captureEvent struct {
	slot, pos, depth int
}

// Capture events share the VM's undo stack so backtracking drops them along
// with the captures it restores. On a successful lookaround or atomic group
// the capture events survive, just like the ordinary capture offsets.
func (m *backtrackState) recordCapture(slot, pos int) bool {
	if len(m.cp)+len(m.undo) >= stackLimit {
		return false
	}
	depth := 0
	if n := len(m.history); n != 0 {
		depth = m.history[n-1].depth
	}
	switch slot {
	case nestEnter:
		depth++
	case nestLeave:
		depth--
	}
	m.history = append(m.history, captureEvent{slot, pos, depth})
	m.undo = append(m.undo, undoEntry{slot: -1})
	return true
}

func (m *backtrackState) captureAtLevel(ref nestedRef, poll *matchPoll) (int, int, error) {
	if len(m.history) == 0 {
		return -1, -1, nil
	}
	depth := m.history[len(m.history)-1].depth + ref.level
	end := -1
	for i := len(m.history) - 1; i >= 0; i-- {
		if poll.expired() {
			return -1, -1, ErrMatchTimeout
		}
		event := m.history[i]
		if event.depth != depth || event.slot < 0 || ref.groups&(1<<(event.slot/2)) == 0 {
			continue
		}
		if event.slot&1 != 0 {
			end = event.pos
		} else if end >= 0 {
			return event.pos, end, nil
		}
	}
	return -1, -1, nil
}
