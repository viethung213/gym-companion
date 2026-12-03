package aggregate

// PlanHistory is what the earlier sessions of one plan allow for a new start.
type PlanHistory struct {
	Scheduled *WorkoutSession
	Aborted   bool
	Used      bool
}

// RetryAllowed reports whether an aborted plan may be started again.
func (p PlanHistory) RetryAllowed() bool { return p.Aborted && !p.Used }

// SummarizePlanHistory classifies earlier sessions of one plan: an aborted
// attempt permits a retry, while a completed, anomalous or running one uses the plan.
func SummarizePlanHistory(history []*WorkoutSession) PlanHistory {
	var summary PlanHistory
	for _, session := range history {
		switch session.Status() {
		case StatusScheduled:
			if summary.Scheduled == nil {
				summary.Scheduled = session
			}
		case StatusAborted:
			summary.Aborted = true
		default:
			summary.Used = true
		}
	}
	return summary
}
