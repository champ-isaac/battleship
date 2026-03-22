package main

import (
	"context"
	"testing"

	pb "github.com/champ-isaac/battleship/proto"
)

func newTestServer() *aiServer {
	s := newAIServer()
	return s
}

// TestPlaceShips verifies all 5 ships are placed and commands are well-formed.
func TestPlaceShips(t *testing.T) {
	s := newTestServer()
	resp, err := s.PlaceShips(context.Background(), &pb.PlaceShipsRequest{BoardSize: 10})
	if err != nil {
		t.Fatalf("PlaceShips error: %v", err)
	}
	if len(resp.Commands) != 5 {
		t.Fatalf("expected 5 ship commands, got %d", len(resp.Commands))
	}
	for _, cmd := range resp.Commands {
		// Each command must be "<Name> <dir> <coord>" — 3 parts
		parts := splitCommand(cmd)
		if len(parts) != 3 {
			t.Errorf("malformed command: %q", cmd)
		}
		dir := parts[1]
		if dir != "right" && dir != "down" {
			t.Errorf("invalid direction in command: %q", cmd)
		}
	}
}

// TestPlaceShipsNoOverlap verifies that placed ships don't share any cell.
func TestPlaceShipsNoOverlap(t *testing.T) {
	s := newTestServer()
	// Run multiple times to catch randomness issues
	for i := 0; i < 50; i++ {
		resp, err := s.PlaceShips(context.Background(), &pb.PlaceShipsRequest{BoardSize: 10})
		if err != nil {
			t.Fatalf("PlaceShips error on run %d: %v", i, err)
		}
		occupied := make([][]bool, 10)
		for r := range occupied {
			occupied[r] = make([]bool, 10)
		}
		for _, cmd := range resp.Commands {
			parts := splitCommand(cmd)
			shipName, dir, coordStr := parts[0], parts[1], parts[2]
			shipSize := shipSizeByName(shipName)
			row, col := parseCoord(coordStr)
			for k := 0; k < shipSize; k++ {
				r, c := row, col
				if dir == "right" {
					c += k
				} else {
					r += k
				}
				if occupied[r][c] {
					t.Errorf("run %d: overlap at %s for ship %s", i, formatCoord(r, c), shipName)
				}
				occupied[r][c] = true
			}
		}
	}
}

// TestNextMoveHuntMode verifies hunt mode returns an untried cell.
func TestNextMoveHuntMode(t *testing.T) {
	s := newTestServer()
	resp, err := s.NextMove(context.Background(), &pb.NextMoveRequest{
		Attacked:  []string{},
		Hits:      []string{},
		BoardSize: 10,
	})
	if err != nil {
		t.Fatalf("NextMove error: %v", err)
	}
	if resp.Coordinate == "" {
		t.Error("expected a coordinate, got empty string")
	}
	if resp.Strategy != "hunt" {
		t.Errorf("expected strategy=hunt, got %q", resp.Strategy)
	}
}

// TestNextMoveTargetMode verifies that with a hit, AI probes a neighbour.
func TestNextMoveTargetMode(t *testing.T) {
	s := newTestServer()
	// Simulate: A1 was attacked and was a hit
	resp, err := s.NextMove(context.Background(), &pb.NextMoveRequest{
		Attacked:  []string{"A1"},
		Hits:      []string{"A1"},
		BoardSize: 10,
	})
	if err != nil {
		t.Fatalf("NextMove error: %v", err)
	}
	if resp.Strategy != "target" {
		t.Errorf("expected strategy=target, got %q", resp.Strategy)
	}
	// A1 neighbours on a 10x10 board: A2 (right) and B1 (down)
	validNeighbours := map[string]bool{"A2": true, "B1": true}
	if !validNeighbours[resp.Coordinate] {
		t.Errorf("expected neighbour of A1, got %q", resp.Coordinate)
	}
}

// TestNextMoveAxisTarget verifies that two aligned hits produce an axis extension.
func TestNextMoveAxisTarget(t *testing.T) {
	s := newTestServer()
	// Hits at A1 and A2 → should try A3 or (no-left since col=0)
	resp, err := s.NextMove(context.Background(), &pb.NextMoveRequest{
		Attacked:  []string{"A1", "A2"},
		Hits:      []string{"A1", "A2"},
		BoardSize: 10,
	})
	if err != nil {
		t.Fatalf("NextMove error: %v", err)
	}
	if resp.Strategy != "target" {
		t.Errorf("expected strategy=target, got %q", resp.Strategy)
	}
	// Both cells are in row A, so should extend to A3
	if resp.Coordinate != "A3" {
		t.Errorf("expected axis extension A3, got %q", resp.Coordinate)
	}
}

// TestNextMoveNeverRepeats verifies AI never fires at an already-attacked cell.
func TestNextMoveNeverRepeats(t *testing.T) {
	s := newTestServer()
	attacked := []string{}
	for i := 0; i < 50; i++ {
		resp, err := s.NextMove(context.Background(), &pb.NextMoveRequest{
			Attacked:  attacked,
			Hits:      []string{},
			BoardSize: 10,
		})
		if err != nil {
			t.Fatalf("NextMove error at step %d: %v", i, err)
		}
		for _, prev := range attacked {
			if prev == resp.Coordinate {
				t.Errorf("step %d: AI repeated coordinate %q", i, resp.Coordinate)
			}
		}
		attacked = append(attacked, resp.Coordinate)
	}
}

// --- test helpers -----------------------------------------------------------

func splitCommand(cmd string) []string {
	var parts []string
	start := 0
	for i, ch := range cmd {
		if ch == ' ' {
			if i > start {
				parts = append(parts, cmd[start:i])
			}
			start = i + 1
		}
	}
	if start < len(cmd) {
		parts = append(parts, cmd[start:])
	}
	return parts
}

func shipSizeByName(name string) int {
	for _, s := range shipDefinitions {
		if s.Name == name {
			return s.Size
		}
	}
	return 0
}
