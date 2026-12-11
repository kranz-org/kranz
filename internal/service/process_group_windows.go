package service

import "github.com/kranz-org/kranz/internal/processid"

func sameProcessGroup(leaderPID, candidatePID int) bool {
	for depth := 0; depth < 64 && candidatePID > 0; depth++ {
		if leaderPID == candidatePID {
			return true
		}
		parent, err := processid.Parent(candidatePID)
		if err != nil || parent == candidatePID {
			break
		}
		candidatePID = parent
	}
	return false
}
