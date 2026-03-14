package battleship

import "context"

// Game single goroutine state machine
type Game struct {
	Board *Board
}

func NewGame(board *Board) *Game {
	return &Game{}
}

func start(ctx context.Context, moveChan chan Move) error {
	return nil
}

func checkGameOver(ctx context.Context, resultChan chan Result) error {
	return nil
}
