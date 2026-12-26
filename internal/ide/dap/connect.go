package dap

import (
	"bufio"
	"context"
	jsonv1 "encoding/json"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"net"
	"regexp"
	"strings"
	"time"
)

// startRemote si collega a un server debug adapter già in ascolto: nessun processo locale da avviare o chiudere.
func (m *DebugManager) startRemote(launch Launch) DebugSessionInfo {
	session := &debugger{spec: launch.Spec, exited: make(chan struct{}), root: launch.Root, detach: true, info: DebugSessionInfo{
		ID: DebugSessionID(newID("debug")), SessionID: launch.SessionID, State: DebugStarting, Title: launch.Spec.Title, StartedAt: time.Now().UTC(),
	}}
	close(session.exited)
	m.mu.Lock()
	m.sessions[session.info.ID] = session
	m.mu.Unlock()
	m.publishState(session)
	info := session.info
	go m.connect(session, launch, launch.Spec.Address)
	return info
}

func (m *DebugManager) run(session *debugger, launch Launch, stdout io.Reader) {
	address := make(chan string, 1)
	go m.readProcessOutput(session, stdout, address)
	go m.waitAdapter(session)
	var endpoint string
	select {
	case endpoint = <-address:
	case <-session.exited:
		return
	case <-time.After(debugAddressTimeout):
		m.terminate(session, "debug adapter non ha aperto l'endpoint DAP in tempo")
		return
	}
	m.connect(session, launch, endpoint)
}

// dialAdapter opens the connection to the adapter: over the spec's own Dial when it has
// one (pipe or unix socket), otherwise over TCP to the endpoint.
func dialAdapter(spec AdapterSpec, endpoint string) (net.Conn, error) {
	if spec.Dial != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		return spec.Dial(ctx)
	}
	return net.DialTimeout("tcp", endpoint, 2*time.Second)
}

// connect apre la connessione DAP ed esegue l'handshake; la chiusura della connessione chiude la
// sessione. Il primo collegamento può fallire perché il debug adapter appena avviato non ha ancora
// aperto l'endpoint: si riprova per qualche secondo prima di arrendersi.
func (m *DebugManager) connect(session *debugger, launch Launch, endpoint string) {
	var conn net.Conn
	var err error
	for range 40 {
		conn, err = dialAdapter(launch.Spec, endpoint)
		if err == nil {
			break
		}
		if m.isClosed(session) {
			return
		}
		time.Sleep(250 * time.Millisecond)
	}
	if err != nil {
		m.terminate(session, fmt.Sprintf("connessione a debug adapter fallita: %v", err))
		return
	}
	client := NewClient(conn)
	m.connectClient(session, launch, client, conn)
}

func (m *DebugManager) connectStream(session *debugger, launch Launch, stream io.ReadWriter, closer io.Closer) {
	m.connectClient(session, launch, NewClient(stream), closer)
}

func (m *DebugManager) connectClient(session *debugger, launch Launch, client *Client, conn io.Closer) {
	session.mu.Lock()
	if session.closed {
		session.mu.Unlock()
		_ = conn.Close()
		return
	}
	session.conn, session.client = conn, client
	session.mu.Unlock()
	// js-debug (e gli adapter con target in sessioni figlie) chiede al client di aprire un'altra
	// connessione allo stesso server: la gestisce il manager, non il linguaggio.
	client.SetReverseHandler(func(command string, arguments jsonv1.RawMessage) bool {
		return m.handleReverseRequest(session, command, arguments)
	})
	initialized := make(chan struct{})
	go m.readEvents(session, client, initialized)
	if err := m.handshake(session, launch, client, initialized); err != nil {
		m.terminate(session, err.Error())
	}
}

// handleReverseRequest gestisce le richieste inverse dell'adapter. Per ora solo startDebugging:
// una connessione figlia verso lo stesso server, che l'adapter usa per il processo controllato.
func (m *DebugManager) handleReverseRequest(session *debugger, command string, arguments jsonv1.RawMessage) bool {
	if command != "startDebugging" || session.spec.ChildSession == nil {
		return false
	}
	var request struct {
		Request       string         `json:"request"`
		Configuration map[string]any `json:"configuration"`
	}
	if json.Unmarshal(arguments, &request) != nil {
		return false
	}
	if request.Request == "" {
		request.Request = "launch"
	}
	spec, err := session.spec.ChildSession(request.Request, request.Configuration)
	if err != nil || spec.Address == "" {
		if err != nil {
			m.output(session, "console", "debug child session refused: "+err.Error()+"\n")
		}
		return false
	}
	// La risposta success parte subito: l'adapter aspetta l'ok prima di far partire il target, e la
	// connessione figlia si apre in parallelo (come fanno gli altri client DAP con js-debug).
	go m.startChildSession(session, spec, request.Request, request.Configuration)
	return true
}

// startChildSession apre la connessione della sessione figlia, esegue initialize → launch →
// setBreakpoints del progetto → configurationDone e la aggancia alla sessione locale: la UI vede un
// solo debug, il target vero vive sulla connessione figlia.
func (m *DebugManager) startChildSession(session *debugger, spec AdapterSpec, request string, configuration map[string]any) {
	var conn net.Conn
	var err error
	for range 40 {
		conn, err = dialAdapter(spec, spec.Address)
		if err == nil {
			break
		}
		if m.isClosed(session) {
			return
		}
		time.Sleep(250 * time.Millisecond)
	}
	if err != nil {
		m.output(session, "console", fmt.Sprintf("debug child session connection failed: %v\n", err))
		return
	}
	child := &childSession{client: NewClient(conn), conn: conn}
	// A child can start its own: with "npm run start" js-debug attaches npm first, then the node process it runs.
	child.client.SetReverseHandler(func(command string, arguments jsonv1.RawMessage) bool {
		return m.handleReverseRequest(session, command, arguments)
	})
	session.mu.Lock()
	if session.closed {
		session.mu.Unlock()
		_ = conn.Close()
		return
	}
	session.children = append(session.children, child)
	session.mu.Unlock()
	initialized := make(chan struct{})
	go m.readConnectionEvents(session, child.client, initialized, child)
	if err := m.childHandshake(session, child, spec, request, configuration, initialized); err != nil && !m.isClosed(session) {
		m.output(session, "console", "debug child session failed: "+err.Error()+"\n")
		m.dropChild(session, child)
	}
}

// childHandshake è l'handshake di una sessione figlia: stessa sequenza della principale, con i
// breakpoint del progetto applicati prima di configurationDone.
func (m *DebugManager) childHandshake(session *debugger, child *childSession, spec AdapterSpec, request string, configuration map[string]any, initialized <-chan struct{}) error {
	ctx, cancel := context.WithTimeout(context.Background(), debugRequestTimeout)
	defer cancel()
	if err := child.client.Call(ctx, "initialize", map[string]any{
		"clientID": "adomnia", "clientName": "adOmnia IDE", "adapterID": spec.AdapterID, "pathFormat": "path",
		"linesStartAt1": true, "columnsStartAt1": true, "supportsVariableType": true, "locale": "en",
	}, nil); err != nil {
		return fmt.Errorf("initialize: %w", err)
	}
	launchCtx, cancelLaunch := context.WithTimeout(context.Background(), debugLaunchTimeout)
	defer cancelLaunch()
	launchResult := make(chan error, 1)
	go func() { launchResult <- child.client.Call(launchCtx, request, configuration, nil) }()
	select {
	case <-initialized:
	case err := <-launchResult:
		if err != nil {
			return fmt.Errorf("%s: %w", request, err)
		}
		if err := awaitInitialized(initialized); err != nil {
			return err
		}
	case <-time.After(debugRequestTimeout):
		return errors.New("the child debug session did not finish initializing")
	}
	_, projectID := session.identity()
	for path, breakpoints := range m.breakpointsFor(projectID) {
		m.sendBreakpointsTo(child.client, path, breakpoints, 0)
	}
	configurationCtx, cancelConfiguration := context.WithTimeout(context.Background(), debugRequestTimeout)
	defer cancelConfiguration()
	if err := child.client.Call(configurationCtx, "configurationDone", map[string]any{}, nil); err != nil {
		return fmt.Errorf("configurationDone: %w", err)
	}
	return nil
}

// handshake esegue initialize → launch → (initialized) setBreakpoints → configurationDone.
func (m *DebugManager) handshake(session *debugger, launch Launch, client *Client, initialized <-chan struct{}) error {
	ctx, cancel := context.WithTimeout(context.Background(), debugRequestTimeout)
	defer cancel()
	var capabilities struct {
		FunctionBreakpoints bool `json:"supportsFunctionBreakpoints"`
	}
	if err := client.Call(ctx, "initialize", map[string]any{
		"clientID": "adomnia", "clientName": "adOmnia IDE", "adapterID": launch.Spec.AdapterID, "pathFormat": "path",
		"linesStartAt1": true, "columnsStartAt1": true, "supportsVariableType": true, "locale": "en",
	}, &capabilities); err != nil {
		return fmt.Errorf("initialize DAP fallito: %w", err)
	}
	session.mu.Lock()
	session.functionBreakpoints = capabilities.FunctionBreakpoints
	session.mu.Unlock()
	command, arguments := launch.Spec.Launch(session.buildDir)
	launchCtx, cancelLaunch := context.WithTimeout(context.Background(), debugLaunchTimeout)
	// Il contesto vive finché questa funzione aspetta la risposta: cancellarlo prima farebbe
	// fallire la call. Il defer qui in alto (S8188) cancella quando smettiamo di aspettare — anche
	// sul percorso di timeout — così la call in sospeso non resta viva con la sessione chiusa.
	defer cancelLaunch()
	// La risposta di launch/attach può arrivare solo dopo configurationDone (debugpy): l'avvio
	// non si blocca su di essa. Un errore — subito o in ritardo — chiude comunque la sessione.
	launchResult := make(chan error, 1)
	go func() {
		err := client.Call(launchCtx, command, arguments, nil)
		launchResult <- err
		if err != nil && !errors.Is(err, context.Canceled) {
			m.terminate(session, launchError(launch.Spec, err).Error())
		}
	}()
	select {
	case err := <-launchResult:
		if err != nil {
			return launchError(launch.Spec, err)
		}
		if err := awaitInitialized(initialized); err != nil {
			return err
		}
	case <-initialized:
	case <-time.After(debugRequestTimeout):
		return errors.New("debug adapter did not finish initializing")
	}
	_, projectID := session.identity()
	for path, breakpoints := range m.breakpointsFor(projectID) {
		m.sendBreakpoints(session, path, breakpoints)
	}
	m.publishFunctionBreakpoints(session, m.sendFunctionBreakpoints(session, m.functionsFor(projectID)))
	m.publishExceptionBreakpoints(session, m.sendExceptionBreakpoints(session, m.exceptionsFor(projectID)))
	configurationCtx, cancelConfiguration := context.WithTimeout(context.Background(), debugRequestTimeout)
	defer cancelConfiguration()
	if err := client.Call(configurationCtx, "configurationDone", map[string]any{}, nil); err != nil {
		return fmt.Errorf("configurationDone fallito: %w", err)
	}
	session.mu.Lock()
	if session.info.State == DebugStarting {
		session.info.State = DebugRunning
	}
	session.mu.Unlock()
	m.publishState(session)
	return nil
}

// launchError applica la spiegazione dell'adapter a un errore di launch/attach.
func launchError(spec AdapterSpec, err error) error {
	if spec.ExplainError != nil {
		return spec.ExplainError(err)
	}
	return err
}

// awaitInitialized attende il segnale initialized del debug adapter.
func awaitInitialized(initialized <-chan struct{}) error {
	select {
	case <-initialized:
		return nil
	case <-time.After(debugRequestTimeout):
		return errors.New("debug adapter did not finish initializing")
	}
}

// readProcessOutput cerca l'endpoint DAP e inoltra il resto dell'output di adapter alla console di debug.
func (m *DebugManager) readProcessOutput(session *debugger, stdout io.Reader, address chan<- string) {
	var ready *regexp.Regexp
	if address != nil {
		ready = regexp.MustCompile(session.spec.ReadyPattern)
	}
	scanner := bufio.NewScanner(stdout)
	scanner.Buffer(make([]byte, 64*1024), 1024*1024)
	found := false
	for scanner.Scan() {
		line := scanner.Text()
		if ready != nil && !found {
			if match := ready.FindStringSubmatch(line); len(match) > 1 {
				found = true
				address <- strings.TrimSpace(match[1])
				continue
			}
		}
		m.output(session, "console", line+"\n")
	}
}
