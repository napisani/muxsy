package automations

import "slices"

func finishedCalls(calls, queued []Call) []Call {
	if len(queued) == 0 {
		return calls
	}
	merged := slices.Clone(calls)
	for _, early := range queued {
		i := slices.IndexFunc(merged, func(c Call) bool { return c.Send == early.Send })
		if i < 0 {
			merged = append(merged, early)
			continue
		}
		merged[i].Work, merged[i].Progress, merged[i].Report = early.Work, early.Progress, early.Report
	}
	return merged
}

func (r Run) work() (substantive, open bool) {
	for _, c := range r.Calls {
		if c.Send == "" {
			continue
		}
		substantive = true
		if !c.workSettled() {
			open = true
		}
	}
	return substantive || r.Outcome == Failed || r.Outcome == Interrupted || r.Outcome == Done, open
}

// Recent occurrences, unresolved sends and completed work have independent
// budgets. Neither an empty poll nor a missing agent can crowd out all evidence.
func (s *State) trimHistory() {
	if len(s.Runs) <= runsKept {
		return
	}
	var pending, finished int
	kept := make([]Run, 0, len(s.Runs))
	for i := len(s.Runs) - 1; i >= 0; i-- {
		r := s.Runs[i]
		keep := i >= len(s.Runs)-runsKept || r.ID == s.Running
		useful, open := r.work()
		switch {
		case open:
			pending++
			if pending <= runsKept {
				keep = true
			} else if !keep {
				s.WorkOverflow = true
			}
		case useful:
			finished++
			keep = keep || finished <= runsKept
		}
		if keep {
			kept = append(kept, r)
		}
	}
	slices.Reverse(kept)
	s.Runs = kept
}

func (s State) History(work bool) []Run {
	if !work {
		return s.Runs[max(0, len(s.Runs)-runsKept):]
	}
	result := make([]Run, 0, len(s.Runs))
	for _, r := range s.Runs {
		if useful, _ := r.work(); useful {
			result = append(result, r)
		}
	}
	return result
}
