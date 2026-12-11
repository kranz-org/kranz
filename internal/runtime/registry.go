package runtime

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/kranz-org/kranz/internal/app"
	"github.com/kranz-org/kranz/internal/config"
)

const metadataVersion = 1

// registryRepairDialTimeout bounds the liveness probe that decides whether
// a descriptor found in a lock body still belongs to a running runtime.
const registryRepairDialTimeout = 150 * time.Millisecond

type SessionState string

const (
	SessionRunning      SessionState = "running"
	SessionIncompatible SessionState = "incompatible"
	SessionUnreachable  SessionState = "unreachable"
	SessionStale        SessionState = "stale"
)

type SessionMetadata struct {
	MetadataVersion    int       `json:"metadata_version"`
	ID                 string    `json:"id"`
	Name               string    `json:"name"`
	Project            string    `json:"project"`
	PID                int       `json:"pid"`
	ProcessStarted     time.Time `json:"process_started_at"`
	ProcessFingerprint string    `json:"process_birth_fingerprint"`
	KranzVersion       string    `json:"kranz_version"`
	ProtocolMin        int       `json:"protocol_min"`
	ProtocolMax        int       `json:"protocol_max"`
	Socket             string    `json:"socket"`
	Mode               string    `json:"mode"`
	StartedAt          time.Time `json:"started_at"`
	Directory          string    `json:"directory"`
}

type SessionRecord struct {
	SessionMetadata
	State SessionState `json:"state"`
	// Services and Running are nil when the runtime could not be reached, so a
	// caller can tell "no services" from "state unknown".
	Services *int `json:"services"`
	Running  *int `json:"running"`
	// Clients counts user-facing connections, nil when the runtime could not be
	// reached. The listing probe and background owner are excluded.
	Clients *int `json:"clients"`
	// ClientSurfaces lists the unique delivery-surface labels (for example
	// "tui", "mcp") currently connected, excluding the listing probe itself
	// and the background owner connection a detached runtime keeps for its
	// own ownership bookkeeping. Nil when the runtime could not be reached.
	ClientSurfaces []string `json:"client_surfaces"`
}

type Registry struct {
	root       string
	socketRoot string
}

func DefaultRegistry() (*Registry, error) {
	root, err := defaultRegistryRoot()
	if err != nil {
		return nil, err
	}
	return NewRegistry(root)
}

func NewRegistry(root string) (*Registry, error) {
	if err := ensureOwnedDirectory(root); err != nil {
		return nil, fmt.Errorf("create runtime registry: %w", err)
	}
	socketRoot, err := registrySocketRoot(root)
	if err != nil {
		return nil, fmt.Errorf("create runtime socket directory: %w", err)
	}
	return &Registry{root: root, socketRoot: socketRoot}, nil
}

type SessionConflictError struct{ Name string }

func (e *SessionConflictError) Error() string {
	return fmt.Sprintf("runtime %q is already active", e.Name)
}

type SessionNotFoundError struct{ Reference string }

func (e *SessionNotFoundError) Error() string {
	return fmt.Sprintf("runtime %q was not found", e.Reference)
}

type AmbiguousSessionError struct {
	Reference string
	Matches   []string
}

func (e *AmbiguousSessionError) Error() string {
	return fmt.Sprintf("runtime reference %q is ambiguous (%s)", e.Reference, strings.Join(e.Matches, ", "))
}

type SessionHandle struct {
	registry      *Registry
	lock          *os.File
	meta          SessionMetadata
	mu            sync.Mutex
	lastOwnership string
	closed        bool
}

func (h *SessionHandle) Metadata() SessionMetadata { return h.meta }

type OwnershipSnapshot struct {
	Version   int            `json:"ownership_version"`
	SessionID string         `json:"session_id"`
	Processes []OwnedProcess `json:"processes"`
}

type OwnedProcess struct {
	Service     string `json:"service"`
	PID         int    `json:"pid"`
	PGID        int    `json:"pgid"`
	Fingerprint string `json:"birth_fingerprint"`
}

type ForceDownError struct{ Reason string }

func (e *ForceDownError) Error() string { return "refusing forced shutdown: " + e.Reason }

func (r *Registry) Acquire(name string) (*SessionHandle, error) {
	return r.acquire(name, nil)
}

func (r *Registry) acquire(name string, afterOpen func()) (*SessionHandle, error) {
	lockPath := r.lockPath(name)
	for attempts := 0; attempts < 8; attempts++ {
		file, err := openLockFile(lockPath, true)
		if err != nil {
			return nil, fmt.Errorf("open runtime lock: %w", err)
		}
		if afterOpen != nil {
			afterOpen()
			afterOpen = nil
		}
		locked, err := tryLockFile(file)
		if err != nil {
			_ = file.Close()
			return nil, fmt.Errorf("lock runtime %q: %w", name, err)
		}
		if !locked {
			matched, statErr := sameOpenFile(file, lockPath)
			_ = file.Close()
			if statErr == nil && matched {
				// Restore discovery if the owner is still running and its
				// descriptor has gone missing.
				r.repairLostDescriptors()
				return nil, &SessionConflictError{Name: name}
			}
			continue
		}
		matched, err := sameOpenFile(file, lockPath)
		if err == nil && matched {
			live, socket := r.existingSessionLive(name)
			if live {
				_ = unlockFile(file)
				_ = file.Close()
				return nil, &SessionConflictError{Name: name}
			}
			if socket != "" {
				cleanupEndpoint(socket)
			}
			_ = os.Remove(r.metadataPath(name))
			_ = os.Remove(r.ownershipPath(name))
			return &SessionHandle{registry: r, lock: file}, nil
		}
		_ = unlockFile(file)
		_ = file.Close()
	}
	return nil, fmt.Errorf("runtime lock %q kept changing", name)
}

// repairLostDescriptors republishes the descriptor of any runtime that is
// still alive and still owns its name but whose <name>.json has gone
// missing. Without this the runtime is stranded: discovery finds nothing,
// so status, attach and down all report an empty project, while the lock
// it still holds refuses a fresh start under the same name. Nothing else
// recreates the file — a live session rewrites its ownership snapshot but
// publishes its descriptor exactly once, at startup.
//
// A descriptor is only trusted when the lock is currently held and the
// socket still answers, so neither a leftover body nor a runtime that
// exited can be brought back.
func (r *Registry) repairLostDescriptors() {
	locks, err := filepath.Glob(filepath.Join(r.root, "*.lock"))
	if err != nil {
		return
	}
	for _, lockPath := range locks {
		name := strings.TrimSuffix(filepath.Base(lockPath), ".lock")
		if _, err := os.Stat(r.metadataPath(name)); err == nil {
			continue
		}
		// An empty body is the common case: every lock left by a closed
		// session, and every lock written before descriptors were
		// recorded here at all.
		if info, err := os.Stat(lockPath); err != nil || info.Size() == 0 {
			continue
		}
		data, err := os.ReadFile(lockPath)
		if err != nil {
			continue
		}
		var metadata SessionMetadata
		if json.Unmarshal(data, &metadata) != nil || metadata.MetadataVersion != metadataVersion || metadata.Name != name || metadata.Socket == "" {
			continue
		}
		if locked, err := r.isLocked(name); err != nil || !locked {
			continue
		}
		conn, err := dialEndpointTimeout(metadata.Socket, registryRepairDialTimeout)
		if err != nil {
			continue
		}
		_ = conn.Close()
		_ = atomicJSON(r.metadataPath(name), metadata)
	}
}

func (r *Registry) existingSessionLive(name string) (bool, string) {
	data, err := os.ReadFile(r.metadataPath(name))
	if err != nil {
		return false, ""
	}
	var metadata SessionMetadata
	if json.Unmarshal(data, &metadata) != nil || metadata.Socket == "" {
		return false, ""
	}
	conn, err := dialEndpointTimeout(metadata.Socket, 150*time.Millisecond)
	if err != nil {
		return false, metadata.Socket
	}
	_ = conn.Close()
	return true, metadata.Socket
}

func sameOpenFile(file *os.File, path string) (bool, error) {
	opened, err := file.Stat()
	if err != nil {
		return false, err
	}
	current, err := os.Stat(path)
	if err != nil {
		return false, err
	}
	return os.SameFile(opened, current), nil
}

func (h *SessionHandle) Prepare(project, version, mode, directory string) (SessionMetadata, error) {
	idBytes := make([]byte, 16)
	if _, err := rand.Read(idBytes); err != nil {
		return SessionMetadata{}, fmt.Errorf("create session id: %w", err)
	}
	now := time.Now().UTC()
	started, err := processStartedAt(os.Getpid())
	if err != nil {
		return SessionMetadata{}, fmt.Errorf("identify runtime process start: %w", err)
	}
	_, fingerprint, err := processIdentity(os.Getpid())
	if err != nil {
		return SessionMetadata{}, fmt.Errorf("identify runtime process: %w", err)
	}
	hash := sha256.Sum256([]byte(h.registry.root + "\x00" + hex.EncodeToString(idBytes)))
	socket, err := sessionEndpoint(h.registry.socketRoot, hex.EncodeToString(hash[:8]))
	if err != nil {
		return SessionMetadata{}, fmt.Errorf("create session endpoint: %w", err)
	}
	cleanupEndpoint(socket)
	h.meta = SessionMetadata{MetadataVersion: metadataVersion, ID: hex.EncodeToString(idBytes), Name: strings.TrimSuffix(filepath.Base(h.lock.Name()), ".lock"), Project: project, PID: os.Getpid(), ProcessStarted: started, ProcessFingerprint: fingerprint, KranzVersion: version, ProtocolMin: protocolVersion, ProtocolMax: protocolVersion, Socket: socket, Mode: mode, StartedAt: now, Directory: directory}
	return h.meta, nil
}

// Publish atomically makes a listening session discoverable. Call it only
// after the socket has been bound and permissioned.
func (h *SessionHandle) Publish() error {
	if h.meta.ID == "" {
		return errors.New("runtime metadata was not prepared")
	}
	if err := atomicJSON(h.registry.metadataPath(h.meta.Name), h.meta); err != nil {
		return err
	}
	if err := h.recordLockDescriptor(); err != nil {
		return err
	}
	return h.UpdateOwnership(nil)
}

// recordLockDescriptor copies the metadata into the lock file this session
// already holds, so the answer to "who owns this name" and the answer to
// "what is it" live in one place. Losing the descriptor file alone then
// costs nothing: the lock body outlives it and listing restores it. The
// body is only ever written by the owner, which holds the lock exclusively.
func (h *SessionHandle) recordLockDescriptor() error {
	encoded, err := json.Marshal(h.meta)
	if err != nil {
		return err
	}
	if err := h.lock.Truncate(int64(len(encoded))); err != nil {
		return err
	}
	if _, err := h.lock.WriteAt(encoded, 0); err != nil {
		return err
	}
	return h.lock.Sync()
}

// UpdateOwnership replaces the recovery snapshot without recording commands,
// environment, or other secrets. A birth fingerprint makes PID reuse safe to
// reject during a later forced shutdown.
func (h *SessionHandle) UpdateOwnership(services []*app.ServiceSnapshot) error {
	processes := make([]OwnedProcess, 0, len(services))
	for _, service := range services {
		if service == nil || service.State.PID <= 0 {
			continue
		}
		pgid, fingerprint, err := processIdentity(service.State.PID)
		if err != nil {
			continue
		}
		processes = append(processes, OwnedProcess{Service: service.Name, PID: service.State.PID, PGID: pgid, Fingerprint: fingerprint})
	}
	sort.Slice(processes, func(i, j int) bool { return processes[i].Service < processes[j].Service })
	snapshot := OwnershipSnapshot{Version: 1, SessionID: h.meta.ID, Processes: processes}
	encoded, err := json.Marshal(snapshot)
	if err != nil {
		return err
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if string(encoded) == h.lastOwnership {
		return nil
	}
	if err := atomicJSON(h.registry.ownershipPath(h.meta.Name), snapshot); err != nil {
		return err
	}
	h.lastOwnership = string(encoded)
	return nil
}

func (h *SessionHandle) Close() error {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closed {
		return nil
	}
	h.closed = true
	if h.meta.Socket != "" {
		cleanupEndpoint(h.meta.Socket)
	}
	if h.meta.Name != "" {
		_ = os.Remove(h.registry.metadataPath(h.meta.Name))
		_ = os.Remove(h.registry.ownershipPath(h.meta.Name))
	}
	// Lock files outlive the sessions that used them, so a shutdown must
	// leave no descriptor behind for recovery to find.
	_ = h.lock.Truncate(0)
	err := unlockFile(h.lock)
	return errors.Join(err, h.lock.Close())
}

func atomicJSON(path string, value any) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), ".kranz-meta-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		return err
	}
	err = json.NewEncoder(tmp).Encode(value)
	if err == nil {
		err = tmp.Sync()
	}
	if closeErr := tmp.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	return replaceRegistryFile(tmpName, path)
}

// registryProbeSurface identifies the transient connection List/Resolve opens
// to inspect each session. It is deliberately distinct from every real
// delivery surface ("tui", "cli", "mcp", ...) so it can be excluded from
// client-facing counts and labels by identity rather than by a fragile
// off-by-one assumption.
const registryProbeSurface = "probe"

// backgroundOwnerSurface is the connection a detached runtime's owning
// process keeps open for the lifetime of the runtime to record ownership
// snapshots. It is infrastructure, not a delivery surface a person or agent
// is using, so it is excluded the same way the probe is.
const backgroundOwnerSurface = "background"

// registryProbeConcurrency keeps discovery responsive when one registered
// socket is slow without opening an unbounded number of connections when a
// user has many runtimes.
const registryProbeConcurrency = 8

func (r *Registry) List(ctx context.Context, clientVersion string) ([]SessionRecord, error) {
	return r.list(ctx, clientVersion, false)
}

func (r *Registry) list(ctx context.Context, clientVersion string, includeStale bool) ([]SessionRecord, error) {
	r.repairLostDescriptors()
	paths, err := filepath.Glob(filepath.Join(r.root, "*.json"))
	if err != nil {
		return nil, err
	}
	records := make([]SessionRecord, 0, len(paths))
	var recordsMu sync.Mutex
	var probes sync.WaitGroup
	probeSlots := make(chan struct{}, registryProbeConcurrency)
	for _, path := range paths {
		if strings.HasSuffix(path, ".ownership.json") {
			continue
		}
		var metadata SessionMetadata
		data, readErr := os.ReadFile(path)
		if readErr != nil || json.Unmarshal(data, &metadata) != nil || metadata.MetadataVersion != metadataVersion {
			continue
		}
		locked, probeErr := r.isLocked(metadata.Name)
		if probeErr != nil {
			continue
		}
		probes.Add(1)
		go func(metadata SessionMetadata, locked bool) {
			defer probes.Done()
			probeSlots <- struct{}{}
			defer func() { <-probeSlots }()
			record, keep := r.probeRecord(ctx, metadata, locked, clientVersion, includeStale)
			if !keep {
				return
			}
			recordsMu.Lock()
			records = append(records, record)
			recordsMu.Unlock()
		}(metadata, locked)
	}
	probes.Wait()
	sort.Slice(records, func(i, j int) bool { return records[i].Name < records[j].Name })
	return records, nil
}

func (r *Registry) probeRecord(ctx context.Context, metadata SessionMetadata, locked bool, clientVersion string, includeStale bool) (SessionRecord, bool) {
	record := SessionRecord{SessionMetadata: metadata, State: SessionUnreachable}
	client, dialErr := DialContextWithIdentity(ctx, metadata.Socket, clientVersion,
		ClientIdentity{Surface: registryProbeSurface, Label: "Kranz runtime discovery"})
	// Only a failed dial is evidence that the socket behind this record is
	// gone; a runtime that answered and then ran out of the caller's listing
	// budget is alive and must keep its registration. Deleting is driven by
	// dialErr alone, never by an inspection error recorded after a successful
	// handshake.
	if dialErr == nil {
		// Client inspection methods predate context-aware discovery. Closing the
		// probe on cancellation makes their background RPCs obey the caller's
		// list deadline as one unit.
		stopClose := context.AfterFunc(ctx, func() { _ = client.Close() })
		snapshots := client.Services()
		connected, clientsErr := client.Clients()
		stopClose()
		_ = client.Close()
		if ctx.Err() == nil && clientsErr == nil {
			count := len(snapshots)
			running := 0
			for _, snapshot := range snapshots {
				if snapshot.State.Status == config.StatusRunning {
					running++
				}
			}
			record.Services, record.Running = &count, &running
			record.State = SessionRunning
			others := 0
			seen := make(map[string]bool, len(connected))
			surfaces := make([]string, 0, len(connected))
			for _, info := range connected {
				if info.Surface == registryProbeSurface || info.Surface == backgroundOwnerSurface {
					continue
				}
				others++
				if !seen[info.Surface] {
					seen[info.Surface] = true
					surfaces = append(surfaces, info.Surface)
				}
			}
			sort.Strings(surfaces)
			record.Clients = &others
			record.ClientSurfaces = surfaces
		}
	} else {
		var mismatch *VersionMismatchError
		if errors.As(dialErr, &mismatch) {
			record.State = SessionIncompatible
		}
	}
	if !locked && dialErr != nil && record.State == SessionUnreachable {
		_ = r.cleanupGeneration(metadata)
		if includeStale {
			record.State = SessionStale
			return record, true
		}
		return SessionRecord{}, false
	}
	return record, true
}

// Resolve accepts an exact NAME, a full ID, or a unique ID prefix.
func (r *Registry) Resolve(ctx context.Context, reference, clientVersion string) (SessionRecord, error) {
	records, err := r.List(ctx, clientVersion)
	if err != nil {
		return SessionRecord{}, err
	}
	return resolveRecord(records, reference)
}

// ResolveForAttach preserves one observation of a stale metadata record while
// cleaning it from disk. Attach-first adapters can therefore refuse owner
// fallback for that launch instead of silently converting stale evidence into
// "not found" and racing an unproven supervisor.
func (r *Registry) ResolveForAttach(ctx context.Context, reference, clientVersion string) (SessionRecord, error) {
	records, err := r.list(ctx, clientVersion, true)
	if err != nil {
		return SessionRecord{}, err
	}
	return resolveRecord(records, reference)
}

func resolveRecord(records []SessionRecord, reference string) (SessionRecord, error) {
	for _, record := range records {
		if record.Name == reference || record.ID == reference {
			return record, nil
		}
	}
	matches := make([]SessionRecord, 0)
	for _, record := range records {
		if strings.HasPrefix(record.ID, reference) {
			matches = append(matches, record)
		}
	}
	if len(matches) == 1 {
		return matches[0], nil
	}
	if len(matches) == 0 {
		return SessionRecord{}, &SessionNotFoundError{Reference: reference}
	}
	names := make([]string, len(matches))
	for i, match := range matches {
		names[i] = match.ID[:8] + " (" + match.Name + ")"
	}
	return SessionRecord{}, &AmbiguousSessionError{Reference: reference, Matches: names}
}

// ForceDownPreview validates the recovery evidence and lists the owned
// processes that a forced stop would signal. ForceDown validates again.
func (r *Registry) ForceDownPreview(record SessionRecord) ([]string, error) {
	metadata, ownership, err := r.forceEvidence(record)
	if err != nil {
		return nil, err
	}
	names := make([]string, 0, len(ownership.Processes))
	for _, process := range ownership.Processes {
		if err := validateOwnedProcess(process, metadata.PID); err != nil {
			return nil, err
		}
		names = append(names, process.Service)
	}
	sort.Strings(names)
	return names, nil
}

// ForceDown performs the recovery-only shutdown path for a session whose RPC
// endpoint cannot be reached. Every signal target is proven again immediately
// before use; a PID, metadata file, or ownership snapshot alone is never
// accepted as evidence of ownership.
func (r *Registry) ForceDown(ctx context.Context, record SessionRecord) error {
	metadata, ownership, err := r.forceEvidence(record)
	if err != nil {
		return err
	}
	for _, process := range ownership.Processes {
		if err := validateOwnedProcess(process, metadata.PID); err != nil {
			return err
		}
	}
	for _, process := range ownership.Processes {
		if err := signalOwnedGroup(process, true); err != nil && !processGone(err) {
			return err
		}
	}
	if err := signalSupervisor(metadata, true); err != nil && !processGone(err) {
		return err
	}
	if r.waitUnlocked(ctx, metadata.Name, 3*time.Second) {
		return r.cleanupGeneration(metadata)
	}

	// Only identities that still match the immutable evidence may be forcibly stopped. An identity mismatch is a hard refusal, never a reason to widen
	// or substitute the target set.
	for _, process := range ownership.Processes {
		if err := validateOwnedProcess(process, metadata.PID); err != nil {
			if processGone(err) {
				continue
			}
			return err
		}
		if err := signalOwnedGroup(process, false); err != nil && !processGone(err) {
			return err
		}
	}
	if err := signalSupervisor(metadata, false); err != nil && !processGone(err) {
		return err
	}
	if !r.waitUnlocked(ctx, metadata.Name, 3*time.Second) {
		return &ForceDownError{Reason: "runtime lock was not released after validated signals"}
	}
	return r.cleanupGeneration(metadata)
}

func (r *Registry) forceEvidence(record SessionRecord) (SessionMetadata, OwnershipSnapshot, error) {
	locked, err := r.isLocked(record.Name)
	if err != nil {
		return SessionMetadata{}, OwnershipSnapshot{}, err
	}
	if !locked {
		return SessionMetadata{}, OwnershipSnapshot{}, &ForceDownError{Reason: "session lock is not held"}
	}
	data, err := os.ReadFile(r.metadataPath(record.Name))
	if err != nil {
		return SessionMetadata{}, OwnershipSnapshot{}, &ForceDownError{Reason: "immutable metadata is unavailable"}
	}
	var metadata SessionMetadata
	if err := json.Unmarshal(data, &metadata); err != nil || metadata.MetadataVersion != metadataVersion || metadata.Name != record.Name || metadata.ID != record.ID {
		return SessionMetadata{}, OwnershipSnapshot{}, &ForceDownError{Reason: "immutable metadata does not match the selected lock generation"}
	}
	if err := validateSupervisor(metadata); err != nil {
		return SessionMetadata{}, OwnershipSnapshot{}, err
	}
	data, err = os.ReadFile(r.ownershipPath(record.Name))
	if err != nil {
		return SessionMetadata{}, OwnershipSnapshot{}, &ForceDownError{Reason: "ownership snapshot is unavailable"}
	}
	var ownership OwnershipSnapshot
	if err := json.Unmarshal(data, &ownership); err != nil || ownership.Version != 1 || ownership.SessionID != metadata.ID {
		return SessionMetadata{}, OwnershipSnapshot{}, &ForceDownError{Reason: "ownership snapshot does not match the selected session"}
	}
	return metadata, ownership, nil
}

func validateSupervisor(metadata SessionMetadata) error {
	_, fingerprint, err := processIdentity(metadata.PID)
	if err != nil {
		return err
	}
	started, err := processStartedAt(metadata.PID)
	if err != nil {
		return err
	}
	if metadata.ProcessFingerprint == "" || fingerprint != metadata.ProcessFingerprint || !started.Equal(metadata.ProcessStarted) {
		return &ForceDownError{Reason: "runtime process birth identity does not match metadata"}
	}
	return nil
}

func validateOwnedProcess(process OwnedProcess, supervisorPID int) error {
	pgid, fingerprint, err := processIdentity(process.PID)
	if err != nil {
		return err
	}
	if process.PID <= 1 || process.PGID <= 1 || process.PGID != process.PID || pgid != process.PGID || fingerprint != process.Fingerprint {
		return &ForceDownError{Reason: fmt.Sprintf("service %q process identity does not match ownership evidence", process.Service)}
	}
	pid := process.PID
	for depth := 0; depth < 256 && pid > 1; depth++ {
		parent, err := processParent(pid)
		if err != nil {
			return err
		}
		if parent == supervisorPID {
			return nil
		}
		if parent <= 1 || parent == pid {
			break
		}
		pid = parent
	}
	return &ForceDownError{Reason: fmt.Sprintf("service %q is outside the runtime process ancestry", process.Service)}
}

func (r *Registry) waitUnlocked(ctx context.Context, name string, timeout time.Duration) bool {
	deadline := time.Now().Add(timeout)
	for {
		locked, err := r.isLocked(name)
		if err == nil && !locked {
			return true
		}
		if time.Now().After(deadline) {
			return false
		}
		select {
		case <-ctx.Done():
			return false
		case <-time.After(25 * time.Millisecond):
		}
	}
}

// cleanupGeneration holds the stable lock while checking the descriptor and
// deleting state. An older observation must never erase a newer registration.
func (r *Registry) cleanupGeneration(expected SessionMetadata) error {
	path := r.lockPath(expected.Name)
	file, err := openLockFile(path, true)
	if err != nil {
		return err
	}
	defer func() { _ = file.Close() }()
	locked, err := tryLockFile(file)
	if err != nil {
		return err
	}
	if !locked {
		return &SessionConflictError{Name: expected.Name}
	}
	defer func() { _ = unlockFile(file) }()
	matched, err := sameOpenFile(file, path)
	if err != nil {
		return err
	}
	if !matched {
		return &ForceDownError{Reason: "session lock changed before cleanup"}
	}
	metadataPath := r.metadataPath(expected.Name)
	data, err := os.ReadFile(metadataPath)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	var current SessionMetadata
	if json.Unmarshal(data, &current) != nil || current.Name != expected.Name || current.ID != expected.ID {
		return &ForceDownError{Reason: "session generation changed before cleanup"}
	}
	cleanupEndpoint(current.Socket)
	metadataErr := os.Remove(metadataPath)
	ownershipErr := os.Remove(r.ownershipPath(expected.Name))
	if errors.Is(ownershipErr, os.ErrNotExist) {
		ownershipErr = nil
	}
	return errors.Join(metadataErr, ownershipErr, file.Truncate(0))
}

func (r *Registry) isLocked(name string) (bool, error) {
	path := r.lockPath(name)
	for attempts := 0; attempts < 8; attempts++ {
		file, err := openLockFile(path, false)
		if errors.Is(err, os.ErrNotExist) {
			return false, nil
		}
		if err != nil {
			return false, err
		}
		locked, err := tryLockFile(file)
		if err != nil {
			_ = file.Close()
			return false, err
		}
		if !locked {
			matched, statErr := sameOpenFile(file, path)
			_ = file.Close()
			if statErr == nil && matched {
				return true, nil
			}
			continue
		}
		matched, statErr := sameOpenFile(file, path)
		_ = unlockFile(file)
		_ = file.Close()
		if statErr == nil && matched {
			return false, nil
		}
	}
	return false, fmt.Errorf("runtime lock %q kept changing", name)
}

func (r *Registry) lockPath(name string) string     { return filepath.Join(r.root, name+".lock") }
func (r *Registry) metadataPath(name string) string { return filepath.Join(r.root, name+".json") }
func (r *Registry) ownershipPath(name string) string {
	return filepath.Join(r.root, name+".ownership.json")
}
