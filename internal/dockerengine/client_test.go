package dockerengine

import (
	"bytes"
	"context"
	"encoding/binary"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/kranz-org/kranz/internal/config"
)

func TestClientPingListEventsAndLogsOverTCP(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/_ping":
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("OK"))
		case "/containers/json":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`[
				{
					"Id": "cid-1",
					"Names": ["/shop-api-1"],
					"State": "running",
					"Status": "Up 2 minutes (healthy)",
					"Labels": {"com.docker.compose.project": "shop", "com.docker.compose.service": "api"},
					"Ports": [{"PrivatePort": 8080, "PublicPort": 18080, "Type": "tcp"}]
				},
				{
					"Id": "cid-2",
					"Names": ["/shop-db-1"],
					"State": "running",
					"Status": "Up 2 minutes (unhealthy)",
					"Labels": {"com.docker.compose.project": "shop", "com.docker.compose.service": "db"},
					"Ports": [{"PrivatePort": 5432}]
				}
			]`))
		case "/events":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte("{\"Type\":\"container\",\"Action\":\"start\",\"Actor\":{\"ID\":\"cid-1\",\"Attributes\":{\"com.docker.compose.service\":\"api\"}}}\n"))
		case "/containers/cid-1/logs":
			var buf bytes.Buffer
			writeFrame(&buf, 1, "hello stdout\n")
			writeFrame(&buf, 2, "warn stderr\n")
			_, _ = w.Write(buf.Bytes())
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	endpoint := "tcp://" + strings.TrimPrefix(srv.URL, "http://")
	client := NewClient(Target{Docker: &config.DockerConnectionConfig{Host: endpoint}})
	defer client.Close()

	ctx := context.Background()
	if err := client.Ping(ctx); err != nil {
		t.Fatalf("Ping failed: %v", err)
	}

	containers, err := client.ListContainers(ctx, nil)
	if err != nil {
		t.Fatalf("ListContainers failed: %v", err)
	}
	if len(containers) != 2 {
		t.Fatalf("expected 2 containers, got %d", len(containers))
	}
	if containers[0].HealthStatus() != "healthy" {
		t.Errorf("container 0 health = %q, want healthy", containers[0].HealthStatus())
	}
	if ports := containers[0].PublishedPorts(); len(ports) != 1 || ports[0] != 18080 {
		t.Errorf("container 0 published ports = %v, want [18080]", ports)
	}
	if containers[1].HealthStatus() != "unhealthy" {
		t.Errorf("container 1 health = %q, want unhealthy", containers[1].HealthStatus())
	}

	var events []Event
	if err := client.Events(ctx, nil, func(ev Event) { events = append(events, ev) }); err != nil {
		t.Fatalf("Events failed: %v", err)
	}
	if len(events) != 1 || events[0].Action != "start" || events[0].Actor.Attributes["com.docker.compose.service"] != "api" {
		t.Fatalf("unexpected events: %+v", events)
	}

	var logLines []string
	if err := client.FollowLogs(ctx, "cid-1", 50, func(stream, line string) {
		logLines = append(logLines, stream+":"+line)
	}); err != nil {
		t.Fatalf("FollowLogs failed: %v", err)
	}
	if len(logLines) != 2 || logLines[0] != "stdout:hello stdout" || logLines[1] != "stderr:warn stderr" {
		t.Fatalf("unexpected demuxed log lines: %v", logLines)
	}
}

func TestDemuxPlainTTYLogs(t *testing.T) {
	var lines []string
	err := demuxDockerLogStream(strings.NewReader("plain line 1\nplain line 2\n"), func(stream, line string) {
		lines = append(lines, stream+":"+line)
	})
	if err != nil {
		t.Fatalf("demuxDockerLogStream failed: %v", err)
	}
	if len(lines) != 2 || lines[0] != "stdout:plain line 1" || lines[1] != "stdout:plain line 2" {
		t.Fatalf("unexpected plain TTY lines: %v", lines)
	}
}

func TestDemuxRejectsOversizedFrame(t *testing.T) {
	var hdr [8]byte
	hdr[0] = 1
	binary.BigEndian.PutUint32(hdr[4:8], 10*1024*1024)
	if err := demuxDockerLogStream(bytes.NewReader(hdr[:]), nil); err == nil {
		t.Fatal("expected error for oversized docker log frame")
	}
}

func writeFrame(buf *bytes.Buffer, streamType byte, payload string) {
	var hdr [8]byte
	hdr[0] = streamType
	binary.BigEndian.PutUint32(hdr[4:8], uint32(len(payload)))
	buf.Write(hdr[:])
	buf.WriteString(payload)
}

func TestLogResumeRequestsUnboundedHistorySinceCursor(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if q.Get("since") != "1700000000.000000023" || q.Has("tail") || q.Get("timestamps") != "1" || q.Get("follow") != "1" {
			t.Errorf("incorrect resume query %s", r.URL.RawQuery)
		}
		var buf bytes.Buffer
		writeFrame(&buf, 2, "line\n")
		_, _ = w.Write(buf.Bytes())
	}))
	defer srv.Close()
	client := NewClient(Target{Docker: &config.DockerConnectionConfig{Host: "tcp://" + strings.TrimPrefix(srv.URL, "http://")}})
	defer client.Close()
	var got string
	err := client.FollowLogsWithOptions(t.Context(), "worker", LogOptions{Since: time.Unix(1700000000, 23), Tail: 50, Timestamps: true}, func(stream, line string) { got = stream + ":" + line })
	if err != nil || got != "stderr:line" {
		t.Fatalf("log = %q, err = %v", got, err)
	}
}

func TestInterruptedDockerFrameDoesNotEmitPartialLine(t *testing.T) {
	var buf bytes.Buffer
	writeFrame(&buf, 1, "partial\n")
	buf.Truncate(buf.Len() - 3)
	err := demuxDockerLogStream(&buf, func(string, string) { t.Error("published an incomplete record") })
	if err == nil {
		t.Error("expected truncated frame error")
	}
}

func TestSSHLogGroupsAreBoundedAndReuseSlots(t *testing.T) {
	client := NewClient(Target{SSH: &config.SSHConnectionConfig{Host: "lab.example"}})
	defer client.Close()
	var release []func()
	for range 13 {
		_, free := client.reserveLogGroup()
		release = append(release, free)
	}
	if len(client.logGroups) != 3 {
		t.Fatalf("masters for 13 streams: %d", len(client.logGroups))
	}
	for _, g := range client.logGroups {
		if g.active > logsPerSSHMaster {
			t.Errorf("too many channels: %d", g.active)
		}
	}
	release[0]()
	group, free := client.reserveLogGroup()
	if group != client.logGroups[0] {
		t.Error("did not reuse freed channel")
	}
	free()
	for _, closeGroup := range release[1:] {
		closeGroup()
	}
}

func TestDemuxDockerLogStreamReassemblesSplitFrames(t *testing.T) {
	var buf bytes.Buffer
	writeFrame := func(stream byte, payload string) {
		var hdr [8]byte
		hdr[0] = stream
		binary.BigEndian.PutUint32(hdr[4:8], uint32(len(payload)))
		buf.Write(hdr[:])
		buf.WriteString(payload)
	}
	writeFrame(1, "hello ")
	writeFrame(1, "world\nsecond")
	writeFrame(2, "err-line\n")

	var lines []string
	if err := demuxDockerLogStream(&buf, func(stream, line string) {
		lines = append(lines, stream+":"+line)
	}); err != nil {
		t.Fatalf("demuxDockerLogStream failed: %v", err)
	}
	want := []string{"stdout:hello world", "stderr:err-line", "stdout:second"}
	if len(lines) != len(want) {
		t.Fatalf("got %v, want %v", lines, want)
	}
	for i := range want {
		if lines[i] != want[i] {
			t.Fatalf("line %d = %q, want %q", i, lines[i], want[i])
		}
	}
}
