package bridge

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"sync"
	"sync/atomic"
	"time"

	"github.com/gorilla/websocket"

	"github.com/BBDXF/wow-llm-ac-bot/internal/jsonrpc"
)

// Server is the Go-side counterpart of mod-llm-bridge's HttpManager-style
// WebSocket client: mod-llm-bridge's worldserver process connects to us as
// a client, over a single persistent connection, speaking JSON-RPC 2.0
// framed as WebSocket text messages (see docs/repos.md).
//
// The method/field vocabulary (bot.event.chat, bot.say, ...) is entirely
// defined by lua_scripts/ in this repo and is NOT known to this package --
// Server only provides the same four generic primitives mod-llm-bridge
// exposes to Lua, mirrored for Go callers:
//
//	NotificationHandler  <-> Lua's RpcRegisterNotification (inbound, no reply)
//	RequestHandler       <-> Lua's RpcRegisterHandler       (inbound, must reply)
//	Notify               <-> Lua's RpcEmit                  (outbound, no reply)
//	Call                 <-> Lua's RpcCall                   (outbound, awaits reply)
type Server struct {
	upgrader websocket.Upgrader

	mu                   sync.RWMutex
	notificationHandlers map[string]func(json.RawMessage)
	requestHandlers      map[string]func(json.RawMessage) (any, error)
	conn                 *Conn

	nextCallID atomic.Uint64
}

func NewServer() *Server {
	return &Server{
		upgrader: websocket.Upgrader{
			// mod-llm-bridge is a server-side (non-browser) WebSocket
			// client, so there is no Origin header to police here.
			CheckOrigin: func(r *http.Request) bool { return true },
		},
		notificationHandlers: map[string]func(json.RawMessage){},
		requestHandlers:      map[string]func(json.RawMessage) (any, error){},
	}
}

// RegisterNotificationHandler registers a handler for a notification method
// sent by AC (equivalent to AC's own RpcRegisterNotification, but on this
// side of the wire).
func (s *Server) RegisterNotificationHandler(method string, handler func(params json.RawMessage)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.notificationHandlers[method] = handler
}

// RegisterRequestHandler registers a handler for a request method sent by
// AC that expects a result back (equivalent to AC's own RpcRegisterHandler).
func (s *Server) RegisterRequestHandler(method string, handler func(params json.RawMessage) (any, error)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.requestHandlers[method] = handler
}

// ActiveConn returns the current connection from mod-llm-bridge, or nil if
// none is connected right now.
func (s *Server) ActiveConn() *Conn {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.conn
}

// ServeHTTP upgrades the request to a WebSocket connection and runs the
// read loop until the connection closes. Only one connection is expected at
// a time (a single worldserver process); a new connection replaces the old
// one.
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	wsConn, err := s.upgrader.Upgrade(w, r, nil)
	if err != nil {
		log.Printf("bridge: upgrade failed: %v", err)
		return
	}

	conn := newConn(wsConn)

	s.mu.Lock()
	if s.conn != nil {
		s.conn.Close()
	}
	s.conn = conn
	s.mu.Unlock()

	log.Printf("bridge: AC connected from %s", r.RemoteAddr)
	s.readLoop(conn)
	log.Printf("bridge: AC disconnected (%s)", r.RemoteAddr)

	s.mu.Lock()
	if s.conn == conn {
		s.conn = nil
	}
	s.mu.Unlock()
}

func (s *Server) readLoop(conn *Conn) {
	for {
		_, data, err := conn.ws.ReadMessage()
		if err != nil {
			return
		}

		msg, err := jsonrpc.Decode(data)
		if err != nil {
			log.Printf("bridge: malformed JSON-RPC message, ignoring: %v", err)
			continue
		}

		switch msg.Kind() {
		case jsonrpc.KindNotification:
			// Dispatched in its own goroutine: a notification handler
			// (e.g. internal/agent) may itself call Bridge.Call to fetch
			// more data (e.g. bot.query.profile) and block waiting for the
			// reply -- but that reply can only ever be delivered by this
			// same read loop reading the next message. Handling it inline
			// would deadlock the handler against its own dependency.
			go s.dispatchNotification(msg)
		case jsonrpc.KindRequest:
			go s.dispatchRequest(conn, msg)
		case jsonrpc.KindResponse:
			conn.dispatchResponse(msg)
		default:
			log.Printf("bridge: message with unrecognized shape, ignoring")
		}
	}
}

func (s *Server) dispatchNotification(msg jsonrpc.Message) {
	s.mu.RLock()
	handler, ok := s.notificationHandlers[msg.Method]
	s.mu.RUnlock()
	if !ok {
		log.Printf("bridge: no notification handler registered for %q, ignoring", msg.Method)
		return
	}
	handler(msg.Params)
}

func (s *Server) dispatchRequest(conn *Conn, msg jsonrpc.Message) {
	s.mu.RLock()
	handler, ok := s.requestHandlers[msg.Method]
	s.mu.RUnlock()

	if !ok {
		reply := jsonrpc.NewError(msg.ID, jsonrpc.CodeMethodNotFound, fmt.Sprintf("method not found: %s", msg.Method))
		conn.send(reply)
		return
	}

	result, err := handler(msg.Params)
	if err != nil {
		reply := jsonrpc.NewError(msg.ID, jsonrpc.CodeInternalError, err.Error())
		conn.send(reply)
		return
	}

	reply, encErr := jsonrpc.NewResult(msg.ID, result)
	if encErr != nil {
		reply = jsonrpc.NewError(msg.ID, jsonrpc.CodeInternalError, encErr.Error())
	}
	conn.send(reply)
}

var ErrNotConnected = errors.New("bridge: no active connection from mod-llm-bridge")

// Notify sends a fire-and-forget notification to AC (the Go-side
// equivalent of AC calling RpcEmit towards us, just in the other
// direction).
func (s *Server) Notify(method string, params any) error {
	conn := s.ActiveConn()
	if conn == nil {
		return ErrNotConnected
	}
	msg, err := jsonrpc.NewNotification(method, params)
	if err != nil {
		return err
	}
	return conn.send(msg)
}

// Call sends a request to AC and waits for its reply (the Go-side
// equivalent of AC's RpcCall, in the other direction). Returns the raw
// "result" payload on success.
func (s *Server) Call(ctx context.Context, method string, params any) (json.RawMessage, error) {
	conn := s.ActiveConn()
	if conn == nil {
		return nil, ErrNotConnected
	}
	id := fmt.Sprintf("gw-%d", s.nextCallID.Add(1))
	return conn.call(ctx, id, method, params)
}

// Conn wraps one WebSocket connection to AC, serializing writes and
// tracking in-flight Call()s awaiting a response.
type Conn struct {
	ws *websocket.Conn

	writeMu sync.Mutex

	pendingMu sync.Mutex
	pending   map[string]chan jsonrpc.Message
}

func newConn(ws *websocket.Conn) *Conn {
	return &Conn{
		ws:      ws,
		pending: map[string]chan jsonrpc.Message{},
	}
}

func (c *Conn) Close() error { return c.ws.Close() }

func (c *Conn) send(msg jsonrpc.Message) error {
	data, err := jsonrpc.Encode(msg)
	if err != nil {
		return err
	}
	c.writeMu.Lock()
	defer c.writeMu.Unlock()
	return c.ws.WriteMessage(websocket.TextMessage, data)
}

func (c *Conn) call(ctx context.Context, id, method string, params any) (json.RawMessage, error) {
	msg, err := jsonrpc.NewRequest(id, method, params)
	if err != nil {
		return nil, err
	}

	replyCh := make(chan jsonrpc.Message, 1)
	c.pendingMu.Lock()
	c.pending[id] = replyCh
	c.pendingMu.Unlock()
	defer func() {
		c.pendingMu.Lock()
		delete(c.pending, id)
		c.pendingMu.Unlock()
	}()

	if err := c.send(msg); err != nil {
		return nil, err
	}

	select {
	case reply := <-replyCh:
		if reply.Error != nil {
			return nil, reply.Error
		}
		return reply.Result, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func (c *Conn) dispatchResponse(msg jsonrpc.Message) {
	id := msg.ID.String()
	c.pendingMu.Lock()
	ch, ok := c.pending[id]
	c.pendingMu.Unlock()
	if !ok {
		log.Printf("bridge: response for unknown/expired call id %q, dropping", id)
		return
	}
	select {
	case ch <- msg:
	default:
	}
}

// DefaultCallTimeout is a sane fallback for Call() when the caller's
// context carries no deadline of its own.
const DefaultCallTimeout = 10 * time.Second
