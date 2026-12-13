package runtime

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"sync"
	"sync/atomic"
	"time"

	"github.com/kranz-org/kranz/internal/app"
	"github.com/kranz-org/kranz/internal/config"
	"github.com/kranz-org/kranz/internal/port"
)

// cancelGrace bounds how long a canceled call waits for the server's actual
// response before giving up on it. The server always answers a canceled
// request (with a response or a "context canceled" error) once its handler
// goroutine returns; this is a backstop against a wedged connection, not the
// expected path.
const cancelGrace = 5 * time.Second

const requestWriteTimeout = 5 * time.Second

// Client implements app.API by encoding each call as a request over one
// persistent connection to a Supervisor and decoding the response. A
// delivery surface cannot tell a Client from a Local except by how it was
// constructed — that is the whole point of routing every call through
// app.API instead of a concrete type.
type Client struct {
	resourceUsageSupported bool
	conn                   net.Conn
	c                      *codec

	idSeq atomic.Uint64

	pendingMu sync.Mutex
	pending   map[uint64]chan envelope

	// inFlight counts requests currently between send and reply on this
	// connection. CloseAfterIdle waits on it so retiring a client a TUI has
	// switched away from never aborts an operation the supervisor already
	// accepted (PRD: a switch must not cancel supervisor-owned work).
	inFlight sync.WaitGroup

	readErr   atomic.Value // error
	closeOnce sync.Once
	closeErr  error
	done      chan struct{}
	doneOnce  sync.Once
}

type ClientIdentity struct {
	Surface string
	Label   string
}

// Dial connects to a Supervisor listening on socketPath and performs the
// hello handshake. clientVersion is advertised to the server for its own
// diagnostics; it does not affect protocol negotiation in this stream, since
// client and server are always built from the same binary.
func Dial(socketPath, clientVersion string) (*Client, error) {
	return DialWithIdentity(socketPath, clientVersion, ClientIdentity{Surface: "cli", Label: "Kranz CLI"})
}

func DialWithIdentity(socketPath, clientVersion string, identity ClientIdentity) (*Client, error) {
	return DialContextWithIdentity(context.Background(), socketPath, clientVersion, identity)
}

// DialContext bounds both connection establishment and the hello handshake.
func DialContext(ctx context.Context, socketPath, clientVersion string) (*Client, error) {
	return DialContextWithIdentity(ctx, socketPath, clientVersion, ClientIdentity{Surface: "cli", Label: "Kranz CLI"})
}

func DialContextWithIdentity(ctx context.Context, socketPath, clientVersion string, identity ClientIdentity) (*Client, error) {
	return dialContextWithProtocolRange(ctx, socketPath, clientVersion, identity, protocolVersion, protocolVersion)
}

// DialContextForShutdown negotiates only the protocol range whose shutdown
// and shutdown-plan RPCs retain the same wire contract. It must not be used for
// normal attachment or service operations.
func DialContextForShutdown(ctx context.Context, socketPath, clientVersion string) (*Client, error) {
	return dialContextWithProtocolRange(ctx, socketPath, clientVersion,
		ClientIdentity{Surface: "cli", Label: "Kranz CLI"}, 1, protocolVersion)
}

func dialContextWithProtocolRange(ctx context.Context, socketPath, clientVersion string, identity ClientIdentity, protocolMin, protocolMax int) (*Client, error) {
	conn, err := dialEndpoint(ctx, socketPath)
	if err != nil {
		return nil, fmt.Errorf("dial %s: %w", socketPath, err)
	}
	client := &Client{
		conn:    conn,
		c:       newCodec(conn),
		pending: make(map[uint64]chan envelope),
		done:    make(chan struct{}),
	}
	deadline, hasDeadline := ctx.Deadline()
	if !hasDeadline {
		deadline = time.Now().Add(time.Second)
	}
	if err := conn.SetDeadline(deadline); err != nil {
		_ = conn.Close()
		return nil, err
	}

	helloBody, err := json.Marshal(helloRequest{ProtocolMin: protocolMin, ProtocolMax: protocolMax,
		ClientVersion: clientVersion, Surface: identity.Surface, ClientLabel: identity.Label, ClientPID: os.Getpid()})
	if err != nil {
		_ = conn.Close()
		return nil, err
	}
	if err := client.c.send(envelope{Type: messageRequest, ID: 0, Method: methodHello, Body: helloBody}); err != nil {
		_ = conn.Close()
		return nil, fmt.Errorf("send hello: %w", err)
	}
	reply, err := client.c.receive()
	if err != nil {
		_ = conn.Close()
		return nil, fmt.Errorf("receive hello response: %w", err)
	}
	if reply.Type == messageError {
		var payload errorPayload
		_ = json.Unmarshal(reply.Body, &payload)
		_ = conn.Close()
		return nil, decodeError(payload)
	}
	if reply.Type != messageResponse {
		_ = conn.Close()
		return nil, fmt.Errorf("unexpected hello response type %q", reply.Type)
	}
	var hello helloResponse
	if err := json.Unmarshal(reply.Body, &hello); err != nil {
		_ = conn.Close()
		return nil, fmt.Errorf("decode hello response: %w", err)
	}
	if hello.ProtocolMin > hello.AgreedProtocol || hello.ProtocolMax < hello.AgreedProtocol || hello.AgreedProtocol < protocolMin || hello.AgreedProtocol > protocolMax {
		_ = conn.Close()
		return nil, &VersionMismatchError{
			Message: fmt.Sprintf(
				"Kranz: session speaks protocol %d, this client (%s) speaks %d. Upgrade kranz, or stop the session with the matching binary.",
				hello.AgreedProtocol, clientVersion, protocolVersion,
			),
			ServerProtocol: hello.AgreedProtocol,
			ServerVersion:  hello.ServerVersion,
		}
	}
	client.c.version = hello.AgreedProtocol
	client.resourceUsageSupported = hello.ResourceUsage
	if err := conn.SetDeadline(time.Time{}); err != nil {
		_ = conn.Close()
		return nil, err
	}

	go client.readLoop()
	return client, nil
}

// Close closes the underlying connection. In-flight calls fail with the
// connection error once the read loop observes the close.
func (c *Client) Close() error {
	c.closeOnce.Do(func() {
		c.closeErr = c.conn.Close()
		if errors.Is(c.closeErr, net.ErrClosed) {
			c.closeErr = nil
		}
	})
	c.doneOnce.Do(func() { close(c.done) })
	return c.closeErr
}

func (c *Client) Done() <-chan struct{} { return c.done }

// Retain reserves this connection for work that has been scheduled by a
// caller but may not have entered roundTrip yet. The returned release must be
// called exactly once. Runtime switching uses this boundary before handing a
// command to Bubble Tea, so CloseAfterIdle cannot observe a transient zero and
// close the old socket before that command's goroutine starts.
func (c *Client) Retain() func() {
	c.inFlight.Add(1)
	var once sync.Once
	return func() { once.Do(c.inFlight.Done) }
}

// CloseAfterIdle closes the connection once every retained or in-flight
// request on it has returned, or after timeout, whichever comes first. A
// non-positive timeout waits without a deadline. It
// does not wait for or cancel anything itself — the goroutine that issued
// each in-flight call is already waiting on its own result independent of
// this client's lifetime — it only defers the socket teardown so a reply
// already accepted by the supervisor is never lost to a closed connection.
// The timeout is a backstop against a wedged call, not the expected path.
func (c *Client) CloseAfterIdle(timeout time.Duration) {
	idle := make(chan struct{})
	go func() {
		c.inFlight.Wait()
		close(idle)
	}()
	go func() {
		if timeout > 0 {
			select {
			case <-idle:
			case <-time.After(timeout):
			}
		} else {
			<-idle
		}
		_ = c.Close()
	}()
}

func (c *Client) readLoop() {
	defer c.doneOnce.Do(func() { close(c.done) })
	for {
		msg, err := c.c.receive()
		if err != nil {
			c.readErr.Store(err)
			c.failAllPending(err)
			return
		}
		c.pendingMu.Lock()
		ch, ok := c.pending[msg.ID]
		c.pendingMu.Unlock()
		if ok {
			ch <- msg
		}
	}
}

func (c *Client) failAllPending(err error) {
	c.pendingMu.Lock()
	defer c.pendingMu.Unlock()
	body, _ := json.Marshal(errorPayload{Kind: errorGeneric, Message: fmt.Sprintf("connection lost: %v", err)})
	for id, ch := range c.pending {
		select {
		case ch <- envelope{Type: messageError, ID: id, Body: body}:
		default:
			// A reply already delivered to this call takes precedence.
		}
	}
}

// roundTrip sends one request and returns its response body, or the
// reconstructed error if the server answered with one.
func (c *Client) roundTrip(ctx context.Context, method string, reqBody []byte) (json.RawMessage, error) {
	c.inFlight.Add(1)
	defer c.inFlight.Done()
	id := c.idSeq.Add(1)
	replyCh := make(chan envelope, 1)
	c.pendingMu.Lock()
	c.pending[id] = replyCh
	c.pendingMu.Unlock()
	defer func() {
		c.pendingMu.Lock()
		delete(c.pending, id)
		c.pendingMu.Unlock()
	}()

	writeCtx, stopWrite := context.WithTimeout(ctx, requestWriteTimeout)
	err := c.c.sendContext(writeCtx, envelope{Type: messageRequest, ID: id, Method: method, Body: reqBody})
	stopWrite()
	if err != nil {
		return nil, fmt.Errorf("send %s: %w", method, err)
	}

	select {
	case reply := <-replyCh:
		return decodeReply(reply)
	case <-c.done:
		// A call may be registered after readLoop has failed all pending calls.
		// It must observe the closed connection even if it missed that sweep.
		select {
		case reply := <-replyCh:
			return decodeReply(reply)
		default:
		}
		return nil, fmt.Errorf("connection lost: %w", net.ErrClosed)
	case <-ctx.Done():
		grace, stop := context.WithTimeout(context.Background(), cancelGrace)
		defer stop()
		_ = c.c.sendContext(grace, envelope{Type: messageCancel, ID: id})
		if method == methodQueryLogs {
			// This read has no side effects to reconcile. Older supervisors can
			// lose an oversized response, including the cancellation reply.
			return nil, ctx.Err()
		}
		select {
		case reply := <-replyCh:
			return decodeReply(reply)
		case <-c.done:
			return nil, fmt.Errorf("connection lost: %w", net.ErrClosed)
		case <-grace.Done():
			return nil, ctx.Err()
		}
	}
}

func decodeReply(reply envelope) (json.RawMessage, error) {
	if reply.Type == messageError {
		var payload errorPayload
		if err := json.Unmarshal(reply.Body, &payload); err != nil {
			return nil, fmt.Errorf("decode error response: %w", err)
		}
		return nil, decodeError(payload)
	}
	return reply.Body, nil
}

func call[Req any, Resp any](c *Client, ctx context.Context, method string, req Req) (Resp, error) {
	var zero Resp
	body, err := json.Marshal(req)
	if err != nil {
		return zero, fmt.Errorf("encode %s request: %w", method, err)
	}
	respBody, err := c.roundTrip(ctx, method, body)
	if err != nil {
		return zero, err
	}
	var resp Resp
	if len(respBody) > 0 {
		if err := json.Unmarshal(respBody, &resp); err != nil {
			return zero, fmt.Errorf("decode %s response: %w", method, err)
		}
	}
	return resp, nil
}

// The methods below implement app.API. Each just shapes a request, calls
// call, and unwraps the response — the RPC mechanics live once in
// roundTrip/call above, matching handlers.go's server-side symmetry.

func (c *Client) Project() app.ProjectSnapshot {
	resp, _ := call[emptyRequest, app.ProjectSnapshot](c, context.Background(), methodProject, emptyRequest{})
	return resp
}

// ProjectComposition asks the runtime for the request behind the snapshot.
// The request is not part of Project's JSON because it names absolute paths.
func (c *Client) ProjectComposition() *app.CompositionRequest {
	resp, _ := call[emptyRequest, compositionResponse](c, context.Background(), methodProjectComposition, emptyRequest{})
	request := app.CompositionRequest{
		Directory:      resp.Directory,
		Sources:        append([]string(nil), resp.Sources...),
		Overrides:      append([]string(nil), resp.Overrides...),
		FollowSymlinks: resp.FollowSymlinks,
	}
	if !request.Configured() {
		return nil
	}
	return &request
}

func (c *Client) Config() *config.Config {
	resp, _ := call[emptyRequest, *config.Config](c, context.Background(), methodConfig, emptyRequest{})
	return resp
}

func (c *Client) RedactedConfig() (*config.Config, error) {
	return call[emptyRequest, *config.Config](c, context.Background(), methodRedactedConfig, emptyRequest{})
}

func (c *Client) Reload(force bool) (app.ReloadResult, error) {
	return call[reloadRequest, app.ReloadResult](c, context.Background(), methodReload, reloadRequest{Force: force})
}

func (c *Client) ConfigChanged() (bool, error) {
	return call[emptyRequest, bool](c, context.Background(), methodConfigChanged, emptyRequest{})
}

func (c *Client) AcknowledgeExternalWrite() {
	_, _ = call[emptyRequest, emptyResponse](c, context.Background(), methodAcknowledgeExternalWrite, emptyRequest{})
}

// Clients lists the connections the runtime is currently serving.
func (c *Client) Clients() ([]ClientInfo, error) {
	resp, err := call[emptyRequest, clientsResponse](c, context.Background(), methodClients, emptyRequest{})
	if err != nil {
		return nil, err
	}
	return resp.Clients, nil
}

func (c *Client) Services() []*app.ServiceSnapshot {
	resp, _ := call[emptyRequest, servicesResponse](c, context.Background(), methodServices, emptyRequest{})
	return resp.Services
}

func (c *Client) Service(name string) (*app.ServiceSnapshot, bool) {
	resp, err := call[nameRequest, serviceResponse](c, context.Background(), methodService, nameRequest{Name: name})
	if err != nil {
		return nil, false
	}
	return resp.Service, resp.Ok
}

func (c *Client) Tags() []string {
	resp, _ := call[emptyRequest, tagsResponse](c, context.Background(), methodTags, emptyRequest{})
	return resp.Tags
}

func (c *Client) ManagedServiceForPID(pid int) string {
	resp, _ := call[pidRequest, serviceNameResponse](c, context.Background(), methodManagedServiceForPID, pidRequest{PID: pid})
	return resp.Name
}

func (c *Client) StartConfirmationNames(names []string, includeDependencies bool) []string {
	resp, _ := call[startConfirmationNamesRequest, namesResponse](c, context.Background(), methodStartConfirmationNames,
		startConfirmationNamesRequest{Names: names, IncludeDependencies: includeDependencies})
	return resp.Names
}

func (c *Client) RequiresStopConfirmation(names []string) bool {
	resp, _ := call[namesRequest, boolResponse](c, context.Background(), methodRequiresStopConfirmation, namesRequest{Names: names})
	return resp.Value
}

func (c *Client) AffectedServices(name string) []string {
	resp, _ := call[nameRequest, namesResponse](c, context.Background(), methodAffectedServices, nameRequest{Name: name})
	return resp.Names
}

func (c *Client) ShutdownPlan() app.ShutdownPlan {
	plan, _ := c.ShutdownPlanChecked()
	return plan
}

func (c *Client) ShutdownPlanChecked() (app.ShutdownPlan, error) {
	resp, err := call[emptyRequest, shutdownPlanResponse](c, context.Background(), methodShutdownPlan, emptyRequest{})
	return resp.Plan, err
}

func (c *Client) Plan(request app.PlanRequest) (app.OperationPlan, error) {
	return call[app.PlanRequest, app.OperationPlan](c, context.Background(), methodPlan, request)
}

func (c *Client) ExecutePlan(ctx context.Context, request app.PlanRequest, confirmationToken string) (app.OperationResult, error) {
	result, err := call[executePlanRequest, app.OperationResult](c, ctx, methodExecutePlan, executePlanRequest{Request: request, ConfirmationToken: confirmationToken})
	var execution *app.OperationExecutionError
	if errors.As(err, &execution) {
		return execution.Result, execution.Cause
	}
	return result, err
}

func (c *Client) Changes(query app.ChangeQuery) (app.ChangeResult, error) {
	return call[app.ChangeQuery, app.ChangeResult](c, context.Background(), methodChanges, query)
}

func (c *Client) Graph() app.Graph {
	graph, _ := call[emptyRequest, app.Graph](c, context.Background(), methodGraph, emptyRequest{})
	return graph
}

func (c *Client) Preflight() app.PreflightResult {
	result, _ := call[emptyRequest, app.PreflightResult](c, context.Background(), methodPreflight, emptyRequest{})
	return result
}

func (c *Client) Wait(ctx context.Context, request app.WaitRequest) (app.WaitResult, error) {
	return call[app.WaitRequest, app.WaitResult](c, ctx, methodWait, request)
}

func (c *Client) StartServicesContext(ctx context.Context, names []string) error {
	_, err := call[namesRequest, emptyResponse](c, ctx, methodStartServicesContext, namesRequest{Names: names})
	return err
}

func (c *Client) StopServices(names []string) error {
	_, err := call[namesRequest, emptyResponse](c, context.Background(), methodStopServices, namesRequest{Names: names})
	return err
}

func (c *Client) ForceStopServices(names []string) error {
	_, err := call[namesRequest, emptyResponse](c, context.Background(), methodForceStopServices, namesRequest{Names: names})
	return err
}

func (c *Client) ForceStartServices(names []string) error {
	return c.ForceStartServicesContext(context.Background(), names)
}

func (c *Client) ForceStartServicesContext(ctx context.Context, names []string) error {
	_, err := call[namesRequest, emptyResponse](c, ctx, methodForceStartServices, namesRequest{Names: names})
	return err
}

func (c *Client) StopAll() error {
	_, err := call[emptyRequest, emptyResponse](c, context.Background(), methodStopAll, emptyRequest{})
	return err
}

func (c *Client) RestartAll() error {
	_, err := call[emptyRequest, emptyResponse](c, context.Background(), methodRestartAll, emptyRequest{})
	return err
}

func (c *Client) RestartService(name string) error {
	_, err := call[nameRequest, emptyResponse](c, context.Background(), methodRestartService, nameRequest{Name: name})
	return err
}

func (c *Client) RestartServices(names []string) error {
	_, err := call[namesRequest, emptyResponse](c, context.Background(), methodRestartServices, namesRequest{Names: names})
	return err
}

func (c *Client) ForceRestartServices(names []string) error {
	_, err := call[namesRequest, emptyResponse](c, context.Background(), methodForceRestartServices, namesRequest{Names: names})
	return err
}

func (c *Client) HasRunningServices() bool {
	resp, _ := call[emptyRequest, boolResponse](c, context.Background(), methodHasRunningServices, emptyRequest{})
	return resp.Value
}

func (c *Client) ProjectExitRequested() (bool, int) {
	resp, _ := call[emptyRequest, projectExitRequestedResponse](c, context.Background(), methodProjectExitRequested, emptyRequest{})
	return resp.Requested, resp.Code
}

func (c *Client) Shutdown() error {
	_, err := call[emptyRequest, emptyResponse](c, context.Background(), methodShutdown, emptyRequest{})
	return errors.Join(err, c.Close())
}

func (c *Client) StartShutdown() error {
	_, err := call[emptyRequest, emptyResponse](c, context.Background(), methodStartShutdown, emptyRequest{})
	if err != nil && err.Error() == fmt.Sprintf("unknown method %q", methodStartShutdown) {
		return app.ErrShutdownProgressUnsupported
	}
	return err
}

func (c *Client) ShutdownProgress() (app.ShutdownProgress, error) {
	return call[emptyRequest, app.ShutdownProgress](c, context.Background(), methodShutdownProgress, emptyRequest{})
}

func (c *Client) AbortShutdown() error {
	_, err := call[emptyRequest, emptyResponse](c, context.Background(), methodAbortShutdown, emptyRequest{})
	return err
}

func (c *Client) RunAction(ctx context.Context, id config.ActionID) (app.ActionResult, error) {
	return call[actionIDRequest, app.ActionResult](c, ctx, methodRunAction, actionIDRequest{ID: id})
}

func (c *Client) ActionState(id config.ActionID) (app.ActionResult, bool) {
	resp, err := call[actionIDRequest, actionStateResponse](c, context.Background(), methodActionState, actionIDRequest{ID: id})
	if err != nil {
		return app.ActionResult{}, false
	}
	return resp.Result, resp.Ok
}

func (c *Client) ActionStates() []app.ActionResult {
	resp, err := call[emptyRequest, actionStatesResponse](c, context.Background(), methodActionStates, emptyRequest{})
	if err != nil {
		return nil
	}
	return resp.States
}

func (c *Client) ActionResult(id config.ActionID, run int) (app.ActionResult, error) {
	return call[actionResultRequest, app.ActionResult](c, context.Background(), methodActionResult, actionResultRequest{ID: id, Run: run})
}

func (c *Client) CancelAction(id config.ActionID) bool {
	resp, _ := call[actionIDRequest, cancelActionResponse](c, context.Background(), methodCancelAction, actionIDRequest{ID: id})
	return resp.Cancelled
}

func (c *Client) AcquireInteractiveAction(id config.ActionID) (config.Action, string, error) {
	return c.AcquireInteractiveActionContext(context.Background(), id)
}

func (c *Client) AcquireInteractiveActionContext(ctx context.Context, id config.ActionID) (config.Action, string, error) {
	resp, err := call[actionIDRequest, acquireInteractiveActionResponse](c, ctx, methodAcquireInteractiveAction, actionIDRequest{ID: id})
	return resp.Action, resp.Lease, err
}

func (c *Client) AcquireInteractivePlan(ctx context.Context, request app.PlanRequest, token string) (app.OperationPlan, config.Action, string, error) {
	resp, err := call[executePlanRequest, acquireInteractivePlanResponse](c, ctx, methodAcquireInteractivePlan, executePlanRequest{Request: request, ConfirmationToken: token})
	return resp.Plan, resp.Action, resp.Lease, err
}

func (c *Client) CompleteInteractiveAction(id config.ActionID, lease string, execErr error, exitCode, pid int) (app.ActionResult, error) {
	req := completeInteractiveActionRequest{ID: id, Lease: lease, ExitCode: exitCode, PID: pid}
	if execErr != nil {
		req.ExecErr = execErr.Error()
	}
	return call[completeInteractiveActionRequest, app.ActionResult](c, context.Background(), methodCompleteInteractiveAction, req)
}

func (c *Client) Runs() []app.RunSummary {
	runs, _ := call[emptyRequest, []app.RunSummary](c, context.Background(), methodRuns, emptyRequest{})
	return runs
}

func (c *Client) RunRetention() []app.RunRetentionBoundary {
	boundaries, _ := call[emptyRequest, []app.RunRetentionBoundary](c, context.Background(), methodRunRetention, emptyRequest{})
	return boundaries
}

func (c *Client) ExportRun(target app.RunTarget, run uint32) (app.RunExport, error) {
	return call[exportRunRequest, app.RunExport](c, context.Background(), methodExportRun, exportRunRequest{Target: target, Run: run})
}

func (c *Client) DeleteRun(target app.RunTarget, run uint32) (app.RunSummary, error) {
	return call[exportRunRequest, app.RunSummary](c, context.Background(), methodDeleteRun, exportRunRequest{Target: target, Run: run})
}

func (c *Client) Logs(name string) []config.LogEntry {
	resp, _ := call[nameRequest, logsResponse](c, context.Background(), methodLogs, nameRequest{Name: name})
	return resp.Entries
}

func (c *Client) ActionLogs(id config.ActionID) []config.LogEntry {
	resp, _ := call[actionIDRequest, logsResponse](c, context.Background(), methodActionLogs, actionIDRequest{ID: id})
	return resp.Entries
}

func (c *Client) QueryLogs(query app.LogQuery) (app.LogResult, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	return call[app.LogQuery, app.LogResult](c, ctx, methodQueryLogs, query)
}

func (c *Client) ClearLogStreams(selectors []string, withActions bool) ([]string, error) {
	resp, err := call[clearLogStreamsRequest, namesResponse](c, context.Background(), methodClearLogStreams, clearLogStreamsRequest{Selectors: selectors, WithActions: withActions})
	return resp.Names, err
}

func (c *Client) ClearActionLogs(id config.ActionID) {
	_, _ = call[actionIDRequest, emptyResponse](c, context.Background(), methodClearActionLogs, actionIDRequest{ID: id})
}

func (c *Client) ClearLogs(name string) {
	_, _ = call[nameRequest, emptyResponse](c, context.Background(), methodClearLogs, nameRequest{Name: name})
}

func (c *Client) MarkLogsRead(name string) {
	_, _ = call[nameRequest, emptyResponse](c, context.Background(), methodMarkLogsRead, nameRequest{Name: name})
}

func (c *Client) HealthHistory(name string) []string {
	resp, _ := call[nameRequest, healthHistoryResponse](c, context.Background(), methodHealthHistory, nameRequest{Name: name})
	return resp.Lines
}

func (c *Client) InspectPorts(ports []int) (map[int]*config.PortInfo, error) {
	resp, err := call[inspectPortsRequest, inspectPortsResponse](c, context.Background(), methodInspectPorts, inspectPortsRequest{Ports: ports})
	return resp.Details, err
}

func (c *Client) ReleaseExternalPort(portNumber, expectedPID int) (bool, error) {
	resp, err := call[releaseExternalPortRequest, releaseExternalPortResponse](c, context.Background(), methodReleaseExternalPort,
		releaseExternalPortRequest{Port: portNumber, ExpectedPID: expectedPID})
	return resp.AlreadyFree, err
}

// SetPortChecker cannot cross the wire: port.Checker is an interface backed
// by a live implementation, not a value. It exists on app.API only for tests
// that construct a Local directly with a fake checker (see app.Options);
// tests exercising a Client-backed API should configure the fake on the
// Local passed to NewSupervisor instead.
func (c *Client) SetPortChecker(checker port.Checker) {}

func (c *Client) SetServiceStatusForTest(name string, status config.ServiceStatus) {
	_, _ = call[setServiceStatusForTestRequest, emptyResponse](c, context.Background(), methodSetServiceStatusForTest,
		setServiceStatusForTestRequest{Name: name, Status: status})
}

func (c *Client) SetServiceStateForTest(name string, state config.ServiceState) {
	_, _ = call[setServiceStateForTestRequest, emptyResponse](c, context.Background(), methodSetServiceStateForTest,
		setServiceStateForTestRequest{Name: name, State: state})
}

func (c *Client) SetServiceDesiredRunningForTest(name string, desiredRunning bool) {
	_, _ = call[setServiceDesiredRunningForTestRequest, emptyResponse](c, context.Background(), methodSetServiceDesiredRunningForTest,
		setServiceDesiredRunningForTestRequest{Name: name, DesiredRunning: desiredRunning})
}

func (c *Client) AppendLogForTest(name, line string) {
	_, _ = call[appendLogForTestRequest, emptyResponse](c, context.Background(), methodAppendLogForTest,
		appendLogForTestRequest{Name: name, Line: line})
}

func (c *Client) AppendLogAtForTest(name string, timestamp time.Time, line string) {
	_, _ = call[appendLogAtForTestRequest, emptyResponse](c, context.Background(), methodAppendLogAtForTest,
		appendLogAtForTestRequest{Name: name, Timestamp: timestamp, Line: line})
}

var _ app.API = (*Client)(nil)

var _ app.ShutdownController = (*Client)(nil)
