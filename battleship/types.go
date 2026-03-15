package battleship

type OnboardShip struct {
	Name      string
	Size      int
	Positions []Point
	Hits      int
}

// Point geolocation on the board
type Point struct {
	X int
	Y int
}

var (
	PlaceShipCommand = "PLACE_SHIP "
	FireCommand      = "FIRE "
	HorizontalStr    = "right"
	VerticalStr      = "down"
)

var ShipSize = map[string]int{
	"Carrier":    5,
	"Battleship": 4,
	"Cruiser":    3,
	"Submarine":  3,
	"Destroyer":  2,
}
