package battleship

type Cell int

const (
	Empty Cell = iota
	Ship
	Hit
	Miss
)

type Board struct {
	Size  int
	Grid  [][]Cell
	Ships []*OnboardShip
}

func NewBoard(size int) *Board {
	grid := make([][]Cell, size)
	for i := range grid {
		grid[i] = make([]Cell, size)
	}
	return &Board{
		Size: size,
		Grid: grid,
	}
}
