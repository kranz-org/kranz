package service

import (
	"context"
	"strconv"
	"strings"
	"time"

	"github.com/kranz-org/kranz/internal/config"
	"github.com/kranz-org/kranz/internal/dockerengine"
)

type dockerLogClient interface {
	FollowLogsWithOptions(context.Context, string, dockerengine.LogOptions, func(string, string)) error
}

// Docker's since boundary is inclusive. Several lines can have the same
// timestamp, so skip only the records already consumed at that boundary.
type dockerLogCursor struct {
	at    time.Time
	count int
}

func (c *dockerLogCursor) reader(emit func(time.Time, string, string)) func(string, string) {
	resume := *c
	return func(stream, line string) {
		raw, body, found := strings.Cut(line, " ")
		at, err := time.Parse(time.RFC3339Nano, raw)
		if !found || err != nil {
			emit(time.Now(), stream, line)
			return
		}
		if at.Before(resume.at) {
			return
		}
		if at.Equal(resume.at) && resume.count > 0 {
			resume.count--
			return
		}
		if at.After(c.at) {
			c.at, c.count = at, 0
		}
		if at.Equal(c.at) {
			c.count++
		}
		emit(at, stream, body)
	}
}

type dockerLogTarget struct {
	id     string
	prefix string
	svc    *Service
}

func (m *Manager) followContainerLogs(ctx context.Context, client dockerLogClient, target dockerLogTarget, tail int) {
	svc := target.svc
	var cursor dockerLogCursor
	emit := func(at time.Time, stream, line string) {
		if ctx.Err() == nil {
			svc.AppendLogAtSource(at, stream, target.prefix+line)
		}
	}
	// Compose down can remove a container before the batch finishes. Drain
	// the open stream, but don't reopen it or launch docker logs while the
	// project monitor is waiting for the stop to finish.
	stopping := func() bool {
		status := svc.Status()
		return status == config.StatusStopping || status == config.StatusStopped
	}
	delay := time.Second
	for ctx.Err() == nil {
		if stopping() {
			// The monitor cancels removed targets. A failed stop may leave
			// the same ID running, in which case keep the existing cursor.
			select {
			case <-ctx.Done():
				return
			case <-time.After(time.Second):
				continue
			}
		}
		before := cursor
		opts := dockerengine.LogOptions{Tail: tail, Timestamps: true, Since: cursor.at}
		err := client.FollowLogsWithOptions(ctx, target.id, opts, cursor.reader(emit))
		if ctx.Err() != nil {
			return
		}
		// A stream interrupted after delivering data goes straight back to
		// the API. If opening it fails, follow only this container via CLI.
		if err != nil && cursor == before && !stopping() {
			m.followContainerCLI(ctx, target, tail, cursor.at, cursor.reader(emit))
		}
		if cursor != before {
			delay = time.Second
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(delay):
		}
		delay = min(30*time.Second, delay*2)
	}
}

func (m *Manager) followContainerCLI(ctx context.Context, target dockerLogTarget, tail int, since time.Time, onLine func(string, string)) {
	svc := target.svc
	args := []string{"logs", "--follow", "--timestamps"}
	if since.IsZero() {
		args = append(args, "--tail", strconv.Itoa(tail))
	} else {
		args = append(args, "--since", since.UTC().Format(time.RFC3339Nano))
	}
	args = append(args, target.id)
	var command string
	if spec := svc.Config.ComposeRuntime; spec != nil {
		command = config.BuildDockerLogCommand(spec.SSH, spec.WSL, spec.Docker, args, 0)
	} else if spec := svc.Config.ContainerRuntime; spec != nil {
		command = config.BuildDockerLogCommand(spec.SSH, spec.WSL, spec.Docker, args, 0)
	} else {
		return
	}
	// Periodically give the API another chance after an outage.
	fallback, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	action := config.Action{Command: command, Dir: svc.Config.Dir, Shell: svc.Config.Shell}
	id := lifecycleActionID(svc.Name, "logs")
	_, _ = m.actions.runDefinition(fallback, id, action, func(entry CapturedOutput) {
		onLine(entry.Source, entry.Text)
	})
}
