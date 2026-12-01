package runtime

import (
	"time"

	"github.com/kranz-org/kranz/internal/processid"
)

func processIdentity(pid int) (int, string, error) { return processid.Identity(pid) }
func processParent(pid int) (int, error)           { return processid.Parent(pid) }
func processStartedAt(pid int) (time.Time, error)  { return processid.StartedAt(pid) }
