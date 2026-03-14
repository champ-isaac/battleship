package battleship

// Point geolocation on the board
type Point struct {
	X int
	Y int
}

// Move store movement data with playerId
type Move struct {
	PlayerId int
	Point    Point
}

type Result struct {
	PlayerId int
	Messages string
	GameOver bool
}
