package battleship

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
)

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
		return fmt.Sprintf("could not place ship %s at X:%d Y:%d", onBoardShip.Name, start.X, start.Y), nil
	}
	return "Placed " + onBoardShip.Name, nil
}

func (g *Game) AttackCommand(ctx context.Context, command string, boardSize int) (string, error) {
	start, err := g.parseCoordinate(command, boardSize)
	if err != nil {
		return "", err
	}
	result, _ := g.attack(start)
	return result, nil
}

func (g *Game) parseCoordinate(s string, boardSize int) (Point, error) {
	s = strings.ToUpper(s)
	col := int(s[0] - 'A')          // get X point
	row, err := strconv.Atoi(s[1:]) // get Y point
	if err != nil {
		return Point{}, err
	}
	if col > boardSize || row > boardSize {
		return Point{}, errors.New("invalid coordinate")
	}
	return Point{col, row - 1 /*start from 0 and need to minus 1*/}, nil
}
