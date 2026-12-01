package runtime

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"sort"
	"sync"
	"time"
	"unicode"

	"github.com/kranz-org/kranz/internal/app"
	"github.com/kranz-org/kranz/internal/config"
	"github.com/kranz-org/kranz/internal/resource"
	"github.com/kranz-org/kranz/internal/service"
)

// Supervisor hosts one app.API implementation (always a *app.Local today)
// and answers requests from Client connections over a Unix socket. It is the
// runtime's supervisor host: the README's "Runtime supervisor является
// единственным владельцем process-supervised сервисов" — Supervisor does not
// duplicate that ownership, it just exposes the one Local instance it wraps
// to more than one process.
type Supervisor struct {
	local             *app.Local
	resources         *resourceMonitor
	resourceName      string
	resourceStartedAt time.Time
	resourceDone      chan struct{}

	listener   *net.UnixListener
	socketPath string

	connMu  sync.Mutex
	conns   map[*net.UnixConn]struct{}
	closing bool

	// connected records who is attached, not just how many. A runtime is
	// shared by a TUI, CLI invocations, and any number of agents, and after
	// v0.11.0 an MCP process has no registry entry of its own to be seen in.
	clientMu    sync.Mutex
	connected   map[uint64]ClientInfo
	nextClientN uint64

	connWG sync.WaitGroup

	closeOnce               sync.Once
	closeErr                error
	closed                  chan struct{}
	shutdownOnce            sync.Once
	shutdownRequested       chan struct{}
	shutdownMu              sync.Mutex
	stagedShutdown          *stagedShutdown
	legacyShutdownStarted   bool
	applicationShutdownOnce sync.Once
	applicationShutdownErr  error
}

// NewSupervisor wraps local. local must not be driven by any other caller
// once Serve starts — Supervisor becomes its sole owner, matching how
// service.Manager already requires a single owner for process-supervised
// services.
func NewSupervisor(local *app.Local, session ...*SessionHandle) *Supervisor {
	var storage *resourceStorage
	name := local.Config().RuntimeName()
	startedAt := time.Now().UTC()
	if len(session) > 0 && session[0] != nil {
		meta := session[0].Metadata()
		name, storage = meta.Name, runtimeResourceStorage(meta)
		if !meta.StartedAt.IsZero() {
			startedAt = meta.StartedAt
		}
	}
	return &Supervisor{
		resources:         newResourceMonitor(storage),
		resourceName:      name,
		resourceStartedAt: startedAt,
		local:             local,
		conns:             make(map[*net.UnixConn]struct{}),
		connected:         make(map[uint64]ClientInfo),
		closed:            make(chan struct{}),
		shutdownRequested: make(chan struct{}),
	}
}

// ShutdownRequested closes when the application has shut down and the
// process owner can tear down the listener and registry entry.
func (s *Supervisor) ShutdownRequested() <-chan struct{} { return s.shutdownRequested }

// Listen binds socketPath and accepts
// connections until Close is called or the listener otherwise fails. It
// blocks; callers run it in its own goroutine, after Listen has bound the
// socket synchronously. Splitting bind from accept this way means the
// listener field is only ever written before any goroutine could concurrently
// read it from Close — a Serve that bound the socket itself, in the goroutine
// Close might already be racing against, could not make that guarantee.
func (s *Supervisor) Listen(socketPath string) error {
	listener, err := listenUnix(socketPath)
	if err != nil {
		return err
	}
	s.listener = listener
	s.socketPath = socketPath
	s.resourceDone = make(chan struct{})
	go s.resources.run(s.local, s.closed, s.resourceDone)
	return nil
}

// Serve accepts connections until Close is called or the listener otherwise
// fails. It blocks; callers run it in its own goroutine, after a successful
// Listen.
func (s *Supervisor) Serve() error {
	if s.listener == nil {
		return errors.New("runtime: Serve called before Listen")
	}
	for {
		conn, err := s.listener.AcceptUnix()
		if err != nil {
			select {
			case <-s.closed:
				s.connWG.Wait()
				return nil
			default:
				return fmt.Errorf("accept connection: %w", err)
			}
		}
		s.connMu.Lock()
		if s.closing {
			s.connMu.Unlock()
			_ = conn.Close()
			continue
		}
		s.conns[conn] = struct{}{}
		s.connWG.Add(1)
		s.connMu.Unlock()
		go func() {
			defer func() {
				s.connMu.Lock()
				delete(s.conns, conn)
				s.connMu.Unlock()
				s.connWG.Done()
			}()
			s.handleConn(conn)
		}()
	}
}

// Close stops accepting connections and closes
// the listener. It does not shut down the wrapped Local — a client's
// "shutdown" request does that explicitly, so a Supervisor going away is
// distinguishable from a runtime being torn down.
func (s *Supervisor) Close() error {
	s.closeOnce.Do(func() {
		close(s.closed)
		s.connMu.Lock()
		s.closing = true
		connections := make([]*net.UnixConn, 0, len(s.conns))
		for conn := range s.conns {
			connections = append(connections, conn)
		}
		s.connMu.Unlock()
		if s.listener != nil {
			s.closeErr = s.listener.Close()
		}
		for _, conn := range connections {
			_ = conn.Close()
		}
	})
	s.connWG.Wait()
	if s.resourceDone != nil {
		<-s.resourceDone
	}
	return s.closeErr
}

func (s *Supervisor) handleConn(conn *net.UnixConn) {
	defer func() { _ = conn.Close() }()
	if err := verifyPeerUser(conn); err != nil {
		return
	}

	c := newCodec(conn)
	provenance, info, ok := s.handshake(c)
	if !ok {
		return
	}

	token := s.registerClient(info)
	defer s.unregisterClient(token)

	pendingMu := sync.Mutex{}
	pending := make(map[uint64]context.CancelFunc)
	leases := newConnectionLeases()
	var wg sync.WaitGroup
	shutdown := &shutdownSession{disconnected: make(chan struct{})}

	for {
		msg, err := c.receive()
		if err != nil {
			break
		}
		switch msg.Type {
		case messageCancel:
			pendingMu.Lock()
			if cancel, ok := pending[msg.ID]; ok {
				cancel()
			}
			pendingMu.Unlock()
		case messageRequest:
			base := service.WithRunProvenance(context.Background(), provenance)
			ctx, cancel := context.WithCancel(base)
			pendingMu.Lock()
			pending[msg.ID] = cancel
			pendingMu.Unlock()
			wg.Add(1)
			go func(msg envelope) {
				defer wg.Done()
				defer func() {
					pendingMu.Lock()
					delete(pending, msg.ID)
					pendingMu.Unlock()
					cancel()
				}()
				s.dispatch(ctx, c, msg, leases, shutdown)
			}(msg)
		default:
			// A response or an unrecognized type from a client is not
			// something the server ever expects; ignore it rather than
			// tearing down the connection over a stray message.
		}
	}
	close(shutdown.disconnected)
	pendingMu.Lock()
	for _, cancel := range pending {
		cancel()
	}
	pendingMu.Unlock()
	wg.Wait()
	leases.releaseAll(s.local)
}

// connectionLeases ties an out-of-process interactive reservation to the
// client connection that acquired it. A disconnected client cannot complete
// the lease, so teardown records a failed result and frees the action owner for
// another client instead of leaving it busy until the supervisor exits.
type connectionLeases struct {
	mu      sync.Mutex
	byToken map[string]config.ActionID
}

func newConnectionLeases() *connectionLeases {
	return &connectionLeases{byToken: make(map[string]config.ActionID)}
}

func (l *connectionLeases) add(id config.ActionID, token string) {
	l.mu.Lock()
	l.byToken[token] = id
	l.mu.Unlock()
}

func (l *connectionLeases) remove(token string) {
	l.mu.Lock()
	delete(l.byToken, token)
	l.mu.Unlock()
}

func (l *connectionLeases) owns(id config.ActionID, token string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	ownedID, ok := l.byToken[token]
	return ok && ownedID == id
}

func (l *connectionLeases) releaseAll(local *app.Local) {
	l.mu.Lock()
	leases := l.byToken
	l.byToken = make(map[string]config.ActionID)
	l.mu.Unlock()
	for token, id := range leases {
		_, _ = local.CompleteInteractiveAction(
			id, token, errors.New("interactive action client disconnected"), -1, 0,
		)
	}
}

// handshake answers the client's hello request. It is the one request the
// server decodes before any method dispatch table applies, matching the
// README's requirement that hello, inspect, and down stay readable across
// protocol versions.
// registerClient records one connection for the lifetime of its handler.
func (s *Supervisor) registerClient(info ClientInfo) uint64 {
	s.clientMu.Lock()
	defer s.clientMu.Unlock()
	s.nextClientN++
	token := s.nextClientN
	s.connected[token] = info
	return token
}

func (s *Supervisor) unregisterClient(token uint64) {
	s.clientMu.Lock()
	delete(s.connected, token)
	s.clientMu.Unlock()
}

// ConnectedClients lists the connections this runtime is serving, oldest
// first.
func (s *Supervisor) ConnectedClients() []ClientInfo {
	s.clientMu.Lock()
	tokens := make([]uint64, 0, len(s.connected))
	for token := range s.connected {
		tokens = append(tokens, token)
	}
	sort.Slice(tokens, func(i, j int) bool { return tokens[i] < tokens[j] })
	clients := make([]ClientInfo, 0, len(tokens))
	for _, token := range tokens {
		clients = append(clients, s.connected[token])
	}
	s.clientMu.Unlock()
	return clients
}

func (s *Supervisor) handshake(c *codec) (service.RunProvenance, ClientInfo, bool) {
	msg, err := c.receive()
	if err != nil || msg.Type != messageRequest || msg.Method != methodHello {
		return service.RunProvenance{}, ClientInfo{}, false
	}
	var req helloRequest
	if err := json.Unmarshal(msg.Body, &req); err != nil {
		return service.RunProvenance{}, ClientInfo{}, false
	}
	if req.ProtocolMin > protocolVersion || req.ProtocolMax < protocolVersion {
		payload := errorPayload{
			Kind: errorVersionMismatch,
			Message: fmt.Sprintf(
				"Kranz: session speaks protocol %d, this client (%s) speaks %d. Upgrade kranz, or stop the session with the matching binary.",
				protocolVersion, req.ClientVersion, req.ProtocolMax,
			),
			ServerProtocol: protocolVersion,
			ServerVersion:  kranzVersion(),
		}
		body, _ := json.Marshal(payload)
		_ = c.send(envelope{Type: messageError, ID: msg.ID, Body: body})
		return service.RunProvenance{}, ClientInfo{}, false
	}
	resp := helloResponse{
		ProtocolMin: protocolVersion, ProtocolMax: protocolVersion,
		ServerVersion: kranzVersion(), AgreedProtocol: protocolVersion, ResourceUsage: true,
	}
	body, err := json.Marshal(resp)
	if err != nil {
		return service.RunProvenance{}, ClientInfo{}, false
	}
	if c.send(envelope{Type: messageResponse, ID: msg.ID, Body: body}) != nil {
		return service.RunProvenance{}, ClientInfo{}, false
	}
	surface := sanitizeClientIdentityText(req.Surface, 32)
	if surface == "" {
		surface = "unknown"
	}
	label := sanitizeClientIdentityText(req.ClientLabel, 80)
	info := ClientInfo{Surface: surface, Label: label, PID: req.ClientPID, Version: req.ClientVersion, ConnectedAt: time.Now()}
	return service.RunProvenance{Surface: surface, ClientLabel: label}, info, true
}

// sanitizeClientIdentityText keeps untrusted handshake metadata safe for TUI
// rows, logs, and CLI tables. Control and formatting code points cannot reach
// a terminal, and a peer cannot grow a row without bound.
func sanitizeClientIdentityText(value string, maxRunes int) string {
	clean := make([]rune, 0, min(len([]rune(value)), maxRunes))
	for _, char := range value {
		if unicode.IsControl(char) || unicode.In(char, unicode.Cf, unicode.Zl, unicode.Zp) {
			continue
		}
		clean = append(clean, char)
		if len(clean) == maxRunes {
			break
		}
	}
	return string(clean)
}

func (s *Supervisor) dispatch(ctx context.Context, c *codec, msg envelope, leases *connectionLeases, shutdown *shutdownSession) {
	var result any
	var err error
	var afterResponse func()
	switch msg.Method {
	case methodClients:
		result = clientsResponse{Clients: s.ConnectedClients()}
	case methodResourceUsage:
		var options resource.Options
		if err = json.Unmarshal(msg.Body, &options); err == nil {
			result, err = s.resourceResponse(options)
		}
	case methodShutdown:
		if err = decodeShutdownRequest(msg.Body); err == nil {
			err = s.shutdownApplication()
		}
		result = emptyResponse{}
		afterResponse = s.requestRuntimeShutdown
	case methodStartShutdown:
		if err = decodeShutdownRequest(msg.Body); err == nil {
			err = s.startShutdown(shutdown)
		}
		result = emptyResponse{}
	case methodShutdownProgress:
		if err = decodeShutdownRequest(msg.Body); err == nil {
			result, afterResponse, err = s.shutdownProgress(shutdown)
		}
	case methodAbortShutdown:
		if err = decodeShutdownRequest(msg.Body); err == nil {
			err = s.abortShutdown(shutdown)
		}
		result = emptyResponse{}
	default:
		entry, ok := handlers[msg.Method]
		if !ok {
			err = fmt.Errorf("unknown method %q", msg.Method)
		} else if err = validateInteractiveLease(msg, leases); err == nil {
			result, err = entry(ctx, s.local, msg.Body)
		}
	}
	if err != nil {
		payload := encodeError(err)
		var execution *app.OperationExecutionError
		if errors.As(err, &execution) {
			payload.OperationResult = &execution.Result
		}
		body, marshalErr := json.Marshal(payload)
		if marshalErr != nil {
			body, _ = json.Marshal(errorPayload{Kind: errorGeneric, Message: err.Error()})
		}
		_ = c.send(envelope{Type: messageError, ID: msg.ID, Body: body})
		return
	}
	if err := trackInteractiveLease(msg, result, leases); err != nil {
		body, _ := json.Marshal(errorPayload{Kind: errorGeneric, Message: err.Error()})
		_ = c.send(envelope{Type: messageError, ID: msg.ID, Body: body})
		return
	}
	body, err := json.Marshal(result)
	if err != nil {
		body, _ = json.Marshal(errorPayload{Kind: errorGeneric, Message: fmt.Sprintf("marshal response: %v", err)})
		_ = c.send(envelope{Type: messageError, ID: msg.ID, Body: body})
		return
	}
	if err := c.send(envelope{Type: messageResponse, ID: msg.ID, Body: body}); err == nil && afterResponse != nil {
		afterResponse()
	}
}

func validateInteractiveLease(msg envelope, leases *connectionLeases) error {
	if msg.Method != methodCompleteInteractiveAction {
		return nil
	}
	var req completeInteractiveActionRequest
	if err := json.Unmarshal(msg.Body, &req); err != nil {
		return fmt.Errorf("validate interactive lease: %w", err)
	}
	if !leases.owns(req.ID, req.Lease) {
		return errors.New("interactive lease is not owned by this client")
	}
	return nil
}

func trackInteractiveLease(msg envelope, result any, leases *connectionLeases) error {
	switch msg.Method {
	case methodAcquireInteractiveAction, methodAcquireInteractivePlan:
		var id config.ActionID
		if msg.Method == methodAcquireInteractiveAction {
			var req actionIDRequest
			if err := json.Unmarshal(msg.Body, &req); err != nil {
				return fmt.Errorf("track acquired interactive action: %w", err)
			}
			id = req.ID
		} else {
			var req executePlanRequest
			if err := json.Unmarshal(msg.Body, &req); err != nil {
				return fmt.Errorf("track acquired interactive plan: %w", err)
			}
			id = req.Request.Action
		}
		var lease string
		switch response := result.(type) {
		case acquireInteractiveActionResponse:
			lease = response.Lease
		case acquireInteractivePlanResponse:
			lease = response.Lease
		}
		if lease == "" {
			return errors.New("track acquired interactive action: invalid response")
		}
		leases.add(id, lease)
	case methodCompleteInteractiveAction:
		var req completeInteractiveActionRequest
		if err := json.Unmarshal(msg.Body, &req); err != nil {
			return fmt.Errorf("track completed interactive action: %w", err)
		}
		leases.remove(req.Lease)
	}
	return nil
}

// kranzVersion reports the build version a Supervisor advertises during
// handshake. Streams 3+ wire this to the same version main.go already
// injects with -ldflags; for now, "dev" is enough to exercise the field.
var kranzVersion = func() string { return "dev" }
