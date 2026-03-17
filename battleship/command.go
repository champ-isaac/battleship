package battleship

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
)

// PlaceShipCommand process place ship command
// Input
//   - ctx context.Context
//   - commandStr string
//   - boardSize int used to check start point is inside or outside the board
func (g *Game) PlaceShipCommand(ctx context.Context, commandStr string, boardSize int) (string, error) {
	commands := strings.Split(commandStr, " ")
	onBoardShip := &OnboardShip{}
	onBoardShip.Name = commands[0]
	onBoardShip.Size = ShipSize[onBoardShip.Name]
	var horizontal bool
	if commands[1] == HorizontalStr {
		horizontal = true
	} else if commands[1] == VerticalStr {
		horizontal = false
	} else {
		return "", errors.New("invalid direction")
	}
	onBoardShip.Hits = 0
	start, err := g.parseCoordinate(commands[2], boardSize)
	if err != nil {
		return "", err
	}
	if ok := g.placeShip(ctx, onBoardShip, start, horizontal); !ok {
		//return "", fmt.Errorf("could not place ship %s at X:%d Y:%d", onBoardShip.Name, start.X, start.Y)

		// return this message which will write into output file to indicate this ship can't place in the board
		// because of invalid start point
		return fmt.Sprintf("could not place ship %s at %s%d", onBoardShip.Name, string(rune('A'+start.X)), start.Y+1), nil
	}
	return fmt.Sprintf("%s %s", PlacedStr, onBoardShip.Name), nil
}

// AttackCommand process attack command
// Input
//   - ctx context.Context
//   - commandStr string
//   - boardSize int used to check start point is inside or outside the board
func (g *Game) AttackCommand(ctx context.Context, command string, boardSize int) (string, error) {
	start, err := g.parseCoordinate(command, boardSize)
	if err != nil {
		return "", err
	}
	result, _ := g.attack(start)
	return result, nil
}

// parseCoordinate parse coordinate string and convert to Point, such as A1, B5, C9, H2
func (g *Game) parseCoordinate(s string, boardSize int) (Point, error) {
	s = strings.ToUpper(s)          //ensure start the right ASCII code
	row := int(s[0] - 'A')          // get X point, start from 0, then increase by 1
	col, err := strconv.Atoi(s[1:]) // get Y point, convert string to int
	if err != nil {
		return Point{}, err
	}
	if row >= boardSize || col > boardSize {
		return Point{}, errors.New("invalid coordinate")
	}
	return Point{row, col - 1 /*start from 0 and need to minus 1*/}, nil
}
