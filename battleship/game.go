package battleship

import (
	"context"
	"fmt"
)

// Game single goroutine state machine
type Game struct {
	Board *Board
}

func NewGame(board *Board) *Game {
	return &Game{
		Board: board,
	}
}

// PlaceShip put the ship on the board
func (g *Game) placeShip(ctx context.Context, ship *OnboardShip, start Point, horizontal bool) bool {
	positions := []Point{}
	for i := 0; i < ship.Size; i++ {
		x := start.X
		y := start.Y

		if horizontal {
			y += i
		} else { //vertical
			x += i
		}
		if x >= g.Board.Size || y >= g.Board.Size {
			return false
		}
		if g.Board.Grid[x][y] != Empty { //other ship exists
			return false
		}
		positions = append(positions, Point{x, y})
	}
	//mark the cell as ship
	for _, p := range positions {
		g.Board.Grid[p.X][p.Y] = Ship
	}
	ship.Positions = positions
	g.Board.Ships = append(g.Board.Ships, ship)

	return true
}

// Attack process attack command with the coordinate
// Check corresponding point in grid
func (g *Game) attack(p Point) (string, bool) {
	switch g.Board.Grid[p.X][p.Y] { //state machine updates status
	case Ship: //Ship -> Hit
		g.Board.Grid[p.X][p.Y] = Hit      //update this point to Hit
		for _, s := range g.Board.Ships { //update onboard ship's status
			for _, pos := range s.Positions {
				if p == pos { // attack point is in the ship's occupied points
					s.Hits++ //increase hit count and used by adjust ship is gone or not
					if s.Hits == s.Size {
						return fmt.Sprintf("You sunk my %s!", s.Name), true
					}
					return "Hit", true
				}
			}
		}
	case Empty: //Empty -> Miss
		g.Board.Grid[p.X][p.Y] = Miss
		return "Miss", false
	case Hit, Miss:
		return "already attacked", false
	}

	return "Miss", false
}

// AllShipSunk check all ships are destroyed or not
func (g *Game) AllShipSunk(ctx context.Context) bool {
	for _, s := range g.Board.Ships {
		if s.Hits < s.Size {
			return false
		}
	}
	return true
}

// ShowAllShips show all onboard ships for debugging
func (g *Game) ShowAllShips(ctx context.Context) {
	for i := 0; i < g.Board.Size; i++ {
		for j := 0; j < g.Board.Size; j++ {
			switch g.Board.Grid[i][j] {
			case Empty:
				print(". ")
			case Ship:
				print("S ")
			case Hit:
				print("X ")
			case Miss:
				print("0 ")
			}
		}
		println()
	}
}
