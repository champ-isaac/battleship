package battleship

type OnboardShip struct {
	Name      string
	Size      int
	Positions []Point
	Hits      int
}

// Point geolocation on the board
type Point struct {
	X int //row
	Y int //column
}

var (
	PlaceShipCommand = "PLACE_SHIP "
	FireCommand      = "FIRE "
	HorizontalStr    = "right"
	VerticalStr      = "down"

	HitStr      = "Hit"
	MissStr     = "Miss"
	SunkStr     = "Hit\nYou sunk my %s!"
	AttackedStr = "Already attacked"
	PlacedStr   = "Placed"
)

var ShipSize = map[string]int{
	"Carrier":    5,
	"Battleship": 4,
	"Cruiser":    3,
	"Submarine":  3,
	"Destroyer":  2,
}
