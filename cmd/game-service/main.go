package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/champ-isaac/battleship/battleship"
	pb "github.com/champ-isaac/battleship/proto"
	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/reflection"
	"google.golang.org/grpc/status"
)

const (
	boardSize    = 10
	totalShips   = 5
	sessionTTL   = 24 * time.Hour
	phasePlacing = "placing"
	phaseBattle  = "battle"
	phaseOver    = "over"
)

// ── session ───────────────────────────────────────────────────────────────────
// SessionData is what we serialise to Redis.
// battleship.Game cannot be serialised directly (unexported fields), so we
// store the raw board grids and ship lists and rebuild the Game on each call.

type ShipData struct {
	Name      string  `json:"name"`
	Size      int     `json:"size"`
	Hits      int     `json:"hits"`
	Positions [][]int `json:"positions"` // [[row,col], ...]
}

type BoardData struct {
	Grid  [][]int    `json:"grid"` // 0=Empty 1=Ship 2=Hit 3=Miss
	Ships []ShipData `json:"ships"`
}

type SessionData struct {
	Id          string    `json:"id"`
	Username    string    `json:"username"`
	Phase       string    `json:"phase"`
	ShipsPlaced int       `json:"ships_placed"`
	Winner      string    `json:"winner"`
	PlayerBoard BoardData `json:"player_board"`
	AiBoard     BoardData `json:"ai_board"`
	AiAttacked  []string  `json:"ai_attacked"`
	AiHits      []string  `json:"ai_hits"`
	AiSunkShips []string  `json:"ai_sunk_ships"`
}

// ── redis store ───────────────────────────────────────────────────────────────

type Store struct {
	rdb *redis.Client
}

func NewStore(addr string) *Store {
	return &Store{
		rdb: redis.NewClient(&redis.Options{Addr: addr}),
	}
}

func (s *Store) Save(ctx context.Context, sess *SessionData) error {
	b, err := json.Marshal(sess)
	if err != nil {
		return fmt.Errorf("store.Save marshal: %w", err)
	}
	return s.rdb.Set(ctx, "session:"+sess.Id, b, sessionTTL).Err()
}

func (s *Store) Load(ctx context.Context, id string) (*SessionData, error) {
	b, err := s.rdb.Get(ctx, "session:"+id).Bytes()
	if err == redis.Nil {
		return nil, status.Errorf(codes.NotFound, "session %q not found", id)
	}
	if err != nil {
		return nil, fmt.Errorf("store.Load: %w", err)
	}
	var sess SessionData
	if err := json.Unmarshal(b, &sess); err != nil {
		return nil, fmt.Errorf("store.Load unmarshal: %w", err)
	}
	return &sess, nil
}

// ── board conversion ──────────────────────────────────────────────────────────
// We convert between battleship.Board (live, with unexported logic) and
// BoardData (serialisable JSON) on every request. This is intentionally simple
// — the board is only 10x10 so the overhead is negligible.

func boardToData(b *battleship.Board) BoardData {
	grid := make([][]int, b.Size)
	for i, row := range b.Grid {
		grid[i] = make([]int, b.Size)
		for j, cell := range row {
			grid[i][j] = int(cell)
		}
	}
	var ships []ShipData
	for _, s := range b.Ships {
		sd := ShipData{Name: s.Name, Size: s.Size, Hits: s.Hits}
		for _, p := range s.Positions {
			sd.Positions = append(sd.Positions, []int{p.X, p.Y})
		}
		ships = append(ships, sd)
	}
	return BoardData{Grid: grid, Ships: ships}
}

func dataToGame(bd BoardData) *battleship.Game {
	board := battleship.NewBoard(len(bd.Grid))
	for i, row := range bd.Grid {
		for j, cell := range row {
			board.Grid[i][j] = battleship.Cell(cell)
		}
	}
	for _, sd := range bd.Ships {
		ship := &battleship.OnboardShip{
			Name: sd.Name,
			Size: sd.Size,
			Hits: sd.Hits,
		}
		for _, p := range sd.Positions {
			ship.Positions = append(ship.Positions, battleship.Point{X: p[0], Y: p[1]})
		}
		board.Ships = append(board.Ships, ship)
	}
	return battleship.NewGame(board)
}

// ── gRPC server ───────────────────────────────────────────────────────────────

type gameServer struct {
	pb.UnimplementedGameServiceServer
	store    *Store
	aiClient pb.AIServiceClient
	mu       sync.Mutex // guards CreateSession to prevent duplicate IDs
}

func newGameServer(store *Store, aiClient pb.AIServiceClient) *gameServer {
	return &gameServer{store: store, aiClient: aiClient}
}

// ── CreateSession ─────────────────────────────────────────────────────────────

func (s *gameServer) CreateSession(ctx context.Context, req *pb.CreateSessionRequest) (*pb.CreateSessionResponse, error) {
	size := int(req.BoardSize)
	if size <= 0 {
		size = boardSize
	}

	// Ask AI service to place its ships — returns command strings we store as board state
	aiResp, err := s.aiClient.PlaceShips(ctx, &pb.PlaceShipsRequest{BoardSize: int32(size)})
	if err != nil {
		return nil, status.Errorf(codes.Internal, "AI PlaceShips failed: %v", err)
	}

	// Build AI board by feeding commands into your existing PlaceShipCommand()
	aiGame := battleship.NewGame(battleship.NewBoard(size))
	for _, cmd := range aiResp.Commands {
		if _, err := aiGame.PlaceShipCommand(ctx, cmd, size); err != nil {
			log.Printf("game-service: AI ship placement error for %q: %v", cmd, err)
		}
	}

	// Build empty player board
	playerGame := battleship.NewGame(battleship.NewBoard(size))

	sess := &SessionData{
		Id:          uuid.NewString(),
		Username:    req.Username,
		Phase:       phasePlacing,
		ShipsPlaced: 0,
		PlayerBoard: boardToData(playerGame.Board),
		AiBoard:     boardToData(aiGame.Board),
	}

	if err := s.store.Save(ctx, sess); err != nil {
		return nil, status.Errorf(codes.Internal, "save session: %v", err)
	}

	log.Printf("game-service: created session %s for user %q", sess.Id, sess.Username)
	return &pb.CreateSessionResponse{SessionId: sess.Id}, nil
}

// ── PlaceShip ─────────────────────────────────────────────────────────────────

func (s *gameServer) PlaceShip(ctx context.Context, req *pb.PlaceShipRequest) (*pb.PlaceShipResponse, error) {
	sess, err := s.store.Load(ctx, req.SessionId)
	if err != nil {
		return nil, err
	}
	if sess == nil {
		return nil, status.Errorf(codes.NotFound, "session %q not found", req.SessionId)
	}
	if sess.Phase != phasePlacing {
		return nil, status.Error(codes.FailedPrecondition, "ships already placed")
	}

	// Rebuild the live game from stored board data
	playerGame := dataToGame(sess.PlayerBoard)

	// Call your existing PlaceShipCommand() — completely unchanged
	result, err := playerGame.PlaceShipCommand(ctx, req.Command, boardSize)
	if err != nil {
		return nil, status.Errorf(codes.InvalidArgument, "place ship: %v", err)
	}

	// Persist updated board state back to Redis
	sess.PlayerBoard = boardToData(playerGame.Board)
	sess.ShipsPlaced++

	allPlaced := sess.ShipsPlaced == totalShips
	if allPlaced {
		sess.Phase = phaseBattle
	}

	if err := s.store.Save(ctx, sess); err != nil {
		return nil, status.Errorf(codes.Internal, "save session: %v", err)
	}

	return &pb.PlaceShipResponse{
		Result:      result,
		ShipsPlaced: int32(sess.ShipsPlaced),
		AllPlaced:   allPlaced,
	}, nil
}

// ── Fire ──────────────────────────────────────────────────────────────────────

func (s *gameServer) Fire(ctx context.Context, req *pb.FireRequest) (*pb.FireResponse, error) {
	sess, err := s.store.Load(ctx, req.SessionId)
	if err != nil {
		return nil, err
	}
	if sess == nil {
		return nil, status.Errorf(codes.NotFound, "session %q not found", req.SessionId)
	}
	if sess.Phase != phaseBattle {
		return nil, status.Error(codes.FailedPrecondition, "game is not in battle phase")
	}

	coord := strings.ToUpper(strings.TrimSpace(req.Coordinate))

	// Rebuild both live games from stored data
	playerGame := dataToGame(sess.PlayerBoard)
	aiGame := dataToGame(sess.AiBoard)

	// ── Player fires at AI board ──────────────────────────────────────────────
	// Your existing AttackCommand() — unchanged.
	playerResult, err := aiGame.AttackCommand(ctx, coord, boardSize)
	if err != nil {
		return nil, status.Errorf(codes.InvalidArgument, "invalid coordinate %q: %v", coord, err)
	}

	// Check player win
	if aiGame.AllShipSunk(ctx) {
		sess.Phase = phaseOver
		sess.Winner = "player"
		sess.AiBoard = boardToData(aiGame.Board)
		_ = s.store.Save(ctx, sess)
		return &pb.FireResponse{
			PlayerCoord:  coord,
			PlayerResult: playerResult,
			GameOver:     true,
			Winner:       "player",
		}, nil
	}

	// ── AI fires back ─────────────────────────────────────────────────────────
	aiMoveResp, err := s.aiClient.NextMove(ctx, &pb.NextMoveRequest{
		Attacked:  sess.AiAttacked,
		Hits:      sess.AiHits,
		SunkShips: sess.AiSunkShips,
		BoardSize: boardSize,
	})
	if err != nil {
		return nil, status.Errorf(codes.Internal, "AI NextMove: %v", err)
	}

	aiCoord := strings.ToUpper(aiMoveResp.Coordinate)

	// Your existing AttackCommand() — unchanged.
	aiResult, err := playerGame.AttackCommand(ctx, aiCoord, boardSize)
	if err != nil {
		log.Printf("game-service: AI returned invalid coord %q: %v — treating as Miss", aiCoord, err)
		aiResult = battleship.MissStr
	}

	// Update AI shot history for the next turn
	sess.AiAttacked = append(sess.AiAttacked, aiCoord)
	if strings.HasPrefix(aiResult, "Hit") {
		sess.AiHits = append(sess.AiHits, aiCoord)
	}
	if strings.Contains(aiResult, "You sunk my") {
		if name := extractSunkShipName(aiResult); name != "" {
			sess.AiSunkShips = append(sess.AiSunkShips, name)
		}
	}

	// Persist updated boards
	sess.PlayerBoard = boardToData(playerGame.Board)
	sess.AiBoard = boardToData(aiGame.Board)

	// Check AI win
	if playerGame.AllShipSunk(ctx) {
		sess.Phase = phaseOver
		sess.Winner = "ai"
		_ = s.store.Save(ctx, sess)
		return &pb.FireResponse{
			PlayerCoord:  coord,
			PlayerResult: playerResult,
			AiCoord:      aiCoord,
			AiResult:     aiResult,
			AiStrategy:   aiMoveResp.Strategy,
			GameOver:     true,
			Winner:       "ai",
		}, nil
	}

	if err := s.store.Save(ctx, sess); err != nil {
		return nil, status.Errorf(codes.Internal, "save session: %v", err)
	}

	return &pb.FireResponse{
		PlayerCoord:  coord,
		PlayerResult: playerResult,
		AiCoord:      aiCoord,
		AiResult:     aiResult,
		AiStrategy:   aiMoveResp.Strategy,
		GameOver:     false,
	}, nil
}

// ── GetSession ────────────────────────────────────────────────────────────────

func (s *gameServer) GetSession(ctx context.Context, req *pb.GetSessionRequest) (*pb.GetSessionResponse, error) {
	sess, err := s.store.Load(ctx, req.SessionId)
	if err != nil {
		return nil, err
	}
	if sess == nil {
		return nil, status.Errorf(codes.NotFound, "session %q not found", req.SessionId)
	}
	// Flatten player grid (full visibility)
	playerFlat := flattenGrid(sess.PlayerBoard.Grid)

	// Flatten AI grid — only expose Hit and Miss cells (fog of war)
	aiFlat := flattenGridFog(sess.AiBoard.Grid)

	return &pb.GetSessionResponse{
		Phase:       sess.Phase,
		ShipsPlaced: int32(sess.ShipsPlaced),
		Winner:      sess.Winner,
		PlayerGrid:  playerFlat,
		AiGrid:      aiFlat,
	}, nil
}

// ── helpers ───────────────────────────────────────────────────────────────────

// extractSunkShipName parses "Hit\nYou sunk my Carrier!" from your types.go SunkStr.
func extractSunkShipName(result string) string {
	const prefix = "You sunk my "
	idx := strings.Index(result, prefix)
	if idx == -1 {
		return ""
	}
	return strings.TrimSuffix(strings.TrimSpace(result[idx+len(prefix):]), "!")
}

func flattenGrid(grid [][]int) []int32 {
	flat := make([]int32, 0, len(grid)*len(grid))
	for _, row := range grid {
		for _, cell := range row {
			flat = append(flat, int32(cell))
		}
	}
	return flat
}

// flattenGridFog hides Ship cells (value 1) from the AI board — shows only
// Hit (2) and Miss (3) so the player can't see where AI ships are hiding.
func flattenGridFog(grid [][]int) []int32 {
	flat := make([]int32, 0, len(grid)*len(grid))
	for _, row := range grid {
		for _, cell := range row {
			if cell == int(battleship.Ship) {
				flat = append(flat, int32(battleship.Empty))
			} else {
				flat = append(flat, int32(cell))
			}
		}
	}
	return flat
}

// ── entry point ───────────────────────────────────────────────────────────────

func main() {
	port := os.Getenv("GAME_SERVICE_PORT")
	if port == "" {
		port = "9090"
	}
	redisAddr := os.Getenv("REDIS_ADDR")
	if redisAddr == "" {
		redisAddr = "localhost:6379"
	}
	aiServiceAddr := os.Getenv("AI_SERVICE_ADDR")
	if aiServiceAddr == "" {
		aiServiceAddr = "localhost:50051"
	}

	// Connect to Redis — retry for up to 30s so k8s pod startup ordering
	// doesn't matter. Redis may still be initialising when we first try.
	store := NewStore(redisAddr)
	ctx := context.Background()
	for i := 1; i <= 10; i++ {
		if err := store.rdb.Ping(ctx).Err(); err == nil {
			break
		} else if i == 10 {
			log.Fatalf("game-service: cannot reach Redis at %s after 10 attempts: %v", redisAddr, err)
		} else {
			log.Printf("game-service: waiting for Redis at %s (attempt %d/10)...", redisAddr, i)
			time.Sleep(3 * time.Second)
		}
	}
	log.Printf("game-service: connected to Redis at %s", redisAddr)

	// Connect to AI service
	aiConn, err := grpc.NewClient(aiServiceAddr, grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		log.Fatalf("game-service: cannot connect to AI service at %s: %v", aiServiceAddr, err)
	}
	defer func() {
		err = aiConn.Close()
		log.Printf("game-service: disconnected from AI service at %s", aiServiceAddr)
	}()
	aiClient := pb.NewAIServiceClient(aiConn)
	log.Printf("game-service: connected to AI service at %s", aiServiceAddr)

	// Start gRPC server
	lis, err := net.Listen("tcp", ":"+port)
	if err != nil {
		log.Fatalf("game-service: failed to listen on :%s: %v", port, err)
	}

	grpcServer := grpc.NewServer()
	pb.RegisterGameServiceServer(grpcServer, newGameServer(store, aiClient))
	reflection.Register(grpcServer)

	log.Printf("game-service: listening on :%s", port)
	if err := grpcServer.Serve(lis); err != nil {
		log.Fatalf("game-service: serve error: %v", err)
	}
}
