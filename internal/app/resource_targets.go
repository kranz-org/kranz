package app

import "github.com/kranz-org/kranz/internal/service"

func (l *Local) ResourceTargets() []service.ResourceTarget { return l.manager.ResourceTargets() }

func (l *Local) ResourceTransitions(since uint64) ([]service.Transition, uint64, bool) {
	events, _, latest, truncated := l.manager.Journal().Since(since, 0)
	return events, latest, truncated
}
