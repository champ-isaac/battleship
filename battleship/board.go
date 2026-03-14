package battleship

type ShipType int

const (
	Carrier ShipType = iota
	Battleship
	Cruiser
	Submarine
	Destroyer
)

type Cell int

const (
	EmptyCell Cell = iota
	Ship
	Hit
	Miss
)

type Board struct {
	Size int
	Grid [][]Cell
}

func NewBoard(size int) *Board {
	return &Board{}
}
