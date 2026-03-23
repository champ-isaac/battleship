package main

import (
	"context"
	"fmt"
	"log"
	"math/rand"
	"net"
	"os"
	"strings"
	"time"

	pb "github.com/champ-isaac/battleship/proto"
	"google.golang.org/grpc"
	"google.golang.org/grpc/reflection"
)

// shipDefinitions matches your existing battleship.ShipSize map exactly.
// Kept as a local copy so ai-service has no import dependency on the battleship package.
var shipDefinitions = []struct {
	Name string
	Size int
}{
	{"Carrier", 5},
	{"Battleship", 4},
	{"Cruiser", 3},
	{"Submarine", 3},
	{"Destroyer", 2},
}

var directions = []string{"right", "down"}

// aiServer implements pb.AIServiceServer.
// It is intentionally stateless — all game context is passed in per-request.
type aiServer struct {
	pb.UnimplementedAIServiceServer
	rng *rand.Rand
}

func newAIServer() *aiServer {
	return &aiServer{
		rng: rand.New(rand.NewSource(time.Now().UnixNano())),
	}
}

// PlaceShips randomly places all ships on a blank board and returns
// the resulting PLACE_SHIP command strings.
// The commands are formatted to match your existing PlaceShipCommand() parser:
//
//	"<ShipName> <direction> <coordinate>"
func (s *aiServer) PlaceShips(ctx context.Context, req *pb.PlaceShipsRequest) (*pb.PlaceShipsResponse, error) {
	size := int(req.BoardSize)
	if size <= 0 {
		size = 10
	}

	// occupied tracks which cells are already taken, same logic as board.go Grid
	occupied := make([][]bool, size)
	for i := range occupied {
		occupied[i] = make([]bool, size)
	}

	var commands []string
	for _, ship := range shipDefinitions {
		cmd, ok := s.placeOnShip(ship.Name, ship.Size, size, occupied)
		if !ok {
			// Should never happen on a 10x10 board with standard ships,
			// but surface the error clearly if it does.
			return nil, fmt.Errorf("ai: could not place ship %s on %d%d", ship.Name, size, size)
		}
		commands = append(commands, cmd)
	}
	log.Printf("ai: place %d ships: %v", len(commands), commands)
	return &pb.PlaceShipsResponse{Commands: commands}, nil
}

// NextMove implements the hunt/target AI strategy.
//
// Hunt mode:  no active hits to follow up → pick a random untried cell,
//
//	using a checkerboard pattern to maximise ship-detection efficiency.
//
// Target mode: there are hits that haven't been sunk yet → probe the
//
//	neighbours of those hits until the ship is found and sunk.
//
// The game service passes in the full history each call, so this service
// stores zero state — every pod replica produces identical behaviour.
func (s *aiServer) NextMove(ctx context.Context, req *pb.NextMoveRequest) (*pb.NextMoveResponse, error) {
	size := int(req.BoardSize)
	if size <= 0 {
		size = 10
	}

	attacked := toSet(req.Attacked)
	hits := toSet(req.Hits)
	sunk := toSet(req.SunkShips)

	// Remove hits that belong to already-sunk ships from the active hit set.
	// We don't know which hit belongs to which sunk ship from the request alone,
	// but the game service marks sunk coordinates separately via SunkShips field
	// if it chooses to — for now we just use hits as the active pool.
	_ = sunk // reserved for future per-ship tracking

	// Target mode: find a hit cell whose neighbours haven't all been tried
	if coord, ok := s.targetMove(hits, attacked, size); ok {
		log.Printf("ai: target mode -> %s", coord)
		return &pb.NextMoveResponse{Coordinate: coord, Strategy: "target"}, nil
	}

	// Hunt mode: checkerboard sweep of untried cells
	coord := s.huntMove(attacked, size)
	log.Printf("ai: hunt mode -> %s", coord)
	return &pb.NextMoveResponse{Coordinate: coord, Strategy: "hunt"}, nil
}

// placeOneShip randomly picks a valid (row, col, direction) for the given ship.
// Mirrors the collision check in your game.go placeShip() method.
func (s *aiServer) placeOnShip(name string, shipSize, boardSize int, occupied [][]bool) (string, bool) {
	for attempt := 0; attempt < 200; attempt++ {
		dir := directions[s.rng.Intn(2)]
		row := s.rng.Intn(boardSize)
		col := s.rng.Intn(boardSize)

		if s.fits(row, col, shipSize, dir, boardSize, occupied) {
			for i := 0; i < shipSize; i++ {
				r, c := row, col
				if dir == "right" {
					c += i
				} else {
					r += i
				}
				occupied[r][c] = true
			}
			// Build command string: "Carrier right A1"
			// Row maps to letter: 0->A, 1->B … matches your parseCoordinate()
			coord := fmt.Sprintf("%s%d", string(rune('A'+row)), col+1)
			return fmt.Sprintf("%s %s %s", name, dir, coord), true
		}
	}
	return "", false
}

// fits checks whether a ship of shipSize starting at (row,col) in the given
// direction stays within bounds and doesn't overlap an occupied cell.
func (s *aiServer) fits(row, col, shipSize int, dir string, boardSize int, occupied [][]bool) bool {
	for i := 0; i < shipSize; i++ {
		r, c := row, col
		if dir == "right" {
			c += i
		} else {
			r += i
		}
		if r >= boardSize || c >= boardSize {
			return false
		}
		if occupied[r][c] {
			return false
		}
	}
	return true
}

// targetMove returns a neighbour of an existing hit that hasn't been attacked yet.
// Prefers to continue in the same axis if two hits are already aligned (line targeting).
func (s *aiServer) targetMove(hits, attacked map[string]bool, size int) (string, bool) {
	// Collect active (un-followed-up) hits
	var hitList []string
	for h := range hits {
		hitList = append(hitList, h)
	}
	if len(hitList) == 0 {
		return "", false
	}

	// If we have 2+ hits, check if they share a row or column — prefer that axis
	if len(hitList) >= 2 {
		if coord, ok := s.axisTarget(hitList, attacked, size); ok {
			return coord, true
		}
	}

	// Otherwise probe all four neighbours of every hit
	for _, hit := range hitList {
		row, col := parseCoord(hit)
		for _, n := range neighbours(row, col, size) {
			nc := formatCoord(n[0], n[1])
			if !attacked[nc] {
				return nc, true
			}
		}
	}
	return "", false
}

// axisTarget detects aligned hits and extends the line in both directions.
func (s *aiServer) axisTarget(hits []string, attacked map[string]bool, size int) (string, bool) {
	// Check row alignment
	row0, _ := parseCoord(hits[0])
	allSameRow := true
	for _, h := range hits[1:] {
		r, _ := parseCoord(h)
		if r != row0 {
			allSameRow = false
			break
		}
	}
	if allSameRow {
		// Collect columns, extend left/right
		cols := make([]int, len(hits))
		for i, h := range hits {
			_, cols[i] = parseCoord(h)
		}
		minCol, maxCol := minMax(cols)
		// Try extending right
		if nc := formatCoord(row0, maxCol+1); maxCol+1 < size && !attacked[nc] {
			return nc, true
		}
		// Try extending left
		if nc := formatCoord(row0, minCol-1); minCol-1 >= 0 && !attacked[nc] {
			return nc, true
		}
	}

	// Check column alignment
	_, col0 := parseCoord(hits[0])
	allSameCol := true
	for _, h := range hits[1:] {
		_, c := parseCoord(h)
		if c != col0 {
			allSameCol = false
			break
		}
	}
	if allSameCol {
		rows := make([]int, len(hits))
		for i, h := range hits {
			rows[i], _ = parseCoord(h)
		}
		minRow, maxRow := minMax(rows)
		if nc := formatCoord(maxRow+1, col0); maxRow+1 < size && !attacked[nc] {
			return nc, true
		}
		if nc := formatCoord(minRow-1, col0); minRow-1 >= 0 && !attacked[nc] {
			return nc, true
		}
	}

	return "", false
}

// huntMove picks an untried cell using a checkerboard pattern (parity sweep).
// On a 10x10 board this halves the expected number of shots before a hit,
// since the smallest ship (Destroyer, size 2) must occupy at least one
// cell of each parity colour.
func (s *aiServer) huntMove(attacked map[string]bool, size int) string {
	// Collect all untried cells of the preferred parity
	var candidates []string
	for r := 0; r < size; r++ {
		for c := 0; c < size; c++ {
			if (r+c)%2 == 0 { // checkerboard parity
				coord := formatCoord(r, c)
				if !attacked[coord] {
					candidates = append(candidates, coord)
				}
			}
		}
	}
	// Fall back to any untried cell if checkerboard is exhausted
	if len(candidates) == 0 {
		for r := 0; r < size; r++ {
			for c := 0; c < size; c++ {
				coord := formatCoord(r, c)
				if !attacked[coord] {
					candidates = append(candidates, coord)
				}
			}
		}
	}
	// Should not happen in a normal game, but guard anyway
	if len(candidates) == 0 {
		return "A1"
	}
	return candidates[s.rng.Intn(len(candidates))]
}

// --- helpers ----------------------------------------------------------------

func toSet(ss []string) map[string]bool {
	m := make(map[string]bool, len(ss))
	for _, s := range ss {
		m[strings.ToUpper(s)] = true
	}
	return m
}

// parseCoord converts "B5" -> (row=1, col=4), matching your parseCoordinate().
func parseCoord(coord string) (row, col int) {
	coord = strings.ToUpper(coord)
	row = int(coord[0] - 'A')
	col = 0
	for _, ch := range coord[1:] {
		col = col*10 + int(ch-'0')
	}
	col-- // convert to 0-based
	return
}

// formatCoord converts (row=1, col=4) -> "B5", inverse of parseCoord.
func formatCoord(row, col int) string {
	return fmt.Sprintf("%s%d", string(rune('A'+row)), col+1)
}

// neighbours returns the up/down/left/right cells within bounds.
func neighbours(row, col, size int) [][2]int {
	var ns [][2]int
	for _, d := range [][2]int{{-1, 0}, {1, 0}, {0, -1}, {0, 1}} {
		r, c := row+d[0], col+d[1]
		if r >= 0 && r < size && c >= 0 && c < size {
			ns = append(ns, [2]int{r, c})
		}
	}
	return ns
}

func minMax(nums []int) (min, max int) {
	min, max = nums[0], nums[0]
	for _, n := range nums[1:] {
		if n < min {
			min = n
		}
		if n > max {
			max = n
		}
	}
	return
}

// --- entry point ------------------------------------------------------------

func main() {
	port := os.Getenv("AI_SERVICE_PORT")
	if port == "" {
		port = "50051"
	}

	lis, err := net.Listen("tcp", ":"+port)
	if err != nil {
		log.Fatalf("ai-service: failed to listen on :%s — %v", port, err)
	}

	grpcServer := grpc.NewServer()
	pb.RegisterAIServiceServer(grpcServer, newAIServer())

	// Enable gRPC reflection so tools like grpcurl work during development.
	// Remove for production if desired.
	reflection.Register(grpcServer)

	log.Printf("ai-service: listening on :%s", port)
	if err := grpcServer.Serve(lis); err != nil {
		log.Fatalf("ai-service: serve error — %v", err)
	}
}
