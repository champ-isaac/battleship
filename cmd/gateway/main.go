package main

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/champ-isaac/battleship/battleship"
	pb "github.com/champ-isaac/battleship/proto"
	"github.com/golang-jwt/jwt/v5"
	"github.com/gorilla/websocket"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
)

// ── constants ────────────────────────────────────────────────────────────────

const boardSize = 10

// shipsToPlace is the ordered list the player must place, matching ShipSize in types.go.
var shipsToPlace = []string{"Carrier", "Battleship", "Cruiser", "Submarine", "Destroyer"}

// ── session ──────────────────────────────────────────────────────────────────

type phase string

const (
	phasePlacing phase = "placing" // player is placing ships
	phaseBattle  phase = "battle"  // both sides ready, turns in progress
	phaseOver    phase = "over"    // game finished
)

// Session holds all state for one player vs AI game.
// Each WebSocket connection gets exactly one Session.
type Session struct {
	mu sync.Mutex

	playerGame *battleship.Game // AI fires at this board
	aiGame     *battleship.Game // player fires at this board

	phase       phase
	placedShips int      // how many ships the player has placed so far
	aiAttacked  []string // coordinates AI has already fired — passed to gRPC each turn
	aiHits      []string // subset that were hits
	aiSunkShips []string // names of ships the AI has sunk
}

func newSession() *Session {
	return &Session{
		playerGame: battleship.NewGame(battleship.NewBoard(boardSize)),
		aiGame:     battleship.NewGame(battleship.NewBoard(boardSize)),
		phase:      phasePlacing,
	}
}

// ── wire messages ─────────────────────────────────────────────────────────────

// ClientMsg is every message sent from the browser over WebSocket.
type ClientMsg struct {
	// "place"  → Payload = "<ShipName> <direction> <coordinate>"
	//             e.g.  "Carrier right A1"
	// "fire"   → Payload = "<coordinate>"
	//             e.g.  "B5"
	Type    string `json:"type"`
	Payload string `json:"payload"`
}

// ServerMsg is everything the gateway sends back to the browser.
type ServerMsg struct {
	// Message types the browser handles:
	//   "placed"       - ship placed successfully (or failed)
	//   "battle_start" - all ships placed, game begins
	//   "fire_result"  - result of one full turn (player shot + AI shot)
	//   "game_over"    - one side has lost all ships
	//   "error"        - invalid input
	Type string `json:"type"`

	// Ship placement
	PlaceResult string `json:"place_result,omitempty"` // "Placed Carrier" or error text
	ShipsPlaced int    `json:"ships_placed,omitempty"` // running count for progress UI

	// Fire turn — player's shot at the AI board
	PlayerCoord  string `json:"player_coord,omitempty"`  // e.g. "B5"
	PlayerResult string `json:"player_result,omitempty"` // "Hit" | "Miss" | "Hit\nYou sunk my X!"

	// Fire turn — AI's shot at the player board
	AICoord    string `json:"ai_coord,omitempty"`    // e.g. "C3"
	AIResult   string `json:"ai_result,omitempty"`   // same set of strings
	AIStrategy string `json:"ai_strategy,omitempty"` // "hunt" | "target" — fun to show in UI

	// End state
	Winner string `json:"winner,omitempty"` // "player" | "ai"
	Phase  string `json:"phase,omitempty"`  // current phase after this message

	// Error
	Error string `json:"error,omitempty"`
}

// ── upgrader ─────────────────────────────────────────────────────────────────

var upgrader = websocket.Upgrader{
	CheckOrigin: func(r *http.Request) bool {
		// Allow all origins in development.
		// In production, restrict to your domain.
		return true
	},
}

// ── gateway handler ──────────────────────────────────────────────────────────

type Gateway struct {
	aiClient  pb.AIServiceClient
	jwtSecret []byte
}

// connWriter wraps a websocket.Conn with a mutex so the ping goroutine
// and the game message handlers never write concurrently (gorilla/websocket
// connections are not safe for concurrent writes).
type connWriter struct {
	mu   sync.Mutex
	conn *websocket.Conn
}

func newConnWriter(c *websocket.Conn) *connWriter { return &connWriter{conn: c} }

func (cw *connWriter) writeJSON(v interface{}) error {
	cw.mu.Lock()
	defer cw.mu.Unlock()
	cw.conn.SetWriteDeadline(time.Now().Add(30 * time.Second))
	return cw.conn.WriteJSON(v)
}

func (cw *connWriter) ping() error {
	cw.mu.Lock()
	defer cw.mu.Unlock()
	cw.conn.SetWriteDeadline(time.Now().Add(30 * time.Second))
	return cw.conn.WriteMessage(websocket.PingMessage, nil)
}

func NewGateway(aiClient pb.AIServiceClient, jwtSecret string) *Gateway {
	return &Gateway{
		aiClient:  aiClient,
		jwtSecret: []byte(jwtSecret),
	}
}

// ServeWS upgrades the connection to WebSocket then drives the game loop.
func (gw *Gateway) ServeWS(w http.ResponseWriter, r *http.Request) {
	// ── 1. Validate JWT ──────────────────────────────────────────────────────
	username, err := gw.validateJWT(r)
	if err != nil {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	log.Printf("ws: player %q connected", username)

	// ── 2. Upgrade to WebSocket ──────────────────────────────────────────────
	rawConn, err := upgrader.Upgrade(w, r, nil)
	if err != nil {
		log.Printf("ws: upgrade error for %q: %v", username, err)
		return
	}
	defer rawConn.Close()
	cw := newConnWriter(rawConn)

	// ── 3. Create session + ask AI to place its ships via gRPC ───────────────
	sess := newSession()
	ctx := context.Background()

	aiPlacements, err := gw.aiClient.PlaceShips(ctx, &pb.PlaceShipsRequest{BoardSize: boardSize})
	if err != nil {
		cw.writeJSON(ServerMsg{Type: "error", Error: "AI setup failed: " + err.Error()})
		return
	}
	for _, cmd := range aiPlacements.Commands {
		if _, err := sess.aiGame.PlaceShipCommand(ctx, cmd, boardSize); err != nil {
			log.Printf("ws: AI ship placement error: %v", err)
		}
	}
	log.Printf("ws: AI ships placed for player %q", username)

	// ── 4. Keepalive ping goroutine ──────────────────────────────────────────
	// Pings every 30s through the mutex-protected connWriter so it never
	// races with game message writes. Stops as soon as the read loop exits.
	done := make(chan struct{})
	defer close(done)
	go func() {
		ticker := time.NewTicker(20 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-done:
				return
			case <-ticker.C:
				if err := cw.ping(); err != nil {
					return
				}
			}
		}
	}()

	// ── 5. Main message loop ──────────────────────────────────────────────────
	// Only the read side sets deadlines — write deadlines are set per-write
	// inside connWriter so they don't accidentally expire during a read wait.
	rawConn.SetReadDeadline(time.Now().Add(75 * time.Second))
	rawConn.SetPongHandler(func(string) error {
		rawConn.SetReadDeadline(time.Now().Add(75 * time.Second))
		return nil
	})

	for {
		var msg ClientMsg
		if err := rawConn.ReadJSON(&msg); err != nil {
			if websocket.IsUnexpectedCloseError(err, websocket.CloseGoingAway, websocket.CloseNormalClosure) {
				log.Printf("ws: read error for %q: %v", username, err)
			}
			break
		}
		rawConn.SetReadDeadline(time.Now().Add(75 * time.Second))

		switch msg.Type {
		case "place":
			gw.handlePlace(ctx, cw, sess, msg.Payload)
		case "fire":
			gw.handleFire(ctx, cw, sess, msg.Payload)
		case "ping":
			// Client-side keepalive — just reply with pong, reset is already done above
			cw.writeJSON(ServerMsg{Type: "pong"})
		default:
			cw.writeJSON(ServerMsg{Type: "error", Error: fmt.Sprintf("unknown message type: %q", msg.Type)})
		}
	}

	log.Printf("ws: player %q disconnected", username)
}

// ── place handler ─────────────────────────────────────────────────────────────

// handlePlace processes one "place" message from the browser.
// Payload format: "<ShipName> <direction> <coordinate>"
// This feeds directly into your existing PlaceShipCommand() — zero changes.
func (gw *Gateway) handlePlace(ctx context.Context, cw *connWriter, sess *Session, payload string) {
	sess.mu.Lock()
	defer sess.mu.Unlock()

	if sess.phase != phasePlacing {
		gw.send(cw, ServerMsg{Type: "error", Error: "ships already placed"})
		return
	}

	// Call the existing method unchanged.
	// PlaceShipCommand expects: "<ShipName> <direction> <coordinate>"
	result, err := sess.playerGame.PlaceShipCommand(ctx, payload, boardSize)
	if err != nil {
		gw.send(cw, ServerMsg{Type: "error", Error: err.Error()})
		return
	}

	sess.placedShips++

	// Send placement confirmation
	gw.send(cw, ServerMsg{
		Type:        "placed",
		PlaceResult: result,
		ShipsPlaced: sess.placedShips,
		Phase:       string(phasePlacing),
	})

	// All 5 ships placed → transition to battle
	if sess.placedShips == len(shipsToPlace) {
		sess.phase = phaseBattle
		gw.send(cw, ServerMsg{
			Type:  "battle_start",
			Phase: string(phaseBattle),
		})
	}
}

// ── fire handler ──────────────────────────────────────────────────────────────

// handleFire processes one "fire" message from the browser.
// Payload format: "<coordinate>"  e.g. "B5"
// One call = one full turn: player fires at AI board, then AI fires back.
func (gw *Gateway) handleFire(ctx context.Context, cw *connWriter, sess *Session, payload string) {
	sess.mu.Lock()
	defer sess.mu.Unlock()

	if sess.phase != phaseBattle {
		gw.send(cw, ServerMsg{Type: "error", Error: "game is not in battle phase"})
		return
	}

	coord := strings.ToUpper(strings.TrimSpace(payload))

	// ── Player fires at AI board ─────────────────────────────────────────────
	// AttackCommand is your existing method, unchanged.
	playerResult, err := sess.aiGame.AttackCommand(ctx, coord, boardSize)
	if err != nil {
		gw.send(cw, ServerMsg{Type: "error", Error: "invalid coordinate: " + err.Error()})
		return
	}

	// Check win condition immediately after player's shot
	if sess.aiGame.AllShipSunk(ctx) {
		sess.phase = phaseOver
		gw.send(cw, ServerMsg{
			Type:         "game_over",
			PlayerCoord:  coord,
			PlayerResult: playerResult,
			Winner:       "player",
			Phase:        string(phaseOver),
		})
		return
	}

	// ── AI fires back via gRPC ────────────────────────────────────────────────
	aiResp, err := gw.aiClient.NextMove(ctx, &pb.NextMoveRequest{
		Attacked:  sess.aiAttacked,
		Hits:      sess.aiHits,
		SunkShips: sess.aiSunkShips,
		BoardSize: boardSize,
	})
	if err != nil {
		gw.send(cw, ServerMsg{Type: "error", Error: "AI move failed: " + err.Error()})
		return
	}

	aiCoord := strings.ToUpper(aiResp.Coordinate)

	// AI fires at player board — also using your existing AttackCommand unchanged.
	aiResult, err := sess.playerGame.AttackCommand(ctx, aiCoord, boardSize)
	if err != nil {
		// AI returned an invalid coordinate — log and skip AI turn gracefully
		log.Printf("ws: AI returned invalid coord %q: %v", aiCoord, err)
		aiResult = "Miss"
	}

	// Update AI shot history for next turn
	sess.aiAttacked = append(sess.aiAttacked, aiCoord)
	if aiResult == battleship.HitStr || strings.HasPrefix(aiResult, "Hit") {
		sess.aiHits = append(sess.aiHits, aiCoord)
	}
	// Track sunk ship names so the AI knows which ships are gone
	if strings.Contains(aiResult, "You sunk my") {
		shipName := extractSunkShipName(aiResult)
		if shipName != "" {
			sess.aiSunkShips = append(sess.aiSunkShips, shipName)
		}
	}

	// Check if AI won
	if sess.playerGame.AllShipSunk(ctx) {
		sess.phase = phaseOver
		gw.send(cw, ServerMsg{
			Type:         "game_over",
			PlayerCoord:  coord,
			PlayerResult: playerResult,
			AICoord:      aiCoord,
			AIResult:     aiResult,
			AIStrategy:   aiResp.Strategy,
			Winner:       "ai",
			Phase:        string(phaseOver),
		})
		return
	}

	// Normal turn result — both sides fired, nobody won yet
	gw.send(cw, ServerMsg{
		Type:         "fire_result",
		PlayerCoord:  coord,
		PlayerResult: playerResult,
		AICoord:      aiCoord,
		AIResult:     aiResult,
		AIStrategy:   aiResp.Strategy,
		Phase:        string(phaseBattle),
	})
}

// ── helpers ───────────────────────────────────────────────────────────────────

func (gw *Gateway) send(cw *connWriter, msg ServerMsg) {
	if err := cw.writeJSON(msg); err != nil {
		log.Printf("ws: write error: %v", err)
	}
}

// validateJWT checks the token from ?token= query param or Authorization header.
func (gw *Gateway) validateJWT(r *http.Request) (string, error) {
	tokenStr := r.URL.Query().Get("token")
	if tokenStr == "" {
		auth := r.Header.Get("Authorization")
		tokenStr = strings.TrimPrefix(auth, "Bearer ")
	}
	if tokenStr == "" {
		return "", fmt.Errorf("missing token")
	}

	token, err := jwt.Parse(tokenStr, func(t *jwt.Token) (interface{}, error) {
		if _, ok := t.Method.(*jwt.SigningMethodHMAC); !ok {
			return nil, fmt.Errorf("unexpected signing method: %v", t.Header["alg"])
		}
		return gw.jwtSecret, nil
	})
	if err != nil || !token.Valid {
		return "", fmt.Errorf("invalid token: %w", err)
	}

	claims, ok := token.Claims.(jwt.MapClaims)
	if !ok {
		return "", fmt.Errorf("invalid claims")
	}
	username, _ := claims["sub"].(string)
	return username, nil
}

// extractSunkShipName pulls the ship name out of "Hit\nYou sunk my Carrier!"
// This matches the SunkStr format defined in your types.go.
func extractSunkShipName(result string) string {
	// SunkStr = "Hit\nYou sunk my %s!"
	const prefix = "You sunk my "
	idx := strings.Index(result, prefix)
	if idx == -1 {
		return ""
	}
	name := result[idx+len(prefix):]
	name = strings.TrimSuffix(name, "!")
	return strings.TrimSpace(name)
}

// ── entry point ───────────────────────────────────────────────────────────────

func main() {
	// Config from environment — easy to set in k8s ConfigMap / Secret
	aiServiceAddr := os.Getenv("AI_SERVICE_ADDR")
	if aiServiceAddr == "" {
		aiServiceAddr = "localhost:50051"
	}
	jwtSecret := os.Getenv("JWT_SECRET")
	if jwtSecret == "" {
		jwtSecret = "dev-secret-change-in-production"
		log.Println("WARNING: using default JWT secret — set JWT_SECRET env var in production")
	}
	port := os.Getenv("GATEWAY_PORT")
	if port == "" {
		port = "8080"
	}

	// ── Connect to AI service via gRPC ────────────────────────────────────────
	conn, err := grpc.NewClient(aiServiceAddr, grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		log.Fatalf("gateway: failed to connect to AI service at %s: %v", aiServiceAddr, err)
	}
	defer conn.Close()
	aiClient := pb.NewAIServiceClient(conn)
	log.Printf("gateway: connected to AI service at %s", aiServiceAddr)

	// ── Routes ────────────────────────────────────────────────────────────────
	gw := NewGateway(aiClient, jwtSecret)

	// Static web UI files (index.html, game.html, etc.)
	http.Handle("/", http.FileServer(http.Dir("./web")))

	// Auth endpoints (login / register) — implemented in auth.go
	http.HandleFunc("/auth/register", handleRegister)
	http.HandleFunc("/auth/login", handleLogin(jwtSecret))

	// WebSocket game endpoint — requires valid JWT
	http.HandleFunc("/ws", gw.ServeWS)

	log.Printf("gateway: listening on :%s", port)
	if err := http.ListenAndServe(":"+port, nil); err != nil {
		log.Fatalf("gateway: server error: %v", err)
	}
}
